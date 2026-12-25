// Package webui serves the embedded frontend pages: the landing site, the
// admin Mini App and the user Mini App. All three are built by Vite from web/
// into dist/.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:dist
var files embed.FS

// Page returns a handler that serves page (e.g. "admin.html") at "/" and the
// shared hashed assets under /assets/. Every other path is a 404.
func Page(page string) http.Handler {
	sub, err := fs.Sub(files, "dist")
	if err != nil {
		sub = nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		path := r.URL.Path
		switch {
		case path == "/" || path == "/index.html" || path == "/"+page:
			serveFile(w, r, sub, page)
		case strings.HasPrefix(path, "/assets/"):
			serveFile(w, r, sub, strings.TrimPrefix(path, "/"))
		default:
			http.NotFound(w, r)
		}
	})
}

func serveFile(w http.ResponseWriter, r *http.Request, sub fs.FS, name string) {
	if sub == nil {
		placeholder(w, name)
		return
	}
	if _, err := fs.Stat(sub, name); err != nil {
		placeholder(w, name)
		return
	}
	http.ServeFileFS(w, r, sub, name)
}

func placeholder(w http.ResponseWriter, name string) {
	if !strings.HasSuffix(name, ".html") {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte("<!doctype html><p>UI is not built. Run <code>npm run build</code> in web/.</p>"))
}
