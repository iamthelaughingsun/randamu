// Package admin implements the administrative HTTP API: provider, user and
// key management plus pool statistics. It is protected by a static admin token.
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
	"net/url"
	"strconv"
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
	CreateProvider(ctx context.Context, name string, kind domain.ProviderKind,
		baseURL, pathPrefix, description string, defaultDailyTokens int64) (domain.Provider, error)
	ListProviders(ctx context.Context) ([]domain.Provider, error)
	GetProvider(ctx context.Context, id uuid.UUID) (domain.Provider, error)
	UpdateProvider(ctx context.Context, id uuid.UUID,
		baseURL, pathPrefix, description *string, enabled *bool, defaultDailyTokens *int64) (domain.Provider, error)
	DeleteProvider(ctx context.Context, id uuid.UUID) error

	CreateUser(ctx context.Context, email, name string) (domain.User, error)
	ListUsers(ctx context.Context) ([]domain.User, error)
	SetUserRank(ctx context.Context, id uuid.UUID, rank string) error
	EnsureTelegramAdmin(ctx context.Context, telegramID int64) (domain.User, error)
	CreateClientKey(ctx context.Context, userID uuid.UUID, name string, keyHash []byte, prefix string,
		limits domain.ClientKeyLimits) (domain.ClientKey, error)
	ListClientKeys(ctx context.Context) ([]domain.ClientKey, error)
	GetClientKey(ctx context.Context, id uuid.UUID) (domain.ClientKey, error)
	UpdateClientKeyLimits(ctx context.Context, id uuid.UUID, limits domain.ClientKeyLimits) error
	ClientKeyUsage(ctx context.Context, id uuid.UUID) (domain.ClientKeyUsage, error)
	RevokeClientKey(ctx context.Context, id uuid.UUID) error

	CreateUpstreamKey(ctx context.Context, providerID uuid.UUID, owner *uuid.UUID,
		label string, ciphertext []byte, fingerprint string, dailyTokens int64, email string) (domain.UpstreamKey, error)
	ListUpstreamKeys(ctx context.Context, providerID *uuid.UUID) ([]domain.UpstreamKey, error)
	ListUpstreamKeyExport(ctx context.Context, providerID *uuid.UUID) ([]domain.UpstreamKeyExport, error)
	SetUpstreamKeyStatus(ctx context.Context, id uuid.UUID, status domain.UpstreamKeyStatus) error
	DeleteUpstreamKey(ctx context.Context, id uuid.UUID) error

	Stats(ctx context.Context) (domain.Stats, error)
	ListRequestLogs(ctx context.Context, f store.RequestLogFilter) ([]domain.RequestLogEntry, error)
}

// Handler serves /admin/v1 routes.
type Handler struct {
	store Store
	box   *secrets.Box
	token string
	log   *slog.Logger
	mux   *http.ServeMux
	tg    *telegramAuth
}

// New builds the admin handler and registers its routes.
func New(st Store, box *secrets.Box, adminToken string, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	h := &Handler{store: st, box: box, token: adminToken, log: log, mux: http.NewServeMux()}

	h.mux.HandleFunc("GET /admin/v1/providers", h.listProviders)
	h.mux.HandleFunc("POST /admin/v1/providers", h.createProvider)
	h.mux.HandleFunc("GET /admin/v1/providers/{id}", h.getProvider)
	h.mux.HandleFunc("PATCH /admin/v1/providers/{id}", h.updateProvider)
	h.mux.HandleFunc("DELETE /admin/v1/providers/{id}", h.deleteProvider)

	h.mux.HandleFunc("GET /admin/v1/users", h.listUsers)
	h.mux.HandleFunc("POST /admin/v1/users", h.createUser)
	h.mux.HandleFunc("PATCH /admin/v1/users/{id}", h.updateUser)
	h.mux.HandleFunc("POST /admin/v1/users/{id}/client-keys", h.createClientKey)
	h.mux.HandleFunc("GET /admin/v1/client-keys", h.listClientKeys)
	h.mux.HandleFunc("PATCH /admin/v1/client-keys/{id}", h.updateClientKey)
	h.mux.HandleFunc("GET /admin/v1/client-keys/{id}/usage", h.clientKeyUsage)
	h.mux.HandleFunc("DELETE /admin/v1/client-keys/{id}", h.revokeClientKey)

	h.mux.HandleFunc("GET /admin/v1/upstream-keys", h.listUpstreamKeys)
	h.mux.HandleFunc("GET /admin/v1/upstream-keys/export", h.exportUpstreamKeys)
	h.mux.HandleFunc("POST /admin/v1/upstream-keys/import", h.importUpstreamKeys)
	h.mux.HandleFunc("POST /admin/v1/upstream-keys", h.createUpstreamKey)
	h.mux.HandleFunc("POST /admin/v1/upstream-keys/{id}/enable", h.enableUpstreamKey)
	h.mux.HandleFunc("POST /admin/v1/upstream-keys/{id}/disable", h.disableUpstreamKey)
	h.mux.HandleFunc("DELETE /admin/v1/upstream-keys/{id}", h.deleteUpstreamKey)

	h.mux.HandleFunc("GET /admin/v1/stats", h.stats)
	h.mux.HandleFunc("GET /admin/v1/logs", h.listLogs)
	h.mux.HandleFunc("POST /admin/v1/auth/telegram", h.telegramAuth)
	return h
}

// ServeHTTP enforces the admin token (or a Telegram admin session) on the
// /admin/v1 API. The admin UI itself is served by internal/webui.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/admin/v1/auth/telegram" {
		h.mux.ServeHTTP(w, r)
		return
	}
	if !h.authorized(httpapi.APIKey(r)) {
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

// --- providers ---

func (h *Handler) listProviders(w http.ResponseWriter, r *http.Request) {
	providers, err := h.store.ListProviders(r.Context())
	if err != nil {
		h.internal(w, "list providers", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, providers)
}

func (h *Handler) getProvider(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	provider, err := h.store.GetProvider(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "provider not found")
	case err != nil:
		h.internal(w, "get provider", err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, provider)
	}
}

func (h *Handler) createProvider(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name               string `json:"name"`
		Kind               string `json:"kind"`
		BaseURL            string `json:"base_url"`
		PathPrefix         string `json:"path_prefix"`
		Description        string `json:"description"`
		DefaultDailyTokens int64  `json:"default_daily_tokens"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.DefaultDailyTokens < 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "default_daily_tokens must not be negative")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "name is required")
		return
	}
	kind := domain.ProviderKind(strings.TrimSpace(body.Kind))
	if kind != domain.ProviderGemini && kind != domain.ProviderOpenAI {
		httpapi.WriteError(w, http.StatusBadRequest, "kind must be gemini or openai")
		return
	}
	baseURL, prefix, err := normalizeProviderURL(body.BaseURL, body.PathPrefix)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	provider, err := h.store.CreateProvider(r.Context(), body.Name, kind,
		baseURL, prefix, strings.TrimSpace(body.Description), body.DefaultDailyTokens)
	switch {
	case errors.Is(err, store.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, "a provider with this name already exists")
	case err != nil:
		h.internal(w, "create provider", err)
	default:
		h.log.Info("provider created", "provider", provider.Name, "kind", provider.Kind)
		httpapi.WriteJSON(w, http.StatusCreated, provider)
	}
}

func (h *Handler) updateProvider(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		BaseURL            *string `json:"base_url"`
		PathPrefix         *string `json:"path_prefix"`
		Description        *string `json:"description"`
		Enabled            *bool   `json:"enabled"`
		DefaultDailyTokens *int64  `json:"default_daily_tokens"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.DefaultDailyTokens != nil && *body.DefaultDailyTokens < 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "default_daily_tokens must not be negative")
		return
	}
	if body.BaseURL != nil || body.PathPrefix != nil {
		current, err := h.store.GetProvider(r.Context(), id)
		if err != nil {
			h.providerError(w, err)
			return
		}
		rawURL, rawPrefix := current.BaseURL, current.PathPrefix
		if body.BaseURL != nil {
			rawURL = *body.BaseURL
		}
		if body.PathPrefix != nil {
			rawPrefix = *body.PathPrefix
		}
		baseURL, prefix, err := normalizeProviderURL(rawURL, rawPrefix)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		body.BaseURL, body.PathPrefix = &baseURL, &prefix
	}
	if body.Description != nil {
		trimmed := strings.TrimSpace(*body.Description)
		body.Description = &trimmed
	}
	provider, err := h.store.UpdateProvider(r.Context(), id,
		body.BaseURL, body.PathPrefix, body.Description, body.Enabled, body.DefaultDailyTokens)
	if err != nil {
		h.providerError(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, provider)
}

func (h *Handler) deleteProvider(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	switch err := h.store.DeleteProvider(r.Context(), id); {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "provider not found")
	case err != nil:
		h.internal(w, "delete provider", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) providerError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "provider not found")
	case errors.Is(err, store.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, "a provider with this name already exists")
	default:
		h.internal(w, "provider", err)
	}
}

// normalizeProviderURL validates the base URL and normalizes the path prefix.
func normalizeProviderURL(rawURL, rawPrefix string) (string, string, error) {
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", "", errors.New("base_url must be an http(s) URL with a host")
	}
	prefix := strings.TrimSpace(rawPrefix)
	if prefix != "" && !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	return strings.TrimRight(rawURL, "/"), strings.TrimRight(prefix, "/"), nil
}

// --- users and client keys ---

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

func (h *Handler) updateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Rank string `json:"rank"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	rank := strings.TrimSpace(body.Rank)
	if rank != domain.RankUser && rank != domain.RankPremium && rank != domain.RankAdmin {
		httpapi.WriteError(w, http.StatusBadRequest, "rank must be user, premium or admin")
		return
	}
	if err := h.store.SetUserRank(r.Context(), id, rank); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, http.StatusNotFound, "user not found")
			return
		}
		h.internal(w, "set user rank", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"id": id, "rank": rank})
}

func (h *Handler) createClientKey(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Name          string `json:"name"`
		RPM           int    `json:"rpm"`
		RPD           int    `json:"rpd"`
		DailyTokens   int64  `json:"daily_tokens"`
		MonthlyTokens int64  `json:"monthly_tokens"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	limits := domain.ClientKeyLimits{
		RPM: body.RPM, RPD: body.RPD,
		DailyTokens: body.DailyTokens, MonthlyTokens: body.MonthlyTokens,
	}
	if limits.RPM < 0 || limits.RPD < 0 || limits.DailyTokens < 0 || limits.MonthlyTokens < 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "limits must not be negative")
		return
	}

	plaintext, hash, prefix, err := authkey.Generate()
	if err != nil {
		h.internal(w, "generate client key", err)
		return
	}
	key, err := h.store.CreateClientKey(r.Context(), userID, strings.TrimSpace(body.Name), hash, prefix, limits)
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

func (h *Handler) updateClientKey(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		RPM           *int   `json:"rpm"`
		RPD           *int   `json:"rpd"`
		DailyTokens   *int64 `json:"daily_tokens"`
		MonthlyTokens *int64 `json:"monthly_tokens"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	current, err := h.store.GetClientKey(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, http.StatusNotFound, "client key not found")
			return
		}
		h.internal(w, "get client key", err)
		return
	}
	limits := current.ClientKeyLimits
	if body.RPM != nil {
		limits.RPM = *body.RPM
	}
	if body.RPD != nil {
		limits.RPD = *body.RPD
	}
	if body.DailyTokens != nil {
		limits.DailyTokens = *body.DailyTokens
	}
	if body.MonthlyTokens != nil {
		limits.MonthlyTokens = *body.MonthlyTokens
	}
	if limits.RPM < 0 || limits.RPD < 0 || limits.DailyTokens < 0 || limits.MonthlyTokens < 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "limits must not be negative")
		return
	}
	if err := h.store.UpdateClientKeyLimits(r.Context(), id, limits); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, http.StatusNotFound, "client key not found or revoked")
			return
		}
		h.internal(w, "update client key limits", err)
		return
	}
	current.ClientKeyLimits = limits
	httpapi.WriteJSON(w, http.StatusOK, current)
}

func (h *Handler) clientKeyUsage(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	usage, err := h.store.ClientKeyUsage(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, http.StatusNotFound, "client key not found")
			return
		}
		h.internal(w, "client key usage", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, usage)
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

// --- upstream keys ---

func (h *Handler) listUpstreamKeys(w http.ResponseWriter, r *http.Request) {
	var providerID *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("provider_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "provider_id must be a UUID")
			return
		}
		providerID = &id
	}
	keys, err := h.store.ListUpstreamKeys(r.Context(), providerID)
	if err != nil {
		h.internal(w, "list upstream keys", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, keys)
}

func (h *Handler) createUpstreamKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProviderID  string `json:"provider_id"`
		APIKey      string `json:"api_key"`
		Label       string `json:"label"`
		OwnerUserID string `json:"owner_user_id"`
		DailyTokens int64  `json:"daily_tokens"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	providerID, err := uuid.Parse(strings.TrimSpace(body.ProviderID))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "provider_id is required and must be a UUID")
		return
	}
	apiKey := strings.TrimSpace(body.APIKey)
	if apiKey == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "api_key is required")
		return
	}
	if body.DailyTokens < 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "daily_tokens must not be negative")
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
		h.internal(w, "encrypt upstream key", err)
		return
	}
	fingerprint := hex.EncodeToString(authkey.Hash(apiKey))

	key, err := h.store.CreateUpstreamKey(r.Context(), providerID, owner,
		strings.TrimSpace(body.Label), ciphertext, fingerprint, body.DailyTokens, "")
	switch {
	case errors.Is(err, store.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, "this key is already configured for the provider")
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "provider or owner user not found")
	case err != nil:
		h.internal(w, "create upstream key", err)
	default:
		h.log.Info("upstream key added to pool", "key_id", key.ID, "provider_id", providerID)
		httpapi.WriteJSON(w, http.StatusCreated, key)
	}
}

func (h *Handler) enableUpstreamKey(w http.ResponseWriter, r *http.Request) {
	h.setUpstreamKeyStatus(w, r, domain.UpstreamKeyActive)
}

func (h *Handler) disableUpstreamKey(w http.ResponseWriter, r *http.Request) {
	h.setUpstreamKeyStatus(w, r, domain.UpstreamKeyDisabled)
}

func (h *Handler) setUpstreamKeyStatus(w http.ResponseWriter, r *http.Request, status domain.UpstreamKeyStatus) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	err := h.store.SetUpstreamKeyStatus(r.Context(), id, status)
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "upstream key not found")
	case err != nil:
		h.internal(w, "set upstream key status", err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, map[string]string{"status": string(status)})
	}
}

func (h *Handler) deleteUpstreamKey(w http.ResponseWriter, r *http.Request) {
	id, ok := h.pathID(w, r)
	if !ok {
		return
	}
	err := h.store.DeleteUpstreamKey(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "upstream key not found")
	case err != nil:
		h.internal(w, "delete upstream key", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) listLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var f store.RequestLogFilter
	if raw := strings.TrimSpace(q.Get("client_key_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "client_key_id must be a UUID")
			return
		}
		f.ClientKeyID = &id
	}
	if raw := strings.TrimSpace(q.Get("provider_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "provider_id must be a UUID")
			return
		}
		f.ProviderID = &id
	}
	if raw := strings.TrimSpace(q.Get("status")); raw != "" {
		status, err := strconv.Atoi(raw)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "status must be an integer")
			return
		}
		f.Status = &status
	}
	if raw := strings.TrimSpace(q.Get("before_id")); raw != "" {
		before, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || before < 0 {
			httpapi.WriteError(w, http.StatusBadRequest, "before_id must be a non-negative integer")
			return
		}
		f.BeforeID = before
	}
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit <= 0 {
			httpapi.WriteError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		f.Limit = limit
	}
	entries, err := h.store.ListRequestLogs(r.Context(), f)
	if err != nil {
		h.internal(w, "list logs", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, entries)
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
