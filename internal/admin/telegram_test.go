package admin

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"randamu/internal/tgauth"
)

func signedInitData(t *testing.T, botToken string, user tgauth.User, authDate int64) string {
	t.Helper()
	userJSON, err := json.Marshal(user)
	if err != nil {
		t.Fatal(err)
	}
	values := url.Values{}
	values.Set("auth_date", strconv.FormatInt(authDate, 10))
	values.Set("user", string(userJSON))
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k+"="+values.Get(k))
	}
	mac := hmac.New(sha256.New, []byte("WebAppData"))
	mac.Write([]byte(botToken))
	secret := mac.Sum(nil)
	mac = hmac.New(sha256.New, secret)
	mac.Write([]byte(strings.Join(lines, "\n")))
	values.Set("hash", hex.EncodeToString(mac.Sum(nil)))
	return values.Encode()
}

func TestTelegramAuthEndpoint(t *testing.T) {
	const botToken = "123456:TEST-BOT-TOKEN"
	const adminID = int64(9115258163)
	h := New(nil, nil, "admin-token", nil)
	h.SetTelegram(TelegramConfig{BotToken: botToken, AdminIDs: []int64{adminID}})
	srv := httptest.NewServer(h)
	defer srv.Close()

	post := func(initData string) (*http.Response, string) {
		resp, err := http.Post(srv.URL+"/admin/v1/auth/telegram", "application/json",
			strings.NewReader(`{"init_data":`+strconv.Quote(initData)+`}`))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, string(body)
	}

	adminInit := signedInitData(t, botToken, tgauth.User{ID: adminID, Username: "angel"}, time.Now().Unix())
	resp, body := post(adminInit)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin login: status %d, body %s", resp.StatusCode, body)
	}
	var payload struct {
		Token string      `json:"token"`
		User  tgauth.User `json:"user"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	actor, err := h.authenticate(t.Context(), payload.Token)
	if err != nil || payload.Token == "" || payload.User.ID != adminID || actor.Role != "owner" || actor.TelegramID != adminID {
		t.Fatalf("login response = %s", body)
	}
	if payload.Token == h.token {
		t.Fatal("session token must differ from the admin token")
	}
	// A user-role session must not open the admin API.
	userToken := h.tg.sessions.Issue(tgauth.RoleUser, adminID, time.Now().Add(time.Hour))
	if actor, err := h.authenticate(t.Context(), userToken); err != nil || actor.Role != "" {
		t.Fatal("user-role session must not authorize the admin API")
	}

	strangerInit := signedInitData(t, botToken, tgauth.User{ID: 42}, time.Now().Unix())
	if resp, body := post(strangerInit); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("stranger login: status %d, body %s", resp.StatusCode, body)
	}
	if resp, _ := post("garbage"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid init data: status %d", resp.StatusCode)
	}

	unconfigured := httptest.NewServer(New(nil, nil, "admin-token", nil))
	defer unconfigured.Close()
	resp, err = http.Post(unconfigured.URL+"/admin/v1/auth/telegram", "application/json", strings.NewReader(`{"init_data":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured login: status %d", resp.StatusCode)
	}
}
