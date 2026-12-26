package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"randamu/internal/domain"
	"randamu/internal/httpapi"
	"randamu/internal/store"
)

type AccountsStore interface {
	Accounts(context.Context, string, int) ([]store.Account, error)
	Account(context.Context, uuid.UUID) (store.Account, error)
	AccountProfile(context.Context, store.Account) (store.AccountProfile, error)
	AddAccountNote(context.Context, uuid.UUID, int64, string) error
	UpdateAccountPolicy(context.Context, uuid.UUID, store.AccountPolicy) error
	RevokeAccountSessions(context.Context, uuid.UUID, *bool) error
}

func (h *Handler) registerAccounts() {
	h.route("GET /admin/v1/accounts", "support", h.accounts)
	h.route("GET /admin/v1/accounts/{id}", "support", h.accountAction(false, h.accountProfile))
	h.route("POST /admin/v1/accounts/{id}/notes", "support", h.accountAction(false, h.addAccountNote))
	h.route("PUT /admin/v1/accounts/{id}/policy", "admin", h.accountAction(true, h.accountPolicy))
	h.route("POST /admin/v1/accounts/{id}/suspension", "moderator", h.accountAction(true, h.accountSuspension))
	h.route("POST /admin/v1/accounts/{id}/revoke", "moderator", h.accountAction(true, h.accountRevoke))
}

func (h *Handler) accounts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	var offset int
	var err error
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
	}
	if err != nil || offset < 0 || len(query) > 512 {
		httpapi.WriteError(w, 400, "invalid search or offset")
		return
	}
	items, err := h.store.Accounts(r.Context(), query, offset)
	if err != nil {
		h.internal(w, "list accounts", err)
		return
	}
	more := len(items) > 25
	if more {
		items = items[:25]
	}
	for i := range items {
		h.protectAccount(&items[i])
	}
	httpapi.WriteJSON(w, 200, map[string]any{"items": items, "more": more})
}

func (h *Handler) protectAccount(a *store.Account) {
	if a.TelegramID != nil && h.configuredOwner(*a.TelegramID) {
		a.Protected = true
	}
}

func (h *Handler) accountAction(edit bool, action func(http.ResponseWriter, *http.Request, store.Account) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := h.pathID(w, r)
		if !ok {
			return
		}
		a, err := h.store.Account(r.Context(), id)
		if err == nil {
			h.protectAccount(&a)
			if edit && a.Protected {
				httpapi.WriteError(w, 403, "protected account")
				return
			}
			err = action(w, r, a)
		}
		if errors.Is(err, store.ErrNotFound) {
			httpapi.WriteError(w, 404, "account not found")
		} else if err != nil {
			h.internal(w, "account action", err)
		}
	}
}

func (h *Handler) accountProfile(w http.ResponseWriter, r *http.Request, a store.Account) error {
	profile, err := h.store.AccountProfile(r.Context(), a)
	if err == nil {
		httpapi.WriteJSON(w, 200, profile)
	}
	return err
}

func accountSaved(w http.ResponseWriter, err error) error {
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}

func (h *Handler) accountPolicy(w http.ResponseWriter, r *http.Request, a store.Account) error {
	var p store.AccountPolicy
	if err := httpapi.ReadJSON(w, r, &p); err != nil || (p.Rank != domain.RankUser && p.Rank != domain.RankPremium) ||
		(p.PremiumUntil != nil && (p.Rank != domain.RankUser || !p.PremiumUntil.After(time.Now()))) ||
		p.RPM < 0 || p.RPD < 0 || p.RPM > 2147483647 || p.RPD > 2147483647 ||
		p.DailyTokens < 0 || p.MonthlyTokens < 0 || p.DailyTokens > 9007199254740991 || p.MonthlyTokens > 9007199254740991 {
		httpapi.WriteError(w, 400, "invalid rank, premium expiry or account limits")
		return nil
	}
	return accountSaved(w, h.store.UpdateAccountPolicy(r.Context(), a.ID, p))
}

func (h *Handler) accountSuspension(w http.ResponseWriter, r *http.Request, a store.Account) error {
	var body struct {
		Suspended *bool `json:"suspended"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil || body.Suspended == nil {
		httpapi.WriteError(w, 400, "suspended must be a boolean")
		return nil
	}
	return accountSaved(w, h.store.RevokeAccountSessions(r.Context(), a.ID, body.Suspended))
}

func (h *Handler) accountRevoke(w http.ResponseWriter, r *http.Request, a store.Account) error {
	return accountSaved(w, h.store.RevokeAccountSessions(r.Context(), a.ID, nil))
}

func (h *Handler) addAccountNote(w http.ResponseWriter, r *http.Request, a store.Account) error {
	var body struct {
		Body string `json:"body"`
	}
	err := httpapi.ReadJSON(w, r, &body)
	note := strings.TrimSpace(body.Body)
	if err != nil || note == "" || utf8.RuneCountInString(note) > 2000 || strings.ContainsRune(note, 0) {
		httpapi.WriteError(w, 400, "note must contain 1–2000 characters")
		return nil
	}
	return accountSaved(w, h.store.AddAccountNote(r.Context(), a.ID, actorFrom(r).TelegramID, note))
}
