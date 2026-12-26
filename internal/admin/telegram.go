package admin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"randamu/internal/httpapi"
	"randamu/internal/store"
	"randamu/internal/tgauth"
)

const (
	// telegramInitMaxAge bounds how old Telegram initData may be. A fresh
	// initData is issued every time the Mini App is opened.
	telegramInitMaxAge = 24 * time.Hour
	// telegramSessionTTL is the lifetime of the session token returned in
	// exchange for valid initData.
	telegramSessionTTL = 12 * time.Hour
)

// TelegramConfig enables Telegram Mini App login: initData signed by BotToken
// is accepted for configured owners and active database grants.
type TelegramConfig struct {
	BotToken string
	AdminIDs []int64
}

type telegramAuth struct {
	botToken string
	adminIDs map[int64]bool
	sessions *tgauth.Sessions
}

// SetTelegram configures Telegram Mini App authentication. It must be called
// before the handler starts serving requests.
func (h *Handler) SetTelegram(cfg TelegramConfig) {
	botToken := strings.TrimSpace(cfg.BotToken)
	admins := make(map[int64]bool, len(cfg.AdminIDs))
	for _, id := range cfg.AdminIDs {
		admins[id] = true
	}
	// The session signing key is derived from the admin token: rotating the
	// admin token revokes every Telegram session.
	h.tg = &telegramAuth{
		botToken: botToken,
		adminIDs: admins,
		sessions: tgauth.NewSessions(h.token),
	}
}

func (h *Handler) configuredOwner(id int64) bool {
	return h.tg != nil && h.tg.adminIDs[id]
}

func (h *Handler) telegramGrant(ctx context.Context, id int64) (store.StaffMember, error) {
	if h.configuredOwner(id) {
		return store.StaffMember{TelegramID: id, Role: "owner", Configured: true}, nil
	}
	if h.store == nil {
		return store.StaffMember{}, nil
	}
	m, err := h.store.GetStaff(ctx, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !delegable(m.Role)) {
		return store.StaffMember{}, nil
	}
	return m, err
}

func (h *Handler) authenticate(ctx context.Context, token string) (store.StaffMember, error) {
	if token != "" && tokenEqual(token, h.token) {
		return store.StaffMember{Role: "owner"}, nil
	}
	if token == "" || h.tg == nil || h.tg.botToken == "" || h.token == "" {
		return store.StaffMember{}, nil
	}
	role, id, version, ok := h.tg.sessions.VerifyVersion(token, time.Now())
	if !ok || role != tgauth.RoleAdmin {
		return store.StaffMember{}, nil
	}
	m, err := h.telegramGrant(ctx, id)
	if err != nil || m.Version != version {
		return store.StaffMember{}, err
	}
	return m, nil
}

func (h *Handler) telegramAuth(w http.ResponseWriter, r *http.Request) {
	if h.tg == nil || h.tg.botToken == "" || h.token == "" {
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
	user, err := tgauth.ValidateInitData(body.InitData, h.tg.botToken, time.Now(), telegramInitMaxAge)
	if err != nil {
		httpapi.WriteError(w, http.StatusUnauthorized, "invalid telegram init data")
		return
	}
	m, err := h.telegramGrant(r.Context(), user.ID)
	if err != nil {
		h.internal(w, "load telegram grant", err)
		return
	}
	if m.Role == "" {
		h.log.Warn("telegram login denied", "user_id", user.ID, "username", user.Username)
		httpapi.WriteError(w, http.StatusForbidden, "telegram user is not an admin")
		return
	}
	expires := time.Now().Add(telegramSessionTTL)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"token":      h.tg.sessions.IssueVersion(tgauth.RoleAdmin, user.ID, expires, m.Version),
		"role":       m.Role,
		"expires_at": expires.UTC(),
		"user":       user,
	})
}
