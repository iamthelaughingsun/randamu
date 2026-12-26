package userapi

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"randamu/internal/httpapi"
	"randamu/internal/store"
)

type GameStore interface {
	GameProfile(context.Context, uuid.UUID) (store.GameProfile, error)
}

func (h *Handler) registerGame() {
	h.mux.HandleFunc("GET /app/v1/game", func(w http.ResponseWriter, r *http.Request) {
		game, err := h.store.GameProfile(r.Context(), userFrom(r).ID)
		if err != nil {
			h.log.Error("get game profile", "error", err)
			httpapi.WriteError(w, 500, "internal error")
			return
		}
		httpapi.WriteJSON(w, 200, game)
	})
}
