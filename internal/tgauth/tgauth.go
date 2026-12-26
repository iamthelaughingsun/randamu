// Package tgauth validates Telegram Mini App initData and issues/verifies the
// session tokens used by the admin and user APIs.
package tgauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Role is the kind of session a token grants.
type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

// User is the Telegram account from initData.
type User struct {
	AuthDate  int64  `json:"-"`
	ID        int64  `json:"id"`
	Username  string `json:"username,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	LastName  string `json:"last_name,omitempty"`
}

// ValidateInitData checks Telegram WebApp initData as documented in
// https://core.telegram.org/bots/webapps#validating-data-received-via-the-mini-app:
// HMAC-SHA256 of the sorted key=value lines with a key derived from the bot
// token, plus an auth_date freshness check.
func ValidateInitData(initData, botToken string, now time.Time, maxAge time.Duration) (User, error) {
	var user User
	if strings.TrimSpace(initData) == "" {
		return user, errors.New("empty init data")
	}
	values, err := url.ParseQuery(initData)
	if err != nil {
		return user, err
	}
	gotHash := values.Get("hash")
	if gotHash == "" {
		return user, errors.New("missing hash")
	}
	values.Del("hash")

	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var check strings.Builder
	for i, k := range keys {
		if i > 0 {
			check.WriteByte('\n')
		}
		check.WriteString(k)
		check.WriteByte('=')
		check.WriteString(values.Get(k))
	}
	secret := hmacSHA256([]byte("WebAppData"), []byte(botToken))
	expected := hex.EncodeToString(hmacSHA256(secret, []byte(check.String())))
	if subtle.ConstantTimeCompare([]byte(gotHash), []byte(expected)) != 1 {
		return user, errors.New("hash mismatch")
	}

	authDate, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
	if err != nil {
		return user, errors.New("invalid auth_date")
	}
	if now.Sub(time.Unix(authDate, 0)) > maxAge {
		return user, errors.New("init data is too old")
	}
	if err := json.Unmarshal([]byte(values.Get("user")), &user); err != nil || user.ID == 0 {
		return user, errors.New("invalid user payload")
	}
	user.AuthDate = authDate
	return user, nil
}

// ValidateLoginWidget checks data from the Telegram Login Widget
// (https://core.telegram.org/widgets/login#checking-authorization): the
// HMAC-SHA256 key is SHA256(bot_token) and the payload has no "user" JSON,
// the account fields are top-level. values must contain the fields exactly as
// Telegram sent them plus "hash".
func ValidateLoginWidget(values map[string]string, botToken string, now time.Time, maxAge time.Duration) (User, error) {
	var user User
	gotHash := values["hash"]
	if strings.TrimSpace(botToken) == "" || gotHash == "" {
		return user, errors.New("missing hash")
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		if k == "hash" || k == "hash_" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var check strings.Builder
	for i, k := range keys {
		if i > 0 {
			check.WriteByte('\n')
		}
		check.WriteString(k)
		check.WriteByte('=')
		check.WriteString(values[k])
	}
	secret := sha256.Sum256([]byte(botToken))
	expected := hex.EncodeToString(hmacSHA256(secret[:], []byte(check.String())))
	if subtle.ConstantTimeCompare([]byte(gotHash), []byte(expected)) != 1 {
		return user, errors.New("hash mismatch")
	}
	authDate, err := strconv.ParseInt(values["auth_date"], 10, 64)
	if err != nil {
		return user, errors.New("invalid auth_date")
	}
	if now.Sub(time.Unix(authDate, 0)) > maxAge {
		return user, errors.New("login data is too old")
	}
	id, err := strconv.ParseInt(values["id"], 10, 64)
	if err != nil || id == 0 {
		return user, errors.New("invalid user id")
	}
	user = User{ID: id, Username: values["username"], FirstName: values["first_name"], LastName: values["last_name"]}
	user.AuthDate = authDate
	return user, nil
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

// Sessions issues and verifies stateless session tokens. Tokens are HMAC
// signed with a key derived from the admin token, so rotating the admin token
// revokes every Telegram session.
type Sessions struct {
	key []byte
}

// NewSessions derives the session signing key from secret.
func NewSessions(secret string) *Sessions {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("randamu-telegram-session"))
	return &Sessions{key: mac.Sum(nil)}
}

// Issue returns a signed token for the role and subject, valid until expires.
func (s *Sessions) Issue(role Role, subject int64, expires time.Time) string {
	return s.IssueVersion(role, subject, expires, 0)
}

func (s *Sessions) IssueVersion(role Role, subject int64, expires time.Time, version int64) string {
	payload := base64.RawURLEncoding.EncodeToString(
		[]byte(fmt.Sprintf("%s:%d:%d:%d", role, subject, expires.Unix(), version)))
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(payload))
	return "tgs." + payload + "." + hex.EncodeToString(mac.Sum(nil))
}

// Verify checks token signature and expiry and returns its role and subject.
func (s *Sessions) Verify(token string, now time.Time) (Role, int64, bool) {
	role, subject, version, ok := s.VerifyVersion(token, now)
	return role, subject, ok && version == 0
}

func (s *Sessions) VerifyVersion(token string, now time.Time) (Role, int64, int64, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "tgs" {
		return "", 0, 0, false
	}
	expected := hex.EncodeToString(hmacSHA256(s.key, []byte(parts[1])))
	if subtle.ConstantTimeCompare([]byte(parts[2]), []byte(expected)) != 1 {
		return "", 0, 0, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", 0, 0, false
	}
	fields := strings.Split(string(raw), ":")
	if len(fields) != 3 && len(fields) != 4 {
		return "", 0, 0, false
	}
	role := Role(fields[0])
	if role != RoleAdmin && role != RoleUser {
		return "", 0, 0, false
	}
	subject, err1 := strconv.ParseInt(fields[1], 10, 64)
	expires, err2 := strconv.ParseInt(fields[2], 10, 64)
	var version int64
	if len(fields) == 4 {
		version, err = strconv.ParseInt(fields[3], 10, 64)
	}
	if err != nil || err1 != nil || err2 != nil || now.Unix() >= expires {
		return "", 0, 0, false
	}
	return role, subject, version, true
}
