// Package userapi implements the self-service API behind the user Telegram
// Mini App: Telegram login, listing/creating/revoking own client keys and
// their quota usage.
package userapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"randamu/internal/authkey"
	"randamu/internal/domain"
	"randamu/internal/httpapi"
	"randamu/internal/store"
	"randamu/internal/tgauth"
)

const (
	initMaxAge      = 24 * time.Hour
	userSessionTTL  = 30 * 24 * time.Hour
	maxKeyNameRunes = 100
)

// Store is the persistence dependency of the user API.
type Store interface {
	GetOrCreateTelegramUser(ctx context.Context, telegramID int64, name string) (domain.User, error)
	ListUserClientKeys(ctx context.Context, userID uuid.UUID) ([]domain.ClientKey, error)
	GetUserClientKey(ctx context.Context, userID, id uuid.UUID) (domain.ClientKey, error)
	CreateClientKey(ctx context.Context, userID uuid.UUID, name string, keyHash []byte,
		prefix string, limits domain.ClientKeyLimits) (domain.ClientKey, error)
	RevokeUserClientKey(ctx context.Context, userID, id uuid.UUID) error
	ClientKeyUsage(ctx context.Context, id uuid.UUID) (domain.ClientKeyUsage, error)
}

// Handler serves /app/v1 routes.
type Handler struct {
	store    Store
	botToken string
	sessions *tgauth.Sessions
	log      *slog.Logger
	mux      *http.ServeMux
}

// New builds the user API handler. When botToken is empty Telegram login is
// disabled and authenticated endpoints reject every token.
func New(st Store, adminToken, botToken string, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	h := &Handler{store: st, botToken: strings.TrimSpace(botToken), log: log, mux: http.NewServeMux()}
	if h.botToken != "" {
		h.sessions = tgauth.NewSessions(adminToken)
	}
	h.mux.HandleFunc("POST /app/v1/auth/telegram", h.authTelegram)
	h.mux.HandleFunc("GET /app/v1/me", h.me)
	h.mux.HandleFunc("GET /app/v1/client-keys", h.listClientKeys)
	h.mux.HandleFunc("POST /app/v1/client-keys", h.createClientKey)
	h.mux.HandleFunc("DELETE /app/v1/client-keys/{id}", h.revokeClientKey)
	return h
}

type ctxKey struct{}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/app/v1/auth/telegram" {
		h.mux.ServeHTTP(w, r)
		return
	}
	user, ok := h.authenticate(r)
	if !ok {
		httpapi.WriteError(w, http.StatusUnauthorized, "valid user session required")
		return
	}
	h.mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, user)))
}

func (h *Handler) authenticate(r *http.Request) (domain.User, bool) {
	if h.sessions == nil {
		return domain.User{}, false
	}
	role, telegramID, ok := h.sessions.Verify(httpapi.APIKey(r), time.Now())
	if !ok || role != tgauth.RoleUser {
		return domain.User{}, false
	}
	// Resolve the Telegram identity to a randamu user (created on first login).
	user, err := h.store.GetOrCreateTelegramUser(r.Context(), telegramID, "")
	if err != nil {
		h.log.Error("resolve telegram user", "telegram_id", telegramID, "error", err)
		return domain.User{}, false
	}
	return user, true
}

func userFrom(r *http.Request) domain.User {
	user, _ := r.Context().Value(ctxKey{}).(domain.User)
	return user
}

func (h *Handler) authTelegram(w http.ResponseWriter, r *http.Request) {
	if h.sessions == nil {
		httpapi.WriteError(w, http.StatusServiceUnavailable, "telegram login is not configured")
		return
	}
	var body struct {
		InitData string `json:"init_data"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	tgUser, err := tgauth.ValidateInitData(body.InitData, h.botToken, time.Now(), initMaxAge)
	if err != nil {
		httpapi.WriteError(w, http.StatusUnauthorized, "invalid telegram init data")
		return
	}
	name := strings.TrimSpace(tgUser.FirstName + " " + tgUser.LastName)
	if name == "" {
		name = tgUser.Username
	}
	user, err := h.store.GetOrCreateTelegramUser(r.Context(), tgUser.ID, name)
	if err != nil {
		h.log.Error("get or create telegram user", "telegram_id", tgUser.ID, "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	expires := time.Now().Add(userSessionTTL)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"token":      h.sessions.Issue(tgauth.RoleUser, tgUser.ID, expires),
		"expires_at": expires.UTC(),
		"user":       user,
		"telegram":   tgUser,
	})
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, userFrom(r))
}

// ClientKeyView is a client key together with its current quota usage.
type ClientKeyView struct {
	domain.ClientKey
	RequestsToday   int64 `json:"requests_today"`
	TokensToday     int64 `json:"tokens_today"`
	TokensThisMonth int64 `json:"tokens_this_month"`
}

func (h *Handler) listClientKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.store.ListUserClientKeys(r.Context(), userFrom(r).ID)
	if err != nil {
		h.log.Error("list user client keys", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	views := make([]ClientKeyView, 0, len(keys))
	for _, k := range keys {
		view := ClientKeyView{ClientKey: k}
		if usage, err := h.store.ClientKeyUsage(r.Context(), k.ID); err == nil {
			view.RequestsToday = usage.RequestsToday
			view.TokensToday = usage.TokensToday
			view.TokensThisMonth = usage.TokensThisMonth
		}
		views = append(views, view)
	}
	httpapi.WriteJSON(w, http.StatusOK, views)
}

func (h *Handler) createClientKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(body.Name)
	if len([]rune(name)) > maxKeyNameRunes {
		httpapi.WriteError(w, http.StatusBadRequest, "name is too long")
		return
	}
	plaintext, hash, prefix, err := authkey.Generate()
	if err != nil {
		h.log.Error("generate client key", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	key, err := h.store.CreateClientKey(r.Context(), userFrom(r).ID, name, hash, prefix, domain.ClientKeyLimits{})
	if err != nil {
		h.log.Error("create client key", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	httpapi.WriteJSON(w, http.StatusCreated, map[string]any{
		"id":         key.ID,
		"name":       key.Name,
		"prefix":     key.Prefix,
		"created_at": key.CreatedAt,
		"key":        plaintext,
	})
}

func (h *Handler) revokeClientKey(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid client key id")
		return
	}
	userID := userFrom(r).ID
	if _, err := h.store.GetUserClientKey(r.Context(), userID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, http.StatusNotFound, "client key not found")
			return
		}
		h.log.Error("get user client key", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := h.store.RevokeUserClientKey(r.Context(), userID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, http.StatusNotFound, "client key not found or already revoked")
			return
		}
		h.log.Error("revoke user client key", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
