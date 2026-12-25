package tgauth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func SignedInitData(t *testing.T, botToken string, user User, authDate int64) string {
	t.Helper()
	userJSON, err := json.Marshal(user)
	if err != nil {
		t.Fatal(err)
	}
	values := url.Values{}
	values.Set("auth_date", strconv.FormatInt(authDate, 10))
	values.Set("query_id", "AAHdF6IQAAAAAN0XohDhrOrc")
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
	secret := hmacSHA256([]byte("WebAppData"), []byte(botToken))
	values.Set("hash", hex.EncodeToString(hmacSHA256(secret, []byte(strings.Join(lines, "\n")))))
	return values.Encode()
}

func TestValidateInitData(t *testing.T) {
	const botToken = "123456:TEST-BOT-TOKEN"
	now := time.Unix(1_800_000_000, 0)
	user := User{ID: 9115258163, Username: "angel", FirstName: "Angel"}
	valid := SignedInitData(t, botToken, user, now.Unix())

	got, err := ValidateInitData(valid, botToken, now, time.Hour)
	if err != nil {
		t.Fatalf("valid init data rejected: %v", err)
	}
	if got.ID != user.ID || got.Username != user.Username {
		t.Fatalf("user = %+v", got)
	}
	if _, err := ValidateInitData(valid, "999:OTHER-BOT", now, time.Hour); err == nil {
		t.Fatal("init data signed by another bot must be rejected")
	}
	if _, err := ValidateInitData(valid, botToken, now.Add(2*time.Hour), time.Hour); err == nil {
		t.Fatal("stale init data must be rejected")
	}
	if _, err := ValidateInitData(strings.Replace(valid, "Angel", "Mallory", 1), botToken, now, time.Hour); err == nil {
		t.Fatal("tampered init data must be rejected")
	}
	if _, err := ValidateInitData("", botToken, now, time.Hour); err == nil {
		t.Fatal("empty init data must be rejected")
	}
	if _, err := ValidateInitData("user=%7B%7D&auth_date=1", botToken, now, time.Hour); err == nil {
		t.Fatal("init data without hash must be rejected")
	}
}

func signedLoginWidget(t *testing.T, botToken string, user User, authDate int64) map[string]string {
	t.Helper()
	values := map[string]string{
		"id":         strconv.FormatInt(user.ID, 10),
		"first_name": user.FirstName,
		"username":   user.Username,
		"auth_date":  strconv.FormatInt(authDate, 10),
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k+"="+values[k])
	}
	secret := sha256.Sum256([]byte(botToken))
	values["hash"] = hex.EncodeToString(hmacSHA256(secret[:], []byte(strings.Join(lines, "\n"))))
	return values
}

func TestValidateLoginWidget(t *testing.T) {
	const botToken = "123456:TEST-BOT-TOKEN"
	now := time.Unix(1_800_000_000, 0)
	values := signedLoginWidget(t, botToken, User{ID: 9115258163, Username: "angel", FirstName: "Angel"}, now.Unix())

	got, err := ValidateLoginWidget(values, botToken, now, time.Hour)
	if err != nil {
		t.Fatalf("valid login rejected: %v", err)
	}
	if got.ID != 9115258163 || got.Username != "angel" {
		t.Fatalf("user = %+v", got)
	}
	if _, err := ValidateLoginWidget(values, "999:OTHER-BOT", now, time.Hour); err == nil {
		t.Fatal("login signed by another bot must be rejected")
	}
	if _, err := ValidateLoginWidget(values, botToken, now.Add(2*time.Hour), time.Hour); err == nil {
		t.Fatal("stale login must be rejected")
	}
	tampered := map[string]string{}
	for k, v := range values {
		tampered[k] = v
	}
	tampered["first_name"] = "Mallory"
	if _, err := ValidateLoginWidget(tampered, botToken, now, time.Hour); err == nil {
		t.Fatal("tampered login must be rejected")
	}
}

func TestSessions(t *testing.T) {
	s := NewSessions("secret-one")
	now := time.Now()
	token := s.Issue(RoleAdmin, 9115258163, now.Add(time.Hour))
	role, subject, ok := s.Verify(token, now)
	if !ok || role != RoleAdmin || subject != 9115258163 {
		t.Fatalf("verify = %q %d %v", role, subject, ok)
	}
	if _, _, ok := s.Verify(token+"x", now); ok {
		t.Fatal("tampered token must be rejected")
	}
	if _, _, ok := s.Verify(token, now.Add(2*time.Hour)); ok {
		t.Fatal("expired token must be rejected")
	}
	if _, _, ok := NewSessions("secret-two").Verify(token, now); ok {
		t.Fatal("token signed with another secret must be rejected")
	}
	role, _, _ = s.Verify(s.Issue(RoleUser, 42, now.Add(time.Hour)), now)
	if role != RoleUser {
		t.Fatalf("role = %q, want user", role)
	}
}
