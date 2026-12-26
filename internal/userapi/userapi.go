// Package userapi implements the self-service API behind the user Telegram
// Mini App: Telegram login, contributing upstream API keys to the shared
// pool, own client keys and quota usage.
package userapi

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"randamu/internal/authkey"
	"randamu/internal/domain"
	"randamu/internal/httpapi"
	"randamu/internal/secrets"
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
	ContentStore
	GameStore
	LoginTelegramUser(ctx context.Context, telegramID int64, name string, authDate int64) (domain.User, int64, error)
	SessionUser(ctx context.Context, telegramID, version int64) (domain.User, error)
	GetTelegramUser(ctx context.Context, telegramID int64) (domain.User, error)
	GetCharacter(ctx context.Context, id uuid.UUID) (domain.CharacterProfile, error)
	SaveCharacter(ctx context.Context, id uuid.UUID, hero domain.Character) (domain.CharacterProfile, error)
	ListUserClientKeys(ctx context.Context, userID uuid.UUID) ([]domain.ClientKey, error)
	GetUserClientKey(ctx context.Context, userID, id uuid.UUID) (domain.ClientKey, error)
	CreateClientKey(ctx context.Context, userID uuid.UUID, name string, keyHash []byte,
		prefix string, limits domain.ClientKeyLimits) (domain.ClientKey, error)
	RevokeUserClientKey(ctx context.Context, userID, id uuid.UUID) error
	ClientKeyUsage(ctx context.Context, id uuid.UUID) (domain.ClientKeyUsage, error)

	ListProviders(ctx context.Context) ([]domain.Provider, error)
	GetProvider(ctx context.Context, id uuid.UUID) (domain.Provider, error)
	CreateUpstreamKey(ctx context.Context, providerID uuid.UUID, owner *uuid.UUID,
		label string, ciphertext []byte, fingerprint string, dailyTokens int64, email string) (domain.UpstreamKey, error)
	ListUserUpstreamKeys(ctx context.Context, userID uuid.UUID) ([]domain.UserUpstreamKey, error)
	GetUserUpstreamKey(ctx context.Context, userID, id uuid.UUID) (domain.UpstreamKey, error)
	DeleteUserUpstreamKey(ctx context.Context, userID, id uuid.UUID) error
	UpstreamKeyTokensToday(ctx context.Context, keyID uuid.UUID) (int64, error)
	UpstreamKeyCapacityToday(ctx context.Context, keyID uuid.UUID) (int64, error)
	UserEntitlement(ctx context.Context, userID uuid.UUID) (domain.Entitlement, error)
}

// Handler serves /app/v1 routes.
type Handler struct {
	store       Store
	box         *secrets.Box
	botToken    string
	botAPIToken string
	sessions    *tgauth.Sessions
	log         *slog.Logger
	mux         *http.ServeMux
	httpClient  *http.Client

	botUserMu   sync.Mutex
	botUsername string
}

// New builds the user API handler. When botToken is empty Telegram login is
// disabled and authenticated endpoints reject every token.
func New(st Store, box *secrets.Box, adminToken, botToken string, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	h := &Handler{
		store:      st,
		box:        box,
		botToken:   strings.TrimSpace(botToken),
		log:        log,
		mux:        http.NewServeMux(),
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
	if h.botToken != "" {
		h.sessions = tgauth.NewSessions(adminToken)
	}
	h.registerContent()
	h.registerGame()
	h.mux.HandleFunc("POST /app/v1/auth/telegram", h.authTelegram)
	h.mux.HandleFunc("POST /app/v1/auth/telegram-login", h.authTelegramLogin)
	h.mux.HandleFunc("GET /app/v1/auth/config", h.authConfig)
	h.mux.HandleFunc("GET /app/v1/bot/access", h.botAccess)
	h.mux.HandleFunc("GET /app/v1/me", h.me)
	h.mux.HandleFunc("PUT /app/v1/character", h.saveCharacter)
	h.mux.HandleFunc("GET /app/v1/entitlement", h.entitlement)
	h.mux.HandleFunc("GET /app/v1/providers", h.listProviders)
	h.mux.HandleFunc("GET /app/v1/client-keys", h.listClientKeys)
	h.mux.HandleFunc("POST /app/v1/client-keys", h.createClientKey)
	h.mux.HandleFunc("DELETE /app/v1/client-keys/{id}", h.revokeClientKey)
	h.mux.HandleFunc("GET /app/v1/upstream-keys", h.listUpstreamKeys)
	h.mux.HandleFunc("POST /app/v1/upstream-keys", h.createUpstreamKey)
	h.mux.HandleFunc("DELETE /app/v1/upstream-keys/{id}", h.deleteUpstreamKey)
	return h
}

type ctxKey struct{}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if (r.Method == http.MethodPost && (r.URL.Path == "/app/v1/auth/telegram" || r.URL.Path == "/app/v1/auth/telegram-login")) ||
		(r.Method == http.MethodGet && (r.URL.Path == "/app/v1/auth/config" || r.URL.Path == "/app/v1/bot/access")) {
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
	role, telegramID, version, ok := h.sessions.VerifyVersion(httpapi.APIKey(r), time.Now())
	if !ok || role != tgauth.RoleUser {
		return domain.User{}, false
	}
	// Resolve the Telegram identity to a randamu user (created on first login).
	user, err := h.store.SessionUser(r.Context(), telegramID, version)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			h.log.Error("resolve telegram user", "telegram_id", telegramID, "error", err)
		}
		return domain.User{}, false
	}
	return user, true
}

// Authenticate resolves the user session of a request. It is used by the Go
// gateway to authorize proxying to the agent service.
func (h *Handler) Authenticate(r *http.Request) (domain.User, bool) {
	return h.authenticate(r)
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
	h.issueUserSession(w, r, tgUser)
}

// authTelegramLogin verifies a Telegram Login Widget payload. The widget sends
// flat top-level fields (id, first_name, auth_date, hash), signed with
// HMAC-SHA256 keyed by SHA256(bot_token) — unlike WebApp initData.
func (h *Handler) authTelegramLogin(w http.ResponseWriter, r *http.Request) {
	if h.sessions == nil {
		httpapi.WriteError(w, http.StatusServiceUnavailable, "telegram login is not configured")
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid login payload")
		return
	}
	values := make(map[string]string, len(raw))
	for k, v := range raw {
		switch t := v.(type) {
		case string:
			values[k] = t
		case json.Number:
			values[k] = t.String()
		}
	}
	tgUser, err := tgauth.ValidateLoginWidget(values, h.botToken, time.Now(), initMaxAge)
	if err != nil {
		httpapi.WriteError(w, http.StatusUnauthorized, "invalid telegram login")
		return
	}
	h.issueUserSession(w, r, tgUser)
}

func (h *Handler) issueUserSession(w http.ResponseWriter, r *http.Request, tgUser tgauth.User) {
	name := strings.TrimSpace(tgUser.FirstName + " " + tgUser.LastName)
	if name == "" {
		name = tgUser.Username
	}
	user, version, err := h.store.LoginTelegramUser(r.Context(), tgUser.ID, name, tgUser.AuthDate)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.WriteError(w, http.StatusForbidden, "account suspended or fresh Telegram login required")
		return
	}
	if err != nil {
		h.log.Error("get or create telegram user", "telegram_id", tgUser.ID, "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	expires := time.Now().Add(userSessionTTL)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"token":      h.sessions.IssueVersion(tgauth.RoleUser, tgUser.ID, expires, version),
		"expires_at": expires.UTC(),
		"user":       user,
		"telegram":   tgUser,
	})
}

// SetBotAPIToken enables the community-bot access endpoint with a shared
// secret. An empty token keeps it disabled.
func (h *Handler) SetBotAPIToken(token string) {
	h.botAPIToken = strings.TrimSpace(token)
}

// botAccess lets the community-bot check whether a Telegram user may chat in
// randamu: only users who contributed an active upstream key (or premium and
// admins) are allowed. It requires the shared bot secret, never a user token.
func (h *Handler) botAccess(w http.ResponseWriter, r *http.Request) {
	if h.botAPIToken == "" {
		httpapi.WriteError(w, http.StatusServiceUnavailable, "bot access is not configured")
		return
	}
	supplied := strings.TrimSpace(r.Header.Get("X-Bot-Token"))
	if supplied == "" {
		supplied = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	if subtle.ConstantTimeCompare([]byte(supplied), []byte(h.botAPIToken)) != 1 {
		httpapi.WriteError(w, http.StatusUnauthorized, "invalid bot token")
		return
	}
	tgID, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("telegram_id")), 10, 64)
	if err != nil || tgID <= 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "telegram_id is required")
		return
	}
	user, err := h.store.GetTelegramUser(r.Context(), tgID)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.WriteJSON(w, http.StatusOK, map[string]any{"allowed": false, "reason": "not_registered"})
		return
	}
	if err != nil {
		h.log.Error("bot access lookup", "telegram_id", tgID, "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	ent, err := h.store.UserEntitlement(r.Context(), user.ID)
	if err != nil {
		h.log.Error("bot access entitlement", "telegram_id", tgID, "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	allowed := ent.Unlimited || ent.ContributedKeys > 0
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"allowed":          allowed,
		"rank":             ent.Rank,
		"contributed_keys": ent.ContributedKeys,
		"unlimited":        ent.Unlimited,
		"name":             user.Name,
	})
}

// authConfig exposes the public login configuration needed to render the
// Telegram Login Widget.
func (h *Handler) authConfig(w http.ResponseWriter, r *http.Request) {
	username := ""
	if h.sessions != nil {
		username = h.botUsernameValue(r.Context())
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"telegram_login": h.sessions != nil && username != "",
		"bot_username":   username,
	})
}

func (h *Handler) botUsernameValue(ctx context.Context) string {
	h.botUserMu.Lock()
	defer h.botUserMu.Unlock()
	if h.botUsername != "" || h.botToken == "" {
		return h.botUsername
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.telegram.org/bot"+h.botToken+"/getMe", nil)
	if err != nil {
		return ""
	}
	resp, err := h.httpClient.Do(req)
	if err != nil {
		h.log.Warn("telegram getMe failed", "error", err)
		return ""
	}
	defer resp.Body.Close()
	var out struct {
		OK     bool `json:"ok"`
		Result struct {
			Username string `json:"username"`
		} `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil || !out.OK {
		return ""
	}
	h.botUsername = strings.TrimSpace(out.Result.Username)
	return h.botUsername
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	profile, err := h.store.GetCharacter(r.Context(), u.ID)
	if err != nil {
		h.log.Error("read character", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, struct {
		domain.User
		domain.CharacterProfile
	}{u, profile})
}

func (h *Handler) saveCharacter(w http.ResponseWriter, r *http.Request) {
	var hero domain.Character
	if err := httpapi.ReadJSON(w, r, &hero); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid character")
		return
	}
	hero.Name = strings.TrimSpace(hero.Name)
	if hero.Name == "" || utf8.RuneCountInString(hero.Name) > 24 || strings.IndexFunc(hero.Name, unicode.IsControl) >= 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid character name")
		return
	}
	switch hero.Class {
	case "knight", "mage", "ranger", "rogue":
	default:
		httpapi.WriteError(w, http.StatusBadRequest, "invalid character class")
		return
	}
	if hero.Skin == nil || *hero.Skin >= 6 || hero.Hair == nil || *hero.Hair >= 6 ||
		hero.HairColor == nil || *hero.HairColor >= 8 || hero.Outfit == nil || *hero.Outfit >= 8 ||
		hero.Eyes == nil || *hero.Eyes >= 6 {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid appearance")
		return
	}
	profile, err := h.store.SaveCharacter(r.Context(), userFrom(r).ID, hero)
	if err != nil {
		h.log.Error("save character", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, profile)
}

func (h *Handler) entitlement(w http.ResponseWriter, r *http.Request) {
	ent, err := h.store.UserEntitlement(r.Context(), userFrom(r).ID)
	if err != nil {
		h.log.Error("user entitlement", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, ent)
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

// --- contributed upstream keys ---

// ProviderView is the public part of a provider shown in the contribution form.
type ProviderView struct {
	ID                 uuid.UUID           `json:"id"`
	Name               string              `json:"name"`
	Kind               domain.ProviderKind `json:"kind"`
	Description        string              `json:"description"`
	DefaultDailyTokens int64               `json:"default_daily_tokens"`
}

func (h *Handler) listProviders(w http.ResponseWriter, r *http.Request) {
	providers, err := h.store.ListProviders(r.Context())
	if err != nil {
		h.log.Error("list providers", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	views := make([]ProviderView, 0, len(providers))
	for _, p := range providers {
		if !p.Enabled {
			continue
		}
		views = append(views, ProviderView{
			ID: p.ID, Name: p.Name, Kind: p.Kind,
			Description: p.Description, DefaultDailyTokens: p.DefaultDailyTokens,
		})
	}
	httpapi.WriteJSON(w, http.StatusOK, views)
}

// UpstreamKeyView is a contributed key with its provider and today's usage.
type UpstreamKeyView struct {
	domain.UpstreamKey
	Email         string              `json:"email,omitempty"`
	ProviderName  string              `json:"provider_name"`
	ProviderKind  domain.ProviderKind `json:"provider_kind"`
	TokensToday   int64               `json:"tokens_today"`
	CapacityToday int64               `json:"capacity_today"`
}

func (h *Handler) upstreamKeyView(ctx context.Context, k domain.UpstreamKey, providers map[uuid.UUID]domain.Provider) UpstreamKeyView {
	view := UpstreamKeyView{UpstreamKey: k}
	p, ok := providers[k.ProviderID]
	if !ok {
		if fetched, err := h.store.GetProvider(ctx, k.ProviderID); err == nil {
			p, ok = fetched, true
		}
	}
	if ok {
		view.ProviderName = p.Name
		view.ProviderKind = p.Kind
	}
	view.TokensToday, _ = h.store.UpstreamKeyTokensToday(ctx, k.ID)
	capacity, _ := h.store.UpstreamKeyCapacityToday(ctx, k.ID)
	if capacity == 0 {
		capacity = k.DailyTokens
	}
	if capacity == 0 && ok {
		capacity = p.DefaultDailyTokens
	}
	view.CapacityToday = capacity
	return view
}

func (h *Handler) listUpstreamKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.store.ListUserUpstreamKeys(r.Context(), userFrom(r).ID)
	if err != nil {
		h.log.Error("list user upstream keys", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	providers, _ := h.store.ListProviders(r.Context())
	byID := make(map[uuid.UUID]domain.Provider, len(providers))
	for _, p := range providers {
		byID[p.ID] = p
	}
	views := make([]UpstreamKeyView, 0, len(keys))
	for _, k := range keys {
		view := h.upstreamKeyView(r.Context(), k.UpstreamKey, byID)
		view.Email = k.Email
		views = append(views, view)
	}
	httpapi.WriteJSON(w, http.StatusOK, views)
}

func (h *Handler) createUpstreamKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProviderID string `json:"provider_id"`
		APIKey     string `json:"api_key"`
		Label      string `json:"label"`
		Email      string `json:"email"`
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
	email := strings.TrimSpace(body.Email)
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		httpapi.WriteError(w, http.StatusBadRequest, "valid email is required")
		return
	}
	label := strings.TrimSpace(body.Label)
	if len([]rune(label)) > maxKeyNameRunes {
		httpapi.WriteError(w, http.StatusBadRequest, "label is too long")
		return
	}
	provider, err := h.store.GetProvider(r.Context(), providerID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, http.StatusNotFound, "provider not found")
			return
		}
		h.log.Error("get provider", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if !provider.Enabled {
		httpapi.WriteError(w, http.StatusBadRequest, "provider is disabled")
		return
	}
	if err := verifyUpstreamKey(r.Context(), h.httpClient, provider, apiKey); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "key check failed: "+err.Error())
		return
	}
	ciphertext, err := h.box.Encrypt([]byte(apiKey))
	if err != nil {
		h.log.Error("encrypt upstream key", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	fingerprint := hex.EncodeToString(authkey.Hash(apiKey))
	owner := userFrom(r).ID
	key, err := h.store.CreateUpstreamKey(r.Context(), providerID, &owner, label, ciphertext, fingerprint, 0, email)
	switch {
	case errors.Is(err, store.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, "this key is already in the pool")
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "provider not found")
	case err != nil:
		h.log.Error("create upstream key", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
	default:
		h.log.Info("upstream key contributed", "key_id", key.ID, "provider_id", providerID, "user_id", owner)
		httpapi.WriteJSON(w, http.StatusCreated, h.upstreamKeyView(r.Context(), key,
			map[uuid.UUID]domain.Provider{provider.ID: provider}))
	}
}

func (h *Handler) deleteUpstreamKey(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid upstream key id")
		return
	}
	userID := userFrom(r).ID
	if _, err := h.store.GetUserUpstreamKey(r.Context(), userID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, http.StatusNotFound, "upstream key not found")
			return
		}
		h.log.Error("get user upstream key", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := h.store.DeleteUserUpstreamKey(r.Context(), userID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, http.StatusNotFound, "upstream key not found")
			return
		}
		h.log.Error("delete user upstream key", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// verifyUpstreamKey makes a cheap authenticated call to the provider to make
// sure the submitted key actually works before it enters the pool.
func verifyUpstreamKey(ctx context.Context, client *http.Client, p domain.Provider, apiKey string) error {
	base := strings.TrimRight(p.BaseURL, "/")
	var target string
	switch p.Kind {
	case domain.ProviderGemini:
		target = base + "/v1beta/models?key=" + url.QueryEscape(apiKey)
	case domain.ProviderOpenAI:
		target = base + strings.TrimRight(p.PathPrefix, "/") + "/models"
	default:
		return fmt.Errorf("unsupported provider kind %q", p.Kind)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return errors.New("invalid provider url")
	}
	if p.Kind == domain.ProviderOpenAI {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("upstream is unreachable")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return errors.New("upstream rejected the key")
	default:
		return fmt.Errorf("upstream returned HTTP %d", resp.StatusCode)
	}
}
