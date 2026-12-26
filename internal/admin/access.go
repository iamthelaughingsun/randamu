package admin

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"randamu/internal/httpapi"
	"randamu/internal/store"
)

type accessStore interface {
	GetStaff(context.Context, int64) (store.StaffMember, error)
	ListStaff(context.Context) ([]store.StaffMember, error)
	PutStaff(context.Context, int64, string) (store.StaffMember, error)
	DeleteStaff(context.Context, int64) error
	RecordAdminAudit(context.Context, store.AdminAudit) error
	ListAdminAudit(context.Context, int) ([]store.AdminAudit, error)
}

type actorKey struct{}

func actorFrom(r *http.Request) store.StaffMember {
	return r.Context().Value(actorKey{}).(store.StaffMember)
}

var levels = map[string]int{"support": 1, "moderator": 2, "admin": 3, "owner": 4}

func delegable(role string) bool {
	return levels[role] > 0 && role != "owner"
}

func allowed(role, minimum string) bool {
	return levels[minimum] > 0 && levels[role] >= levels[minimum]
}

func (h *Handler) route(pattern, minimum string, f http.HandlerFunc) {
	if levels[minimum] == 0 {
		panic("unknown minimum role for " + pattern)
	}
	h.policy[pattern] = minimum
	h.mux.HandleFunc(pattern, f)
}

// ServeHTTP checks the matched ServeMux pattern, including GET aliases for HEAD.
// A handler registered without an explicit policy is inaccessible even to owners.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPost && r.URL.Path == "/admin/v1/auth/telegram" {
		h.telegramAuth(w, r)
		return
	}
	actor, err := h.authenticate(r.Context(), httpapi.APIKey(r))
	if err != nil {
		h.internal(w, "authenticate staff", err)
		return
	}
	if actor.Role == "" {
		httpapi.WriteError(w, http.StatusUnauthorized, "valid admin token required")
		return
	}
	_, pattern := h.mux.Handler(r)
	if pattern == "" {
		http.NotFound(w, r)
		return
	}
	permit := allowed(actor.Role, h.policy[pattern])
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	if !permit || (r.Method != http.MethodGet && r.Method != http.MethodHead) || pattern == "GET /admin/v1/upstream-keys/export" {
		out := &auditWriter{ResponseWriter: w}
		defer h.audit(r, pattern, out)
		w = out
	}
	if !permit {
		httpapi.WriteError(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	h.mux.ServeHTTP(w, r)
}

type auditWriter struct {
	http.ResponseWriter
	status int
}

func (w *auditWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *auditWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (h *Handler) audit(r *http.Request, pattern string, out *auditWriter) {
	if h.store == nil {
		return
	}
	actor := actorFrom(r)
	_, path, _ := strings.Cut(pattern, " ")
	// Never persist arbitrary URL values, credentials, query strings or bodies.
	if id, err := uuid.Parse(r.PathValue("id")); err == nil {
		path = strings.Replace(path, "{id}", id.String(), 1)
	}
	if target := r.PathValue("staffTarget"); target != "" {
		path += "/" + target
	}
	if out.status == 0 {
		out.status = http.StatusInternalServerError
	}
	e := store.AdminAudit{TelegramID: actor.TelegramID, Role: actor.Role, Method: r.Method, Path: path, Status: out.status}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Second)
	defer cancel()
	if err := h.store.RecordAdminAudit(ctx, e); err != nil {
		h.log.Error("record admin audit", "event", e, "error", err)
	}
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	actor := actorFrom(r)
	permissions := make([]string, 0, len(h.policy))
	for pattern, minimum := range h.policy {
		if allowed(actor.Role, minimum) {
			permissions = append(permissions, pattern)
		}
	}
	slices.Sort(permissions)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"role": actor.Role, "telegram_id": actor.TelegramID, "permissions": permissions,
	})
}

func (h *Handler) listStaff(w http.ResponseWriter, r *http.Request) {
	members, err := h.store.ListStaff(r.Context())
	if err != nil {
		h.internal(w, "list staff", err)
		return
	}
	if h.tg != nil {
		members = slices.DeleteFunc(members, func(m store.StaffMember) bool { return h.configuredOwner(m.TelegramID) })
		for id := range h.tg.adminIDs {
			members = append(members, store.StaffMember{TelegramID: id, Role: "owner", Configured: true})
		}
	}
	slices.SortFunc(members, func(a, b store.StaffMember) int { return cmp.Compare(a.TelegramID, b.TelegramID) })
	httpapi.WriteJSON(w, http.StatusOK, members)
}

func (h *Handler) validStaffTarget(w http.ResponseWriter, r *http.Request, id int64) bool {
	if id <= 0 || id >= 1<<52 {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid telegram_id")
		return false
	}
	r.SetPathValue("staffTarget", strconv.FormatInt(id, 10))
	if h.configuredOwner(id) {
		httpapi.WriteError(w, http.StatusForbidden, "configured owners cannot be modified")
		return false
	}
	return true
}

func (h *Handler) putStaff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TelegramID int64  `json:"telegram_id"`
		Role       string `json:"role"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil || !delegable(body.Role) {
		httpapi.WriteError(w, http.StatusBadRequest, "telegram_id and role (admin, moderator or support) required")
		return
	}
	if !h.validStaffTarget(w, r, body.TelegramID) {
		return
	}
	r.SetPathValue("staffTarget", r.PathValue("staffTarget")+"/"+body.Role)
	m, err := h.store.PutStaff(r.Context(), body.TelegramID, body.Role)
	if err != nil {
		h.internal(w, "put staff", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) deleteStaff(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("telegram_id"), 10, 64)
	if !h.validStaffTarget(w, r, id) {
		return
	}
	err := h.store.DeleteStaff(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "staff member not found")
	case err != nil:
		h.internal(w, "delete staff", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) listAudit(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, _ = strconv.Atoi(raw)
		if limit < 1 || limit > 500 {
			httpapi.WriteError(w, http.StatusBadRequest, "limit must be between 1 and 500")
			return
		}
	}
	entries, err := h.store.ListAdminAudit(r.Context(), limit)
	if err != nil {
		h.internal(w, "list admin audit", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, entries)
}
