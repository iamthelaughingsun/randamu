package admin

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// uiFiles embeds the built React admin panel (web/). `npm run build` writes
// the bundle to internal/admin/ui/dist; ui/index.html is the placeholder
// served when the frontend has not been built.
//
//go:embed all:ui
var uiFiles embed.FS

// serveUI serves the embedded admin panel. It is reachable without the admin
// token because the panel itself contains no secrets: it asks the operator for
// the token and sends it to the /admin/v1 API.
func (h *Handler) serveUI(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/admin/")
	if name == "" {
		name = "index.html"
	}
	if sub, err := fs.Sub(uiFiles, "ui/dist"); err == nil {
		if _, statErr := fs.Stat(sub, name); statErr == nil {
			http.ServeFileFS(w, r, sub, name)
			return
		}
		if name != "index.html" {
			http.NotFound(w, r)
			return
		}
	}
	data, err := uiFiles.ReadFile("ui/index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}
