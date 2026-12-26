package userapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"randamu/internal/httpapi"
	"randamu/internal/store"
)

type ContentStore interface {
	ProviderGuides(context.Context, string) ([]store.ProviderGuide, error)
	Announcements(context.Context, bool) ([]store.Announcement, error)
}

func (h *Handler) registerContent() {
	h.mux.HandleFunc("GET /app/v1/content", h.announcements)
	h.mux.HandleFunc("GET /app/v1/content/guides/{id}", h.providerGuide)
}

func (h *Handler) announcements(w http.ResponseWriter, r *http.Request) {
	items, err := h.store.Announcements(r.Context(), false)
	if err != nil {
		h.log.Error("list announcements", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "cannot load announcements")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, items)
}

// A protocol-compatible proxy is not the issuer of the original provider's keys.
func guideID(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "generativelanguage.googleapis.com":
		return "gemini"
	case "api.groq.com":
		return "groq"
	}
	return ""
}

func (h *Handler) providerGuide(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid provider ID")
		return
	}
	p, err := h.store.GetProvider(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !p.Enabled) {
		httpapi.WriteError(w, http.StatusNotFound, "provider not found")
		return
	}
	if err == nil {
		issuer := guideID(p.BaseURL)
		if issuer == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var guides []store.ProviderGuide
		guides, err = h.store.ProviderGuides(r.Context(), issuer)
		if err == nil && len(guides) > 0 {
			httpapi.WriteJSON(w, http.StatusOK, guides[0])
			return
		}
	}
	h.log.Error("load provider guide", "provider", id, "error", err)
	httpapi.WriteError(w, http.StatusInternalServerError, "cannot load guide")
}
