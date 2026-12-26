package admin

import (
	"context"
	"encoding/base64"
	"errors"
	"image/jpeg"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"randamu/internal/httpapi"
	"randamu/internal/store"
)

type ContentStore interface {
	ProviderGuides(context.Context, string) ([]store.ProviderGuide, error)
	UpdateGuide(context.Context, store.ProviderGuide) error
	Announcements(context.Context, bool) ([]store.Announcement, error)
	SaveAnnouncement(context.Context, store.Announcement) (store.Announcement, error)
	DeleteAnnouncement(context.Context, uuid.UUID) error
}

func (h *Handler) registerContent() {
	h.route("GET /admin/v1/content", "support", h.content)
	h.route("PUT /admin/v1/content/guides/{id}", "admin", h.updateGuide)
	h.route("POST /admin/v1/content/announcements", "admin", h.saveAnnouncement)
	h.route("PUT /admin/v1/content/announcements/{id}", "admin", h.saveAnnouncement)
	h.route("DELETE /admin/v1/content/announcements/{id}", "admin", h.deleteAnnouncement)
}

func (h *Handler) content(w http.ResponseWriter, r *http.Request) {
	guides, err := h.store.ProviderGuides(r.Context(), "")
	if err != nil {
		h.internal(w, "list guides", err)
		return
	}
	items, err := h.store.Announcements(r.Context(), true)
	if err != nil {
		h.internal(w, "list announcements", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"guides": guides, "announcements": items})
}

func contentText(text string, limit int) bool {
	return strings.TrimSpace(text) != "" && !strings.ContainsRune(text, 0) && utf8.RuneCountInString(text) <= limit
}

func guideImage(image, issuer string) bool {
	if image == "" || image == issuer {
		return true
	}
	data, ok := strings.CutPrefix(image, "data:image/jpeg;base64,")
	if !ok || len(data) > 200000 {
		return false
	}
	cfg, err := jpeg.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	return err == nil && cfg.Width <= 1280 && cfg.Height <= 1280
}

func (h *Handler) updateGuide(w http.ResponseWriter, r *http.Request) {
	var guide store.ProviderGuide
	if err := httpapi.ReadJSON(w, r, &guide); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "Проверьте размер инструкции и изображений.")
		return
	}
	guide.ID = r.PathValue("id")
	if !contentText(guide.Title, 100) || !contentText(guide.Cost, 1500) || !contentText(guide.Troubleshooting, 3000) || len(guide.Steps) < 1 || len(guide.Steps) > 12 {
		httpapi.WriteError(w, http.StatusBadRequest, "Заполните все поля и добавьте от 1 до 12 шагов.")
		return
	}
	for _, step := range guide.Steps {
		if !contentText(step.Text, 1000) || !guideImage(step.Image, guide.ID) {
			httpapi.WriteError(w, http.StatusBadRequest, "Проверьте текст и изображение каждого шага.")
			return
		}
	}
	if err := h.store.UpdateGuide(r.Context(), guide); err != nil {
		h.contentError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func announcementID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || id == uuid.Nil {
		httpapi.WriteError(w, http.StatusBadRequest, "Неверный идентификатор объявления.")
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) saveAnnouncement(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title     string `json:"title"`
		Body      string `json:"body"`
		Published bool   `json:"published"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil || !contentText(body.Title, 100) || !contentText(body.Body, 2000) {
		httpapi.WriteError(w, http.StatusBadRequest, "Укажите заголовок до 100 символов и текст до 2000 символов.")
		return
	}
	item := store.Announcement{Title: strings.TrimSpace(body.Title), Body: strings.TrimSpace(body.Body), Published: body.Published}
	status := http.StatusCreated
	if r.Method == http.MethodPut {
		id, ok := announcementID(w, r)
		if !ok {
			return
		}
		item.ID = id
		status = http.StatusOK
	}
	saved, err := h.store.SaveAnnouncement(r.Context(), item)
	if err != nil {
		h.contentError(w, err)
		return
	}
	httpapi.WriteJSON(w, status, saved)
}

func (h *Handler) deleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	id, ok := announcementID(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteAnnouncement(r.Context(), id); err != nil {
		h.contentError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) contentError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		httpapi.WriteError(w, http.StatusNotFound, "Запись не найдена. Обновите страницу.")
		return
	}
	h.internal(w, "update content", err)
}
