package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"randamu/internal/store"
	"randamu/internal/tgauth"
)

type accessFixture struct {
	Store
	grant  store.StaffMember
	events []store.AdminAudit
}

func (s *accessFixture) GetStaff(_ context.Context, id int64) (store.StaffMember, error) {
	if s.grant.TelegramID != id {
		return store.StaffMember{}, store.ErrNotFound
	}
	return s.grant, nil
}

func (s *accessFixture) RecordAdminAudit(_ context.Context, event store.AdminAudit) error {
	s.events = append(s.events, event)
	return nil
}

func accessRequest(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/admin/v1/"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestStaffSessionUsesLiveGrant(t *testing.T) {
	const bot = "123:telegram"
	s := &accessFixture{grant: store.StaffMember{Role: "admin", TelegramID: 45, Version: 1}}
	h := New(s, nil, "owner-token", nil)
	h.SetTelegram(TelegramConfig{BotToken: bot})
	data := signedInitData(t, bot, tgauth.User{ID: 45}, time.Now().Unix())
	w := accessRequest(h, "POST", "auth/telegram", "", `{"init_data":`+strconv.Quote(data)+`}`)
	var login struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &login); err != nil || w.Code != 200 || login.Token == "" {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	w = accessRequest(h, "GET", "me", login.Token, "")
	var me struct {
		Role        string
		TelegramID  int64 `json:"telegram_id"`
		Permissions []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil || w.Code != 200 || me.Role != "admin" || me.TelegramID != 45 ||
		!slices.Contains(me.Permissions, "GET /admin/v1/audit") || slices.Contains(me.Permissions, "PUT /admin/v1/staff") {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	for _, req := range []struct{ method, path string }{
		{"PUT", "staff"}, {"GET", "upstream-keys/export?secret=hidden"}, {"HEAD", "upstream-keys/%65xport"},
		{"POST", "upstream-keys/import"}, {"POST", "providers"}, {"PATCH", "providers/123"}, {"POST", "users/123/client-keys"},
	} {
		w = accessRequest(h, req.method, req.path, login.Token, `{"secret":"hidden"}`)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s %s: %d", req.method, req.path, w.Code)
		}
		e := s.events[len(s.events)-1]
		if e.TelegramID != 45 || e.Role != "admin" || e.Status != 403 || strings.Contains(e.Path, "hidden") {
			t.Fatalf("audit: %+v", e)
		}
	}
	s.grant = store.StaffMember{}
	if w = accessRequest(h, "GET", "me", login.Token, ""); w.Code != 401 {
		t.Fatalf("revoked session: %d", w.Code)
	}
	s.grant = store.StaffMember{Role: "support", TelegramID: 45, Version: 2}
	if w = accessRequest(h, "GET", "me", login.Token, ""); w.Code != 401 {
		t.Fatalf("regrant revived old session: %d", w.Code)
	}
}

func TestOwnerCannotDelegateOwnershipOrBypassPolicy(t *testing.T) {
	s := &accessFixture{}
	h := New(s, nil, "root", nil)
	h.SetTelegram(TelegramConfig{AdminIDs: []int64{7}})
	h.mux.HandleFunc("GET /admin/v1/unclassified", func(http.ResponseWriter, *http.Request) {
		t.Fatal("route without policy executed")
	})
	for _, req := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "me", "", 200},
		{"GET", "unclassified", "", 403},
		{"PUT", "staff", `{"telegram_id":9,"role":"owner"}`, 400},
		{"PUT", "staff", `{"telegram_id":7,"role":"support"}`, 403},
		{"DELETE", "staff?telegram_id=7", "", 403},
	} {
		if w := accessRequest(h, req.method, req.path, "root", req.body); w.Code != req.want {
			t.Fatalf("%s %s: %d %s", req.method, req.path, w.Code, w.Body)
		}
	}
}
