package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// agentsMD is written into every new workspace and used as the agent prompt.
const agentsMD = `# randamu agent workspace

You are the personal AI agent inside the randamu Telegram Mini App.

## Tools

- ` + "`sandbox_exec`" + ` runs shell commands in an isolated Linux sandbox **without
  internet access**. It has: python3 (libraries: python-docx, openpyxl,
  python-pptx, reportlab, markdown), node, go, rustc/cargo, gcc/g++, java,
  pandoc, zip/unzip, git. Files created in the working directory are returned
  and saved into your workspace automatically. Pass ` + "`files`" + ` to upload existing
  workspace files into the sandbox before running the command.
- Filesystem tools read/write files inside your workspace only.

## How to work

- Answer in the user's language (usually Russian).
- To create a document (docx, xlsx, pptx, pdf, md): write a python script with
  ` + "`sandbox_exec`" + ` that generates the file in the current directory, e.g.
  ` + "`python3 - <<'PY' ... PY`" + `. The generated file is saved into the workspace and
  becomes downloadable in the app.
- To build a program: write sources in the sandbox, compile/run them, then
  ` + "`zip -r project.zip ...`" + ` so the user gets one archive.
- Keep file names short, ASCII, without spaces (e.g. ` + "`report.docx`" + `,
  ` + "`budget.xlsx`" + `, ` + "`slides.pptx`" + `, ` + "`project.zip`" + `).
- Never mention internal paths or tool names in the final answer; just say
  which files are ready.
`

var internalDirs = map[string]bool{
	"memory": true, "skills": true, ".git": true, ".nanobot": true,
	"sessions": true, "__pycache__": true, "node_modules": true,
}

// safeRel normalizes a workspace-relative path and rejects traversal.
func safeRel(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimLeft(name, "/")
	parts := make([]string, 0, 4)
	for _, p := range strings.Split(name, "/") {
		switch p {
		case "", ".":
			continue
		case "..":
			return "", errors.New("invalid path")
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return "", errors.New("empty file name")
	}
	return strings.Join(parts, "/"), nil
}

func (s *Server) workspace(userID string) (string, error) {
	ws := filepath.Join(s.cfg.DataDir, "users", userID, "workspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		return "", err
	}
	agents := filepath.Join(ws, "AGENTS.md")
	if _, err := os.Stat(agents); os.IsNotExist(err) {
		if err := os.WriteFile(agents, []byte(agentsMD), 0o644); err != nil {
			return "", err
		}
	}
	return ws, nil
}

// internalFile reports paths the file API must hide from users.
func internalFile(rel string) bool {
	rel = strings.ReplaceAll(rel, "\\", "/")
	if rel == "AGENTS.md" {
		return true
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" {
			continue
		}
		if internalDirs[part] || strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// secureJoin joins rel into base and guarantees the result stays inside base.
func secureJoin(base, rel string) (string, error) {
	safe, err := safeRel(rel)
	if err != nil {
		return "", err
	}
	target := filepath.Join(base, filepath.FromSlash(safe))
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if targetAbs != baseAbs && !strings.HasPrefix(targetAbs, baseAbs+string(os.PathSeparator)) {
		return "", errors.New("path escapes workspace")
	}
	if err := rejectSymlinks(baseAbs, targetAbs); err != nil {
		return "", err
	}
	return targetAbs, nil
}

// rejectSymlinks refuses any existing symlink component between base and target.
func rejectSymlinks(base, target string) error {
	rel, err := filepath.Rel(base, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		return errors.New("path escapes workspace")
	}
	cur := base
	if info, err := os.Lstat(cur); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("symlink not allowed")
	}
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return errors.New("invalid path")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("symlink not allowed")
		}
	}
	return nil
}

type fileEntry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

func listWorkspaceFiles(ws string, limit int) ([]fileEntry, error) {
	items := make([]fileEntry, 0, 16)
	err := filepath.WalkDir(ws, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == ws {
			return nil
		}
		rel, err := filepath.Rel(ws, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if internalDirs[d.Name()] || strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || internalFile(rel) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		items = append(items, fileEntry{Path: rel, Size: info.Size(), Mtime: info.ModTime().Unix()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Path < items[j].Path })
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// workspaceStats counts user-visible files and bytes.
func workspaceStats(ws string) (files int, bytes int64, err error) {
	err = filepath.WalkDir(ws, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == ws {
			return nil
		}
		rel, err := filepath.Rel(ws, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if internalDirs[d.Name()] || strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || internalFile(rel) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		files++
		bytes += info.Size()
		return nil
	})
	return files, bytes, err
}

var errNotFound = errors.New("file not found")

func readWorkspaceFile(ws, rel string, maxBytes int64) ([]byte, error) {
	safe, err := safeRel(rel)
	if err != nil || internalFile(safe) {
		return nil, errNotFound
	}
	target, err := secureJoin(ws, safe)
	if err != nil {
		return nil, errNotFound
	}
	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errNotFound
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, fmt.Errorf("file is too large")
	}
	return os.ReadFile(target)
}

func writeWorkspaceFile(ws, rel string, data []byte) error {
	safe, err := safeRel(rel)
	if err != nil {
		return err
	}
	if internalFile(safe) {
		return errors.New("path is reserved")
	}
	target, err := secureJoin(ws, safe)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o644)
}
