package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxUploadFiles = 20
	maxUploadBytes = 20 * 1024 * 1024
	maxReadBytes   = 1 << 20
	maxWriteBytes  = 2 << 20
)

type functionDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type toolDef struct {
	Type     string      `json:"type"`
	Function functionDef `json:"function"`
}

// availableTools returns the model's tool definitions for the active settings.
func availableTools(settings AgentSettings) []toolDef {
	tools := make([]toolDef, 0, 4)
	if settings.Sandbox {
		tools = append(tools, toolDef{Type: "function", Function: functionDef{
			Name: "sandbox_exec",
			Description: "Run a shell command in an isolated Linux sandbox (no network). " +
				"Available: python3 (python-docx, openpyxl, python-pptx, reportlab, markdown), " +
				"node, go, rustc/cargo, gcc/g++, java, pandoc, zip/unzip, git. " +
				"Files created in the working directory are returned and saved into the workspace. " +
				"Pass files (workspace-relative paths) to upload existing files into the sandbox first. " +
				"Use it to generate documents (docx, xlsx, pptx, pdf, md), run code, compile programs and zip artifacts.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"command": map[string]any{"type": "string", "description": "Shell command to run with bash -lc"},
					"files": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Workspace-relative files to upload into the sandbox",
					},
					"timeout_s": map[string]any{"type": "integer", "minimum": 1, "maximum": 120},
				},
				"required":             []string{"command"},
				"additionalProperties": false,
			},
		}})
	}
	tools = append(tools,
		toolDef{Type: "function", Function: functionDef{
			Name:        "read_file",
			Description: "Read a text file from the user's workspace (workspace-relative path).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Workspace-relative file path"},
				},
				"required":             []string{"path"},
				"additionalProperties": false,
			},
		}},
		toolDef{Type: "function", Function: functionDef{
			Name:        "write_file",
			Description: "Write a text file into the user's workspace (workspace-relative path).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Workspace-relative file path"},
					"content": map[string]any{"type": "string", "description": "Full file content"},
				},
				"required":             []string{"path", "content"},
				"additionalProperties": false,
			},
		}},
		toolDef{Type: "function", Function: functionDef{
			Name:        "list_files",
			Description: "List user-visible files in the workspace with sizes.",
			Parameters: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
		}},
	)
	return tools
}

// executeTool runs one model tool call and returns the text result shown to
// the model. Tool failures are returned as text, never as HTTP errors.
func (s *Server) executeTool(ctx context.Context, uid, ws, name string, args map[string]any) string {
	switch name {
	case "sandbox_exec":
		return s.toolSandboxExec(ctx, ws, args)
	case "read_file":
		path, _ := args["path"].(string)
		data, err := readWorkspaceFile(ws, path, maxReadBytes)
		if err != nil {
			return "error: " + err.Error()
		}
		return string(data)
	case "write_file":
		path, _ := args["path"].(string)
		content, _ := args["content"].(string)
		if len(content) > maxWriteBytes {
			return "error: file is too large"
		}
		if err := writeWorkspaceFile(ws, path, []byte(content)); err != nil {
			return "error: " + err.Error()
		}
		return "ok"
	case "list_files":
		items, err := listWorkspaceFiles(ws, 200)
		if err != nil {
			return "error: cannot list files"
		}
		if len(items) == 0 {
			return "(workspace is empty)"
		}
		var b strings.Builder
		for _, it := range items {
			fmt.Fprintf(&b, "%s (%d bytes)\n", it.Path, it.Size)
		}
		return strings.TrimRight(b.String(), "\n")
	default:
		return "error: unknown tool"
	}
}

func (s *Server) toolSandboxExec(ctx context.Context, ws string, args map[string]any) string {
	command, _ := args["command"].(string)
	command = strings.TrimSpace(command)
	if command == "" {
		return "error: command is required"
	}
	timeoutS := 60
	if v, ok := args["timeout_s"].(float64); ok {
		timeoutS = int(v)
	}
	if timeoutS < 1 {
		timeoutS = 1
	}
	if timeoutS > 120 {
		timeoutS = 120
	}
	upload := make([]sandboxFile, 0, 4)
	total := 0
	if rawFiles, ok := args["files"].([]any); ok {
		for _, raw := range rawFiles {
			rel, _ := raw.(string)
			safe, err := safeRel(rel)
			if err != nil {
				return "error: invalid file path: " + rel
			}
			if internalFile(safe) {
				return "error: file not found in workspace: " + rel
			}
			target, err := secureJoin(ws, safe)
			if err != nil {
				return "error: file not found in workspace: " + rel
			}
			info, err := os.Stat(target)
			if err != nil || !info.Mode().IsRegular() {
				return "error: file not found in workspace: " + rel
			}
			data, err := os.ReadFile(target)
			if err != nil {
				return "error: file not found in workspace: " + rel
			}
			total += len(data)
			if total > maxUploadBytes || len(upload) >= maxUploadFiles {
				return "error: too many or too large input files"
			}
			upload = append(upload, sandboxFile{Name: safe, ContentB64: base64.StdEncoding.EncodeToString(data)})
		}
	}

	resp, err := s.sandbox.Exec(ctx, command, timeoutS, upload)
	if err != nil {
		s.log.Error("sandbox call failed", "error", err)
		return "error: sandbox is unavailable"
	}
	saved := make([]string, 0, len(resp.Files))
	for _, f := range resp.Files {
		safe, err := safeRel(f.Name)
		if err != nil {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(f.ContentB64)
		if err != nil {
			continue
		}
		if internalFile(safe) {
			continue
		}
		target, err := secureJoin(ws, safe)
		if err != nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			continue
		}
		if err := os.WriteFile(target, raw, 0o644); err != nil {
			continue
		}
		saved = append(saved, safe)
	}
	sort.Strings(saved)
	summary := map[string]any{
		"exit_code":   resp.ExitCode,
		"timed_out":   resp.TimedOut,
		"stdout":      resp.Stdout,
		"stderr":      resp.Stderr,
		"saved_files": saved,
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return "error: cannot encode sandbox result"
	}
	return string(data)
}
