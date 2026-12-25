package admin

import (
	"crypto/hmac"
	"crypto/sha256"
	"net/http"
	"strings"
	"time"

	"randamu/internal/httpapi"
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
// is accepted only for the listed Telegram user IDs.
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
	if botToken == "" || len(cfg.AdminIDs) == 0 {
		return
	}
	admins := make(map[int64]bool, len(cfg.AdminIDs))
	for _, id := range cfg.AdminIDs {
		admins[id] = true
	}
	// The session signing key is derived from the admin token: rotating the
	// admin token revokes every Telegram session.
	mac := hmac.New(sha256.New, []byte(h.token))
	mac.Write([]byte("randamu-telegram-session"))
	h.tg = &telegramAuth{
		botToken: botToken,
		adminIDs: admins,
		sessions: tgauth.NewSessions(h.token),
	}
}

func (h *Handler) authorized(token string) bool {
	if token == "" {
		return false
	}
	if tokenEqual(token, h.token) {
		return true
	}
	if h.tg == nil {
		return false
	}
	role, subject, ok := h.tg.sessions.Verify(token, time.Now())
	return ok && role == tgauth.RoleAdmin && h.tg.adminIDs[subject]
}

func (h *Handler) telegramAuth(w http.ResponseWriter, r *http.Request) {
	if h.tg == nil {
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
	if !h.tg.adminIDs[user.ID] {
		h.log.Warn("telegram login denied", "user_id", user.ID, "username", user.Username)
		httpapi.WriteError(w, http.StatusForbidden, "telegram user is not an admin")
		return
	}
	if h.store != nil {
		if _, err := h.store.EnsureTelegramAdmin(r.Context(), user.ID); err != nil {
			h.log.Warn("ensure admin user rank", "user_id", user.ID, "error", err)
		}
	}
	expires := time.Now().Add(telegramSessionTTL)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"token":      h.tg.sessions.Issue(tgauth.RoleAdmin, user.ID, expires),
		"expires_at": expires.UTC(),
		"user":       user,
	})
}
