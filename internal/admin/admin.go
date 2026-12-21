// Package admin implements the administrative HTTP API: user and key
// management plus pool statistics. It is protected by a static admin token.
package admin

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"

	"github.com/google/uuid"

	"randamu/internal/authkey"
	"randamu/internal/domain"
	"randamu/internal/httpapi"
	"randamu/internal/secrets"
	"randamu/internal/store"
)

// Store is the persistence dependency of the admin API.
type Store interface {
	CreateUser(ctx context.Context, email, name string) (domain.User, error)
	ListUsers(ctx context.Context) ([]domain.User, error)
	CreateClientKey(ctx context.Context, userID uuid.UUID, name string, keyHash []byte, prefix string) (domain.ClientKey, error)
	ListClientKeys(ctx context.Context) ([]domain.ClientKey, error)
	RevokeClientKey(ctx context.Context, id uuid.UUID) error
	CreateGeminiKey(ctx context.Context, owner *uuid.UUID, label string, ciphertext []byte, fingerprint string) (domain.GeminiKey, error)
	ListGeminiKeys(ctx context.Context) ([]domain.GeminiKey, error)
	SetGeminiKeyStatus(ctx context.Context, id uuid.UUID, status domain.GeminiKeyStatus) error
	DeleteGeminiKey(ctx context.Context, id uuid.UUID) error
	Stats(ctx context.Context) (domain.Stats, error)
}

// Handler serves /admin/v1 routes.
type Handler struct {
	store Store
	box   *secrets.Box
	token string
	log   *slog.Logger
	mux   *http.ServeMux
}

// New builds the admin handler and registers its routes.
func New(st Store, box *secrets.Box, adminToken string, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	h := &Handler{store: st, box: box, token: adminToken, log: log, mux: http.NewServeMux()}

	h.mux.HandleFunc("GET /admin/v1/users", h.listUsers)
	h.mux.HandleFunc("POST /admin/v1/users", h.createUser)
	h.mux.HandleFunc("POST /admin/v1/users/{id}/client-keys", h.createClientKey)
	h.mux.HandleFunc("GET /admin/v1/client-keys", h.listClientKeys)
	h.mux.HandleFunc("DELETE /admin/v1/client-keys/{id}", h.revokeClientKey)
	h.mux.HandleFunc("GET /admin/v1/gemini-keys", h.listGeminiKeys)
	h.mux.HandleFunc("POST /admin/v1/gemini-keys", h.createGeminiKey)
	h.mux.HandleFunc("POST /admin/v1/gemini-keys/{id}/enable", h.enableGeminiKey)
	h.mux.HandleFunc("POST /admin/v1/gemini-keys/{id}/disable", h.disableGeminiKey)
	h.mux.HandleFunc("DELETE /admin/v1/gemini-keys/{id}", h.deleteGeminiKey)
	h.mux.HandleFunc("GET /admin/v1/stats", h.stats)
	return h
}

// ServeHTTP enforces the admin bearer token, then routes the request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !tokenEqual(httpapi.APIKey(r), h.token) {
		httpapi.WriteError(w, http.StatusUnauthorized, "valid admin token required")
		return
	}
	h.mux.ServeHTTP(w, r)
}

func tokenEqual(got, want string) bool {
	// Hash first so the comparison is constant time regardless of length.
	a, b := sha256.Sum256([]byte(got)), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.store.ListUsers(r.Context())
	if err != nil {
		h.internal(w, "list users", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, users)
}

func (h *Handler) createUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	body.Email = strings.TrimSpace(body.Email)
	if addr, err := mail.ParseAddress(body.Email); err != nil || addr.Address != body.Email {
		httpapi.WriteError(w, http.StatusBadRequest, "valid email is required")
		return
	}
	user, err := h.store.CreateUser(r.Context(), body.Email, strings.TrimSpace(body.Name))
	switch {
	case errors.Is(err, store.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, "a user with this email already exists")
	case err != nil:
		h.internal(w, "create user", err)
	default:
		httpapi.WriteJSON(w, http.StatusCreated, user)
	}
}

type createdClientKey struct {
	domain.ClientKey
	Key string `json:"key"` // shown exactly once
}

func (h *Handler) createClientKey(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	plaintext, hash, prefix, err := authkey.Generate()
	if err != nil {
		h.internal(w, "generate client key", err)
		return
	}
	key, err := h.store.CreateClientKey(r.Context(), userID, strings.TrimSpace(body.Name), hash, prefix)
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "user not found")
	case err != nil:
		h.internal(w, "create client key", err)
	default:
		httpapi.WriteJSON(w, http.StatusCreated, createdClientKey{ClientKey: key, Key: plaintext})
	}
}

func (h *Handler) listClientKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.store.ListClientKeys(r.Context())
	if err != nil {
		h.internal(w, "list client keys", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, keys)
}

func (h *Handler) revokeClientKey(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	err := h.store.RevokeClientKey(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "client key not found or already revoked")
	case err != nil:
		h.internal(w, "revoke client key", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) listGeminiKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.store.ListGeminiKeys(r.Context())
	if err != nil {
		h.internal(w, "list gemini keys", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, keys)
}

func (h *Handler) createGeminiKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		APIKey      string `json:"api_key"`
		Label       string `json:"label"`
		OwnerUserID string `json:"owner_user_id"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	apiKey := strings.TrimSpace(body.APIKey)
	if apiKey == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "api_key is required")
		return
	}
	var owner *uuid.UUID
	if body.OwnerUserID != "" {
		id, err := uuid.Parse(body.OwnerUserID)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "owner_user_id must be a UUID")
			return
		}
		owner = &id
	}

	ciphertext, err := h.box.Encrypt([]byte(apiKey))
	if err != nil {
		h.internal(w, "encrypt gemini key", err)
		return
	}
	fingerprint := hex.EncodeToString(authkey.Hash(apiKey))

	key, err := h.store.CreateGeminiKey(r.Context(), owner, strings.TrimSpace(body.Label), ciphertext, fingerprint)
	switch {
	case errors.Is(err, store.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, "this Gemini key is already in the pool")
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "owner user not found")
	case err != nil:
		h.internal(w, "create gemini key", err)
	default:
		h.log.Info("gemini key added to pool", "key_id", key.ID, "owner", owner)
		httpapi.WriteJSON(w, http.StatusCreated, key)
	}
}

func (h *Handler) enableGeminiKey(w http.ResponseWriter, r *http.Request) {
	h.setGeminiKeyStatus(w, r, domain.GeminiKeyActive)
}

func (h *Handler) disableGeminiKey(w http.ResponseWriter, r *http.Request) {
	h.setGeminiKeyStatus(w, r, domain.GeminiKeyDisabled)
}

func (h *Handler) setGeminiKeyStatus(w http.ResponseWriter, r *http.Request, status domain.GeminiKeyStatus) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	err := h.store.SetGeminiKeyStatus(r.Context(), id, status)
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "Gemini key not found")
	case err != nil:
		h.internal(w, "set gemini key status", err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, map[string]string{"status": string(status)})
	}
}

func (h *Handler) deleteGeminiKey(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	err := h.store.DeleteGeminiKey(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "Gemini key not found")
	case err != nil:
		h.internal(w, "delete gemini key", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	st, err := h.store.Stats(r.Context())
	if err != nil {
		h.internal(w, "stats", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, st)
}

// pathID parses the {id} path segment as a UUID.
func (h *Handler) pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "id must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) internal(w http.ResponseWriter, op string, err error) {
	h.log.Error("admin request failed", "operation", op, "error", err)
	httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
}
