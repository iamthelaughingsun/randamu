package admin

import (
	"context"
	"net/http"
	"strings"

	"randamu/internal/httpapi"
)

type PricingStore interface {
	SetModelPrice(context.Context, string, float64, float64) error
	DeleteModelPrice(context.Context, string) error
}

func (h *Handler) registerPricing() {
	h.route("PUT /admin/v1/pricing", "admin", h.editPrice)
	h.route("DELETE /admin/v1/pricing", "admin", h.editPrice)
}

func (h *Handler) editPrice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model  string   `json:"model"`
		Input  *float64 `json:"input_usd"`
		Output *float64 `json:"output_usd"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := httpapi.ReadJSON(w, r, &body); err != nil || body.Model == "" || len(body.Model) > 1024 ||
		strings.TrimSpace(body.Model) != body.Model || strings.ContainsRune(body.Model, 0) {
		httpapi.WriteError(w, http.StatusBadRequest, "Укажите модель (до 1024 байт)")
		return
	}
	var err error
	if r.Method == http.MethodDelete {
		err = h.store.DeleteModelPrice(r.Context(), body.Model)
	} else {
		if body.Input == nil || body.Output == nil || *body.Input < 0 || *body.Output < 0 || *body.Input > 1e9 || *body.Output > 1e9 {
			httpapi.WriteError(w, http.StatusBadRequest, "Укажите обе ставки от 0 до 1 000 000 000 USD за миллион токенов")
			return
		}
		err = h.store.SetModelPrice(r.Context(), body.Model, *body.Input, *body.Output)
	}
	if err != nil {
		h.internal(w, "edit model price", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
