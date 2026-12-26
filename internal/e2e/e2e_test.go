// Package e2e_test contains integration tests that require a real
// PostgreSQL. They are skipped unless TEST_DATABASE_URL is set.
package e2e_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"randamu/internal/admin"
	"randamu/internal/audit"
	"randamu/internal/db"
	"randamu/internal/domain"
	"randamu/internal/httpapi"
	"randamu/internal/pool"
	"randamu/internal/proxy"
	"randamu/internal/registry"
	"randamu/internal/secrets"
	"randamu/internal/store"
	"randamu/internal/tgauth"
	"randamu/internal/userapi"
)

const adminToken = "e2e-admin-token"

func TestE2E(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	dbPool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer dbPool.Close()
	if err := db.Migrate(ctx, dbPool); err != nil {
		t.Fatal(err)
	}
	box, err := secrets.New(bytes.Repeat([]byte{42}, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("admin lifecycle, key distribution and audit", func(t *testing.T) {
		testAdminDistributionAndAudit(t, dbPool, box)
	})
	t.Run("429 puts a key into cooldown", func(t *testing.T) {
		testCooldownOn429(t, dbPool, box)
	})
	t.Run("Files API stays on the uploading key", func(t *testing.T) {
		testFilesStickiness(t, dbPool, box)
	})
	t.Run("providers are isolated and OpenAI keys use bearer auth", func(t *testing.T) {
		testProviderIsolation(t, dbPool, box)
	})
	t.Run("client key quotas are enforced", func(t *testing.T) {
		testClientQuotas(t, dbPool, box)
	})
	t.Run("cachedContents stay on the creating key", func(t *testing.T) {
		testCachedContentStickiness(t, dbPool, box)
	})
	t.Run("SSE stream usage is audited", func(t *testing.T) {
		testSSEUsageAudit(t, dbPool, box)
	})
	t.Run("user mini app self-service", func(t *testing.T) {
		testUserMiniApp(t, dbPool)
	})
	t.Run("contributions, 70% share and ranks", func(t *testing.T) {
		testContributions(t, dbPool, box)
	})
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func truncate(t *testing.T, dbPool *pgxpool.Pool) {
	t.Helper()
	_, err := dbPool.Exec(context.Background(),
		`TRUNCATE request_log, resource_routes, upstream_keys, client_keys, users RESTART IDENTITY CASCADE
		 `)
	if err != nil {
		t.Fatal(err)
	}
	// Providers set up by the tests (the seeded gemini provider stays).
	_, err = dbPool.Exec(context.Background(), `DELETE FROM providers WHERE name <> 'gemini'`)
	if err != nil {
		t.Fatal(err)
	}
}

func newAdminServer(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(admin.New(store.New(dbPool), box, adminToken, testLogger()))
	t.Cleanup(srv.Close)
	return srv
}

func adminCall(t *testing.T, srv *httptest.Server, method, path, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+adminToken)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

func adminJSON(t *testing.T, srv *httptest.Server, method, path, body string, out any) {
	t.Helper()
	status, data := adminCall(t, srv, method, path, body)
	if status < 200 || status >= 300 {
		t.Fatalf("%s %s: status %d, body %s", method, path, status, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("decode %s: %v", data, err)
		}
	}
}

// geminiProviderID is the seeded provider from migration 002.
func geminiProviderID(t *testing.T, srv *httptest.Server) uuid.UUID {
	t.Helper()
	var providers []domain.Provider
	adminJSON(t, srv, http.MethodGet, "/admin/v1/providers", "", &providers)
	for _, p := range providers {
		if p.Name == "gemini" {
			return p.ID
		}
	}
	t.Fatal("seeded gemini provider missing")
	return uuid.Nil
}

// createFixture creates a user, one client key and the given upstream keys on
// the gemini provider via the admin API.
func createFixture(t *testing.T, adminSrv *httptest.Server, upstreamKeys ...string) (uuid.UUID, string) {
	t.Helper()
	providerID := geminiProviderID(t, adminSrv)

	var user domain.User
	adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/users",
		`{"email":"e2e@example.com","name":"E2E"}`, &user)
	// Fixtures exercise routing/pool behaviour, not the contribution gate.
	adminJSON(t, adminSrv, http.MethodPut, "/admin/v1/accounts/"+user.ID.String()+"/policy",
		`{"rank":"premium"}`, nil)

	var created struct {
		domain.ClientKey
		Key string `json:"key"`
	}
	adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/users/"+user.ID.String()+"/client-keys",
		`{"name":"e2e"}`, &created)
	if !strings.HasPrefix(created.Key, "rnd_") {
		t.Fatalf("client key %q does not look like a randamu key", created.Key)
	}

	for _, key := range upstreamKeys {
		var stored domain.UpstreamKey
		adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/upstream-keys",
			fmt.Sprintf(`{"provider_id":%q,"api_key":%q,"label":"test"}`, providerID, key), &stored)
	}
	return user.ID, created.Key
}

// newProxyServer wires the real registry, pool, audit writer and proxy against
// a fake upstream. The returned shutdown function stops the server and flushes
// the audit log; it is safe to call more than once.
func newProxyServer(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) (string, func()) {
	t.Helper()
	st := store.New(dbPool)
	keyPool := pool.New(st, box, testLogger(), time.Minute, 5*time.Second)
	auditWriter := audit.NewWriter(st, testLogger(), 256)
	go auditWriter.Run()

	p, err := proxy.New(proxy.Deps{
		Auth:             st,
		Keys:             keyPool,
		Router:           registry.New(st, time.Second),
		Audit:            auditWriter,
		Log:              testLogger(),
		Limiter:          httpapi.NewLimiter(0),
		Quotas:           st,
		MaxAttempts:      3,
		MaxBodyBytes:     1 << 20,
		SpoolMemoryBytes: 1 << 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(p)

	var once sync.Once
	shutdown := func() {
		once.Do(func() {
			srv.Close()
			auditWriter.Close()
		})
	}
	t.Cleanup(shutdown)
	return srv.URL, shutdown
}

func proxyCall(t *testing.T, proxyURL, method, path, clientKey, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, proxyURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("x-goog-api-key", clientKey)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(data)
}

func testAdminDistributionAndAudit(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) {
	truncate(t, dbPool)
	adminSrv := newAdminServer(t, dbPool, box)
	_, clientKey := createFixture(t, adminSrv, "gemini-key-A", "gemini-key-B")

	// The admin API must never reveal plaintext upstream keys.
	status, data := adminCall(t, adminSrv, http.MethodGet, "/admin/v1/upstream-keys", "")
	if status != http.StatusOK {
		t.Fatalf("list upstream keys: status %d, body %s", status, data)
	}
	if strings.Contains(string(data), "gemini-key-") {
		t.Fatalf("admin API leaked an upstream key: %s", data)
	}

	// Keys are encrypted at rest.
	rows, err := dbPool.Query(context.Background(), `SELECT key_ciphertext FROM upstream_keys`)
	if err != nil {
		t.Fatal(err)
	}
	var decrypted []string
	for rows.Next() {
		var ciphertext []byte
		if err := rows.Scan(&ciphertext); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(ciphertext, []byte("gemini-key-")) {
			t.Fatal("ciphertext contains the plaintext key")
		}
		plaintext, err := box.Decrypt(ciphertext)
		if err != nil {
			t.Fatal(err)
		}
		decrypted = append(decrypted, string(plaintext))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	sort.Strings(decrypted)
	if want := []string{"gemini-key-A", "gemini-key-B"}; !slices.Equal(decrypted, want) {
		t.Fatalf("stored keys = %v, want %v", decrypted, want)
	}

	// The proxy must use both keys, and both requests must be audited.
	var mu sync.Mutex
	var seen []string
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("x-goog-api-key"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"usageMetadata":{"promptTokenCount":3,"totalTokenCount":5}}`)
	}))
	defer upstreamSrv.Close()

	// Point the gemini provider at the fake upstream.
	adminJSON(t, adminSrv, http.MethodPatch, "/admin/v1/providers/"+geminiProviderID(t, adminSrv).String(),
		fmt.Sprintf(`{"base_url":%q}`, upstreamSrv.URL), nil)
	t.Cleanup(func() {
		_, _ = dbPool.Exec(context.Background(),
			`UPDATE providers SET base_url = 'https://generativelanguage.googleapis.com' WHERE name = 'gemini'`)
	})

	proxyURL, shutdown := newProxyServer(t, dbPool, box)
	for range 2 {
		status, body := proxyCall(t, proxyURL, http.MethodPost, "/v1beta/models/gemini-2.5-pro:generateContent", clientKey, `{"contents":[]}`)
		if status != http.StatusOK {
			t.Fatalf("proxy: status %d, body %s", status, body)
		}
	}
	shutdown()

	mu.Lock()
	gotKeys := append([]string(nil), seen...)
	mu.Unlock()
	sort.Strings(gotKeys)
	if want := []string{"gemini-key-A", "gemini-key-B"}; !slices.Equal(gotKeys, want) {
		t.Fatalf("upstream saw keys %v, want both pool keys %v", gotKeys, want)
	}

	var logged, withKey, withProvider int
	if err := dbPool.QueryRow(context.Background(),
		`SELECT count(*), count(upstream_key_id), count(provider_id) FROM request_log`).
		Scan(&logged, &withKey, &withProvider); err != nil {
		t.Fatal(err)
	}
	if logged != 2 || withKey != 2 || withProvider != 2 {
		t.Fatalf("request_log: %d rows, %d with a key, %d with a provider", logged, withKey, withProvider)
	}

	var stats domain.Stats
	adminJSON(t, adminSrv, http.MethodGet, "/admin/v1/stats", "", &stats)
	if stats.Users != 1 || stats.ClientKeys != 1 || stats.Pool.Active != 2 ||
		stats.Providers != 1 || stats.RequestsLast24h != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	var report struct {
		Summary  struct{ Requests int }   `json:"summary"`
		Timeline []struct{ Requests int } `json:"timeline"`
	}
	adminJSON(t, adminSrv, http.MethodGet, "/admin/v1/analytics?hours=24", "", &report)
	total := 0
	for _, bucket := range report.Timeline {
		total += bucket.Requests
	}
	if report.Summary.Requests != 2 || total != 2 {
		t.Fatalf("analytics summary and timeline disagree with the ledger: %+v", report)
	}
}

func testCooldownOn429(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) {
	truncate(t, dbPool)
	adminSrv := newAdminServer(t, dbPool, box)
	_, clientKey := createFixture(t, adminSrv, "gemini-key-A", "gemini-key-B")

	var mu sync.Mutex
	calls := 0
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":{"code":429}}`)
			return
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer upstreamSrv.Close()
	adminJSON(t, adminSrv, http.MethodPatch, "/admin/v1/providers/"+geminiProviderID(t, adminSrv).String(),
		fmt.Sprintf(`{"base_url":%q}`, upstreamSrv.URL), nil)
	t.Cleanup(func() {
		_, _ = dbPool.Exec(context.Background(),
			`UPDATE providers SET base_url = 'https://generativelanguage.googleapis.com' WHERE name = 'gemini'`)
	})

	proxyURL, shutdown := newProxyServer(t, dbPool, box)
	status, body := proxyCall(t, proxyURL, http.MethodPost, "/v1beta/models/x:generateContent", clientKey, `{}`)
	if status != http.StatusOK {
		t.Fatalf("proxy: status %d, body %s", status, body)
	}
	shutdown()

	var cooling, failures int
	var cooldownSeconds float64
	if err := dbPool.QueryRow(context.Background(),
		`SELECT count(*) FILTER (WHERE cooldown_until > now()),
		        count(*) FILTER (WHERE consecutive_failures = 1),
		        coalesce(max(extract(epoch FROM (cooldown_until - now()))), 0)
		 FROM upstream_keys`).Scan(&cooling, &failures, &cooldownSeconds); err != nil {
		t.Fatal(err)
	}
	if cooling != 1 || failures != 1 {
		t.Fatalf("cooling=%d failures=%d, want 1/1", cooling, failures)
	}
	if cooldownSeconds < 50 || cooldownSeconds > 65 {
		t.Fatalf("cooldown = %.1fs, want ~60s (the configured minimum)", cooldownSeconds)
	}

	var attempts, statusCode int
	if err := dbPool.QueryRow(context.Background(),
		`SELECT attempts, status_code FROM request_log`).Scan(&attempts, &statusCode); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 || statusCode != http.StatusOK {
		t.Fatalf("audit: attempts=%d status=%d", attempts, statusCode)
	}
}

func testFilesStickiness(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) {
	truncate(t, dbPool)
	adminSrv := newAdminServer(t, dbPool, box)
	_, clientKey := createFixture(t, adminSrv, "gemini-key-A", "gemini-key-B")

	var mu sync.Mutex
	var seen []string
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("x-goog-api-key"))
		mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files":
			io.WriteString(w, `{"file":{"name":"files/e2e"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1beta/files/e2e":
			io.WriteString(w, "file-content")
		case r.Method == http.MethodDelete && r.URL.Path == "/v1beta/files/e2e":
			io.WriteString(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamSrv.Close()
	adminJSON(t, adminSrv, http.MethodPatch, "/admin/v1/providers/"+geminiProviderID(t, adminSrv).String(),
		fmt.Sprintf(`{"base_url":%q}`, upstreamSrv.URL), nil)
	t.Cleanup(func() {
		_, _ = dbPool.Exec(context.Background(),
			`UPDATE providers SET base_url = 'https://generativelanguage.googleapis.com' WHERE name = 'gemini'`)
	})

	proxyURL, shutdown := newProxyServer(t, dbPool, box)

	if status, body := proxyCall(t, proxyURL, http.MethodPost, "/upload/v1beta/files", clientKey, "bytes"); status != http.StatusOK {
		t.Fatalf("upload: status %d, body %s", status, body)
	}
	waitFor(t, "file route", func() bool {
		var n int
		err := dbPool.QueryRow(context.Background(), `SELECT count(*) FROM resource_routes WHERE resource_name = 'files/e2e'`).Scan(&n)
		return err == nil && n == 1
	})
	if status, body := proxyCall(t, proxyURL, http.MethodGet, "/v1beta/files/e2e", clientKey, ""); status != http.StatusOK || body != "file-content" {
		t.Fatalf("get: status %d, body %q", status, body)
	}
	if status, _ := proxyCall(t, proxyURL, http.MethodDelete, "/v1beta/files/e2e", clientKey, ""); status != http.StatusOK {
		t.Fatalf("delete: status %d", status)
	}
	waitFor(t, "file route removal", func() bool {
		var n int
		err := dbPool.QueryRow(context.Background(), `SELECT count(*) FROM resource_routes`).Scan(&n)
		return err == nil && n == 0
	})
	shutdown()

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 3 {
		t.Fatalf("upstream saw %d requests: %v", len(seen), seen)
	}
	key := strings.Fields(seen[0])[2]
	for _, entry := range seen {
		if !strings.HasSuffix(entry, " "+key) {
			t.Fatalf("Files API request switched keys: %v (first key %s)", seen, key)
		}
	}
}

// testProviderIsolation makes sure a request routed to an OpenAI-compatible
// provider uses only that provider's keys and sends a bearer token, while the
// same client key keeps working against Gemini.
func testProviderIsolation(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) {
	truncate(t, dbPool)
	adminSrv := newAdminServer(t, dbPool, box)
	_, clientKey := createFixture(t, adminSrv, "gemini-key-A")

	var mu sync.Mutex
	var groqAuth, groqPath, geminiKey string
	groqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		groqAuth = r.Header.Get("Authorization")
		groqPath = r.URL.Path
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[],"usage":{"prompt_tokens":2,"total_tokens":3}}`)
	}))
	defer groqSrv.Close()
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		geminiKey = r.Header.Get("x-goog-api-key")
		mu.Unlock()
		io.WriteString(w, `{}`)
	}))
	defer geminiSrv.Close()

	var groq domain.Provider
	adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/providers",
		fmt.Sprintf(`{"name":"groq","kind":"openai","base_url":%q,"path_prefix":"/openai/v1","description":"Groq"}`, groqSrv.URL), &groq)
	var groqKey domain.UpstreamKey
	adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/upstream-keys",
		fmt.Sprintf(`{"provider_id":%q,"api_key":"gsk_test","label":"groq"}`, groq.ID), &groqKey)

	adminJSON(t, adminSrv, http.MethodPatch, "/admin/v1/providers/"+geminiProviderID(t, adminSrv).String(),
		fmt.Sprintf(`{"base_url":%q}`, geminiSrv.URL), nil)
	t.Cleanup(func() {
		_, _ = dbPool.Exec(context.Background(),
			`UPDATE providers SET base_url = 'https://generativelanguage.googleapis.com' WHERE name = 'gemini'`)
	})

	proxyURL, shutdown := newProxyServer(t, dbPool, box)

	req, err := http.NewRequest(http.MethodPost, proxyURL+"/openai/groq/chat/completions", strings.NewReader(`{"messages":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+clientKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("groq route: status %d, body %s", resp.StatusCode, body)
	}

	if status, body := proxyCall(t, proxyURL, http.MethodPost, "/v1beta/models/gemini-2.5-pro:generateContent", clientKey, `{}`); status != http.StatusOK {
		t.Fatalf("gemini route: status %d, body %s", status, body)
	}
	shutdown()

	mu.Lock()
	defer mu.Unlock()
	if groqAuth != "Bearer gsk_test" {
		t.Fatalf("groq Authorization = %q", groqAuth)
	}
	if groqPath != "/openai/v1/chat/completions" {
		t.Fatalf("groq path = %q", groqPath)
	}
	if geminiKey != "gemini-key-A" {
		t.Fatalf("gemini key = %q, want the gemini pool key", geminiKey)
	}

	var groqLogs int
	if err := dbPool.QueryRow(context.Background(),
		`SELECT count(*) FROM request_log WHERE provider_id = $1`, groq.ID).Scan(&groqLogs); err != nil {
		t.Fatal(err)
	}
	if groqLogs != 1 {
		t.Fatalf("request_log rows for groq = %d, want 1", groqLogs)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func testClientQuotas(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) {
	truncate(t, dbPool)
	adminSrv := newAdminServer(t, dbPool, box)
	providerID := geminiProviderID(t, adminSrv)

	var user domain.User
	adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/users",
		`{"email":"quota@example.com","name":"Quota"}`, &user)
	var created struct {
		domain.ClientKey
		Key string `json:"key"`
	}
	adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/users/"+user.ID.String()+"/client-keys",
		`{"name":"limited","rpd":1}`, &created)
	if created.RPD != 1 || created.Key == "" {
		t.Fatalf("created client key = %+v", created)
	}
	var stored domain.UpstreamKey
	adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/upstream-keys",
		fmt.Sprintf(`{"provider_id":%q,"api_key":"gemini-key-A","label":"test"}`, providerID), &stored)
	// The user must have contributed a key to pass the contribution gate.
	adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/upstream-keys",
		fmt.Sprintf(`{"provider_id":%q,"api_key":"gemini-key-owned","label":"owned","owner_user_id":%q}`,
			providerID, user.ID), &stored)

	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"ok":true}`)
	}))
	defer upstreamSrv.Close()
	adminJSON(t, adminSrv, http.MethodPatch, "/admin/v1/providers/"+providerID.String(),
		fmt.Sprintf(`{"base_url":%q}`, upstreamSrv.URL), nil)
	t.Cleanup(func() {
		_, _ = dbPool.Exec(context.Background(),
			`UPDATE providers SET base_url = 'https://generativelanguage.googleapis.com' WHERE name = 'gemini'`)
	})

	proxyURL, shutdown := newProxyServer(t, dbPool, box)
	defer shutdown()

	status, body := proxyCall(t, proxyURL, http.MethodPost, "/v1beta/models/gemini-2.5-pro:generateContent", created.Key, `{}`)
	if status != http.StatusOK {
		t.Fatalf("first request: status %d, body %s", status, body)
	}
	waitFor(t, "audit flush", func() bool {
		var n int
		err := dbPool.QueryRow(context.Background(), `SELECT count(*) FROM request_log`).Scan(&n)
		return err == nil && n >= 1
	})

	status, body = proxyCall(t, proxyURL, http.MethodPost, "/v1beta/models/gemini-2.5-pro:generateContent", created.Key, `{}`)
	if status != http.StatusTooManyRequests || !strings.Contains(body, "daily request limit exceeded") {
		t.Fatalf("second request: status %d, body %s", status, body)
	}

	var usage domain.ClientKeyUsage
	adminJSON(t, adminSrv, http.MethodGet, "/admin/v1/client-keys/"+created.ID.String()+"/usage", "", &usage)
	if usage.RPD != 1 || usage.RequestsToday != 1 {
		t.Fatalf("usage = %+v", usage)
	}

	// Raising the limit lets the key through again.
	adminJSON(t, adminSrv, http.MethodPatch, "/admin/v1/client-keys/"+created.ID.String(),
		`{"rpd":5}`, nil)
	if status, body := proxyCall(t, proxyURL, http.MethodPost, "/v1beta/models/gemini-2.5-pro:generateContent", created.Key, `{}`); status != http.StatusOK {
		t.Fatalf("after raising the limit: status %d, body %s", status, body)
	}
}

func testCachedContentStickiness(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) {
	truncate(t, dbPool)
	adminSrv := newAdminServer(t, dbPool, box)
	_, clientKey := createFixture(t, adminSrv, "gemini-key-A", "gemini-key-B")

	var mu sync.Mutex
	var seen []string
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("x-goog-api-key"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1beta/cachedContents":
			io.WriteString(w, `{"name":"cachedContents/e2e"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1beta/cachedContents/e2e":
			io.WriteString(w, `{"name":"cachedContents/e2e","model":"models/gemini-2.5-flash"}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/v1beta/cachedContents/e2e":
			io.WriteString(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamSrv.Close()
	adminJSON(t, adminSrv, http.MethodPatch, "/admin/v1/providers/"+geminiProviderID(t, adminSrv).String(),
		fmt.Sprintf(`{"base_url":%q}`, upstreamSrv.URL), nil)
	t.Cleanup(func() {
		_, _ = dbPool.Exec(context.Background(),
			`UPDATE providers SET base_url = 'https://generativelanguage.googleapis.com' WHERE name = 'gemini'`)
	})

	proxyURL, shutdown := newProxyServer(t, dbPool, box)

	if status, body := proxyCall(t, proxyURL, http.MethodPost, "/v1beta/cachedContents", clientKey, `{"model":"models/gemini-2.5-flash"}`); status != http.StatusOK {
		t.Fatalf("create: status %d, body %s", status, body)
	}
	waitFor(t, "resource route", func() bool {
		var n int
		err := dbPool.QueryRow(context.Background(),
			`SELECT count(*) FROM resource_routes WHERE resource_name = 'cachedContents/e2e'`).Scan(&n)
		return err == nil && n == 1
	})
	if status, _ := proxyCall(t, proxyURL, http.MethodGet, "/v1beta/cachedContents/e2e", clientKey, ""); status != http.StatusOK {
		t.Fatalf("get: status %d", status)
	}
	if status, _ := proxyCall(t, proxyURL, http.MethodDelete, "/v1beta/cachedContents/e2e", clientKey, ""); status != http.StatusOK {
		t.Fatalf("delete: status %d", status)
	}
	waitFor(t, "resource route removal", func() bool {
		var n int
		err := dbPool.QueryRow(context.Background(), `SELECT count(*) FROM resource_routes`).Scan(&n)
		return err == nil && n == 0
	})
	shutdown()

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 3 {
		t.Fatalf("upstream saw %d requests: %v", len(seen), seen)
	}
	key := strings.Fields(seen[0])[2]
	for _, entry := range seen {
		if !strings.HasSuffix(entry, " "+key) {
			t.Fatalf("cachedContents request switched keys: %v (first key %s)", seen, key)
		}
	}
}

func testSSEUsageAudit(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) {
	truncate(t, dbPool)
	adminSrv := newAdminServer(t, dbPool, box)
	_, clientKey := createFixture(t, adminSrv, "gemini-key-A")

	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hi\"}]}}]}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		io.WriteString(w, "data: {\"usageMetadata\":{\"promptTokenCount\":21,\"totalTokenCount\":42}}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer upstreamSrv.Close()
	adminJSON(t, adminSrv, http.MethodPatch, "/admin/v1/providers/"+geminiProviderID(t, adminSrv).String(),
		fmt.Sprintf(`{"base_url":%q}`, upstreamSrv.URL), nil)
	t.Cleanup(func() {
		_, _ = dbPool.Exec(context.Background(),
			`UPDATE providers SET base_url = 'https://generativelanguage.googleapis.com' WHERE name = 'gemini'`)
	})

	proxyURL, shutdown := newProxyServer(t, dbPool, box)
	status, body := proxyCall(t, proxyURL, http.MethodPost,
		"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", clientKey, `{"contents":[]}`)
	if status != http.StatusOK || !strings.Contains(body, "usageMetadata") {
		t.Fatalf("stream: status %d, body %s", status, body)
	}
	shutdown()

	var prompt, total *int64
	if err := dbPool.QueryRow(context.Background(),
		`SELECT prompt_tokens, total_tokens FROM request_log ORDER BY id DESC LIMIT 1`).Scan(&prompt, &total); err != nil {
		t.Fatal(err)
	}
	if prompt == nil || *prompt != 21 || total == nil || *total != 42 {
		t.Fatalf("audited stream tokens = %v/%v, want 21/42", prompt, total)
	}
}

func signedInitDataE2E(t *testing.T, botToken string, user tgauth.User, authDate int64) string {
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

func testUserMiniApp(t *testing.T, dbPool *pgxpool.Pool) {
	truncate(t, dbPool)
	const botToken = "123456:E2E-BOT"
	box, err := secrets.New(bytes.Repeat([]byte{42}, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	userHandler := userapi.New(store.New(dbPool), box, adminToken, botToken, testLogger())
	userHandler.SetBotAPIToken("bot-secret")
	srv := httptest.NewServer(userHandler)
	defer srv.Close()

	call := func(method, path, token, body string) (int, []byte) {
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, data
	}
	login := func(tgID int64, name string) (string, domain.User) {
		init := signedInitDataE2E(t, botToken, tgauth.User{ID: tgID, FirstName: name}, time.Now().Unix())
		status, body := call(http.MethodPost, "/app/v1/auth/telegram", "",
			fmt.Sprintf(`{"init_data":%q}`, init))
		if status != http.StatusOK {
			t.Fatalf("telegram login: status %d, body %s", status, body)
		}
		var payload struct {
			Token string      `json:"token"`
			User  domain.User `json:"user"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatal(err)
		}
		return payload.Token, payload.User
	}

	if status, _ := call(http.MethodGet, "/app/v1/me", "", ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous /me: status %d", status)
	}
	if status, _ := call(http.MethodPost, "/app/v1/auth/telegram", "", `{"init_data":"bad"}`); status != http.StatusUnauthorized {
		t.Fatalf("bad init data: status %d", status)
	}

	ownerToken, owner := login(777001, "Owner")
	if owner.TelegramID == nil || *owner.TelegramID != 777001 || owner.Name != "Owner" {
		t.Fatalf("owner = %+v", owner)
	}

	// community-bot access: shared secret required, allowed only for
	// contributors or unlimited ranks.
	botAccess := func(token string) int {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/app/v1/bot/access?telegram_id=777001", nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("X-Bot-Token", token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if status := botAccess(""); status != http.StatusUnauthorized {
		t.Fatalf("bot access without token: status %d", status)
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/app/v1/bot/access?telegram_id=777001", nil)
	req.Header.Set("X-Bot-Token", "bot-secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	accessBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var access struct {
		Allowed bool   `json:"allowed"`
		Rank    string `json:"rank"`
	}
	if err := json.Unmarshal(accessBody, &access); err != nil || access.Allowed {
		t.Fatalf("plain user must not be allowed: %s", accessBody)
	}
	if _, err := dbPool.Exec(context.Background(), `UPDATE users SET rank='premium' WHERE id=$1`, owner.ID); err != nil {
		t.Fatal(err)
	}
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	accessBody, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err := json.Unmarshal(accessBody, &access); err != nil || !access.Allowed || access.Rank != "premium" {
		t.Fatalf("premium user must be allowed: %s", accessBody)
	}
	// Second login returns the same user.
	_, again := login(777001, "Owner")
	if again.ID != owner.ID {
		t.Fatalf("telegram login must be idempotent: %s != %s", again.ID, owner.ID)
	}

	status, body := call(http.MethodPost, "/app/v1/client-keys", ownerToken, `{"name":"phone"}`)
	if status != http.StatusCreated {
		t.Fatalf("create key: status %d, body %s", status, body)
	}
	var created struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Prefix string `json:"prefix"`
		Key    string `json:"key"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.Key == "" || !strings.HasPrefix(created.Key, "rnd_") || created.Name != "phone" {
		t.Fatalf("created key = %+v", created)
	}

	status, body = call(http.MethodGet, "/app/v1/client-keys", ownerToken, "")
	if status != http.StatusOK {
		t.Fatalf("list keys: status %d, body %s", status, body)
	}
	var list []userapi.ClientKeyView
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID.String() != created.ID || list[0].RevokedAt != nil {
		t.Fatalf("keys = %+v", list)
	}

	// Another Telegram user cannot see or revoke someone else's key.
	strangerToken, _ := login(777002, "Stranger")
	const hero = `{"name":"  Искра  ","class":"mage","skin":0,"hair":5,"hair_color":7,"outfit":2,"eyes":1}`
	if status, _ := call(http.MethodPut, "/app/v1/character", "", hero); status != http.StatusUnauthorized {
		t.Fatalf("anonymous character edit: %d", status)
	}
	for _, invalid := range []string{
		strings.Replace(hero, `"skin":0`, `"skin":6`, 1),
		strings.Replace(hero, `"eyes":1`, `"eyes":null`, 1),
		strings.Replace(hero, `"hair":5,`, "", 1),
		strings.Replace(hero, "mage", "admin", 1),
		strings.Replace(hero, "Искра", "", 1),
		strings.Replace(hero, "Искра", strings.Repeat("я", 25), 1),
		strings.Replace(hero, "}", `,"hero_level":99}`, 1),
	} {
		if status, _ := call(http.MethodPut, "/app/v1/character", ownerToken, invalid); status != http.StatusBadRequest {
			t.Fatalf("invalid character %s: %d", invalid, status)
		}
	}
	if status, body := call(http.MethodPut, "/app/v1/character", ownerToken, hero); status != http.StatusOK {
		t.Fatalf("save hero: %d %s", status, body)
	}
	console := newAdminServer(t, dbPool, box)
	adminJSON(t, console, http.MethodPut, "/admin/v1/game/"+owner.ID.String(), `{"scarf":"mint"}`, nil)
	for _, token := range []string{ownerToken, strangerToken} {
		status, data := call(http.MethodGet, "/app/v1/game", token, "")
		var profile store.GameProfile
		if status != 200 || json.Unmarshal(data, &profile) != nil || len(profile.Gear) != 5 ||
			(token == ownerToken && profile.Cosmetic != "mint") || (token == strangerToken && profile.Cosmetic != "") {
			t.Fatalf("game profile: %d %s", status, data)
		}
	}
	if status, _ := adminCall(t, console, http.MethodPut, "/admin/v1/game", `{"gear":[]}`); status != 400 {
		t.Fatalf("invalid gear accepted: %d", status)
	}
	relogin, _ := login(777001, "Owner")
	for _, token := range []string{relogin, strangerToken} {
		status, body := call(http.MethodGet, "/app/v1/me", token, "")
		var profile domain.CharacterProfile
		if status != http.StatusOK || json.Unmarshal(body, &profile) != nil || profile.HeroLevel != 1 {
			t.Fatalf("read character: %d %s", status, body)
		}
		if token == strangerToken {
			if profile.Character != nil {
				t.Fatal("foreign character visible")
			}
		} else if c := profile.Character; c == nil || c.Name != "Искра" || c.Class != "mage" || c.Skin == nil || *c.Skin != 0 || c.HairColor == nil || *c.HairColor != 7 {
			t.Fatalf("saved character lost: %s", body)
		}
	}
	if status, _ := call(http.MethodDelete, "/app/v1/client-keys/"+created.ID, strangerToken, ""); status != http.StatusNotFound {
		t.Fatalf("foreign revoke: status %d", status)
	}
	status, body = call(http.MethodGet, "/app/v1/client-keys", strangerToken, "")
	if status != http.StatusOK || strings.TrimSpace(string(body)) != "[]" {
		t.Fatalf("stranger keys: status %d, body %s", status, body)
	}

	if status, body := call(http.MethodDelete, "/app/v1/client-keys/"+created.ID, ownerToken, ""); status != http.StatusNoContent {
		t.Fatalf("revoke: status %d, body %s", status, body)
	}
	status, body = call(http.MethodGet, "/app/v1/client-keys", ownerToken, "")
	if status != http.StatusOK {
		t.Fatalf("list after revoke: status %d", status)
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].RevokedAt == nil {
		t.Fatalf("revoked key = %+v", list)
	}
}

func testContributions(t *testing.T, dbPool *pgxpool.Pool, box *secrets.Box) {
	truncate(t, dbPool)
	const botToken = "123456:E2E-BOT"
	adminSrv := newAdminServer(t, dbPool, box)

	var upstreamMode struct {
		sync.Mutex
		quota bool
	}
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/openai/v1/models":
			if r.Header.Get("Authorization") != "Bearer good-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"data":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/openai/v1/chat/completions":
			upstreamMode.Lock()
			quota := upstreamMode.quota
			upstreamMode.Unlock()
			if quota {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				io.WriteString(w, `{"error":"quota"}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"choices":[],"usage":{"prompt_tokens":40,"total_tokens":100}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamSrv.Close()

	var provider domain.Provider
	adminJSON(t, adminSrv, http.MethodPost, "/admin/v1/providers",
		fmt.Sprintf(`{"name":"groq","kind":"openai","base_url":%q,"path_prefix":"/openai/v1","default_daily_tokens":1000}`,
			upstreamSrv.URL), &provider)
	if provider.DefaultDailyTokens != 1000 {
		t.Fatalf("provider = %+v", provider)
	}

	userSrv := httptest.NewServer(userapi.New(store.New(dbPool), box, adminToken, botToken, testLogger()))
	defer userSrv.Close()
	userCall := func(method, path, token, body string) (int, []byte) {
		req, err := http.NewRequest(method, userSrv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, data
	}
	init := signedInitDataE2E(t, botToken, tgauth.User{ID: 888001, FirstName: "Contributor"}, time.Now().Unix())
	status, body := userCall(http.MethodPost, "/app/v1/auth/telegram", "",
		fmt.Sprintf(`{"init_data":%q}`, init))
	if status != http.StatusOK {
		t.Fatalf("login: status %d, body %s", status, body)
	}
	var login struct {
		Token string      `json:"token"`
		User  domain.User `json:"user"`
	}
	if err := json.Unmarshal(body, &login); err != nil {
		t.Fatal(err)
	}
	userToken := login.Token
	checkLevel := func(want int) {
		t.Helper()
		status, data := userCall(http.MethodGet, "/app/v1/me", userToken, "")
		var profile domain.CharacterProfile
		if status != http.StatusOK || json.Unmarshal(data, &profile) != nil || profile.HeroLevel != want {
			t.Fatalf("want hero level %d: %d %s", want, status, data)
		}
	}

	status, body = userCall(http.MethodGet, "/app/v1/providers", userToken, "")
	if status != http.StatusOK || !strings.Contains(string(body), `"name":"groq"`) ||
		!strings.Contains(string(body), `"default_daily_tokens":1000`) {
		t.Fatalf("providers: status %d, body %s", status, body)
	}

	// A key that the upstream rejects must not enter the pool.
	status, body = userCall(http.MethodPost, "/app/v1/upstream-keys", userToken,
		fmt.Sprintf(`{"provider_id":%q,"api_key":"bad-key","label":"bad","email":"user@example.com"}`, provider.ID))
	if status != http.StatusBadRequest || !strings.Contains(string(body), "key check failed") {
		t.Fatalf("bad key: status %d, body %s", status, body)
	}
	checkLevel(1)

	status, body = userCall(http.MethodPost, "/app/v1/upstream-keys", userToken,
		fmt.Sprintf(`{"provider_id":%q,"api_key":"good-key","label":"my groq","email":" user@example.com "}`, provider.ID))
	if status != http.StatusCreated {
		t.Fatalf("contribute: status %d, body %s", status, body)
	}
	var contributed userapi.UpstreamKeyView
	if err := json.Unmarshal(body, &contributed); err != nil {
		t.Fatal(err)
	}
	if contributed.OwnerUserID == nil || *contributed.OwnerUserID != login.User.ID ||
		contributed.CapacityToday != 1000 || contributed.ProviderName != "groq" {
		t.Fatalf("contributed = %+v", contributed)
	}
	var contributorEmail string
	if err := dbPool.QueryRow(context.Background(), `SELECT contributor_email FROM upstream_keys WHERE id = $1`, contributed.ID).Scan(&contributorEmail); err != nil || contributorEmail != "user@example.com" {
		t.Fatalf("contributor email = %q, err = %v", contributorEmail, err)
	}
	if strings.Contains(string(body), "user@example.com") || strings.Contains(string(body), "good-key") {
		t.Fatal("contribution response exposed email or key")
	}
	status, body = userCall(http.MethodGet, "/app/v1/upstream-keys", userToken, "")
	var own []userapi.UpstreamKeyView
	if status != http.StatusOK || json.Unmarshal(body, &own) != nil || len(own) != 1 ||
		own[0].ID != contributed.ID || own[0].Email != "user@example.com" || own[0].Label != "my groq" ||
		strings.Contains(string(body), "good-key") {
		t.Fatalf("own key metadata: %d %s", status, body)
	}
	otherInit := signedInitDataE2E(t, botToken, tgauth.User{ID: 888002, FirstName: "Other"}, time.Now().Unix())
	status, body = userCall(http.MethodPost, "/app/v1/auth/telegram", "", fmt.Sprintf(`{"init_data":%q}`, otherInit))
	var other struct {
		Token string `json:"token"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &other) != nil || other.Token == "" {
		t.Fatal("second contributor login failed")
	}
	if status, data := userCall(http.MethodGet, "/app/v1/upstream-keys", other.Token, ""); status != http.StatusOK || strings.TrimSpace(string(data)) != "[]" {
		t.Fatal("another user can see foreign keys")
	}
	if status, data := adminCall(t, adminSrv, http.MethodGet, "/admin/v1/upstream-keys", ""); status != http.StatusOK || strings.Contains(string(data), "user@example.com") {
		t.Fatal("pooled key listing must not expose contributor email")
	}
	if status, _ := userCall(http.MethodPost, "/app/v1/upstream-keys", userToken,
		fmt.Sprintf(`{"provider_id":%q,"api_key":"good-key","label":"dup","email":"user@example.com"}`, provider.ID)); status != http.StatusConflict {
		t.Fatalf("duplicate key: status %d", status)
	}
	checkLevel(2)

	entitlement := func() domain.Entitlement {
		status, body := userCall(http.MethodGet, "/app/v1/entitlement", userToken, "")
		if status != http.StatusOK {
			t.Fatalf("entitlement: status %d, body %s", status, body)
		}
		var e domain.Entitlement
		if err := json.Unmarshal(body, &e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	e := entitlement()
	if e.Rank != domain.RankUser || e.ContributedKeys != 1 || e.CapacityToday != 1000 ||
		e.EntitlementToday != 700 || e.RemainingToday != 700 || e.Unlimited {
		t.Fatalf("entitlement = %+v", e)
	}

	status, body = userCall(http.MethodPost, "/app/v1/client-keys", userToken, `{"name":"laptop"}`)
	if status != http.StatusCreated {
		t.Fatalf("create client key: status %d, body %s", status, body)
	}
	var clientKey struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if err := json.Unmarshal(body, &clientKey); err != nil {
		t.Fatal(err)
	}

	proxyURL, shutdown := newProxyServer(t, dbPool, box)
	pstatus, pbody := proxyCall(t, proxyURL, http.MethodPost, "/openai/groq/chat/completions", clientKey.Key, `{"messages":[]}`)
	if pstatus != http.StatusOK {
		t.Fatalf("proxy request: status %d, body %s", pstatus, pbody)
	}
	shutdown()

	e = entitlement()
	if e.UsedToday != 100 || e.RemainingToday != 600 {
		t.Fatalf("entitlement after request = %+v", e)
	}

	// Simulate the rest of the daily share being consumed.
	if _, err := dbPool.Exec(context.Background(),
		`INSERT INTO request_log (request_id, client_key_id, method, path, status_code, upstream_status, attempts, latency_ms, total_tokens)
		 VALUES ('sim', $1, 'POST', '/x', 200, 200, 1, 1, 600)`, clientKey.ID); err != nil {
		t.Fatal(err)
	}
	proxyURL, shutdown = newProxyServer(t, dbPool, box)
	pstatus, pbody = proxyCall(t, proxyURL, http.MethodPost, "/openai/groq/chat/completions", clientKey.Key, `{"messages":[]}`)
	if pstatus != http.StatusTooManyRequests || !strings.Contains(pbody, "daily inference share exhausted") {
		t.Fatalf("over share: status %d, body %s", pstatus, pbody)
	}
	shutdown()

	// Premium rank is unlimited.
	adminJSON(t, adminSrv, http.MethodPut, "/admin/v1/accounts/"+login.User.ID.String()+"/policy", `{"rank":"premium"}`, nil)
	if e := entitlement(); !e.Unlimited || e.Rank != domain.RankPremium {
		t.Fatalf("premium entitlement = %+v", e)
	}
	checkLevel(2)
	proxyURL, shutdown = newProxyServer(t, dbPool, box)
	if status, body := proxyCall(t, proxyURL, http.MethodPost, "/openai/groq/chat/completions", clientKey.Key, `{"messages":[]}`); status != http.StatusOK {
		t.Fatalf("premium request: status %d, body %s", status, body)
	}
	shutdown()

	// A 429 from upstream records how many tokens the key served today as its
	// observed capacity.
	upstreamMode.Lock()
	upstreamMode.quota = true
	upstreamMode.Unlock()
	proxyURL, shutdown = newProxyServer(t, dbPool, box)
	_, _ = proxyCall(t, proxyURL, http.MethodPost, "/openai/groq/chat/completions", clientKey.Key, `{"messages":[]}`)
	shutdown()
	waitFor(t, "observed capacity", func() bool {
		var capacity int64
		err := dbPool.QueryRow(context.Background(),
			`SELECT coalesce(max(capacity), 0) FROM upstream_key_daily WHERE key_id = $1`,
			contributed.ID).Scan(&capacity)
		return err == nil && capacity == 200
	})

	// Back to a regular user: removing the contributed key closes access.
	adminJSON(t, adminSrv, http.MethodPut, "/admin/v1/accounts/"+login.User.ID.String()+"/policy", `{"rank":"user"}`, nil)
	if status, body := userCall(http.MethodDelete, "/app/v1/upstream-keys/"+contributed.ID.String(), userToken, ""); status != http.StatusNoContent {
		t.Fatalf("delete contributed key: status %d, body %s", status, body)
	}
	if e := entitlement(); e.ContributedKeys != 0 || e.EntitlementToday != 0 {
		t.Fatalf("entitlement after removal = %+v", e)
	}
	proxyURL, shutdown = newProxyServer(t, dbPool, box)
	pstatus, pbody = proxyCall(t, proxyURL, http.MethodPost, "/openai/groq/chat/completions", clientKey.Key, `{"messages":[]}`)
	if pstatus != http.StatusTooManyRequests || !strings.Contains(pbody, "no contributed keys") {
		t.Fatalf("no keys: status %d, body %s", pstatus, pbody)
	}
	checkLevel(2)
	if status, body := userCall(http.MethodPost, "/app/v1/upstream-keys", userToken,
		fmt.Sprintf(`{"provider_id":%q,"api_key":"good-key","email":"user@example.com"}`, provider.ID)); status != http.StatusCreated {
		t.Fatalf("resubmit: %d %s", status, body)
	}
	checkLevel(2)
	if _, err := dbPool.Exec(context.Background(), `UPDATE upstream_keys SET contributor_email = NULL WHERE owner_user_id = $1`, login.User.ID); err != nil {
		t.Fatal(err)
	}
	status, body = userCall(http.MethodGet, "/app/v1/upstream-keys", userToken, "")
	var legacy []userapi.UpstreamKeyView
	if status != http.StatusOK || json.Unmarshal(body, &legacy) != nil || len(legacy) != 1 || legacy[0].Email != "" || legacy[0].Label != "" {
		t.Fatalf("legacy key without metadata: %d %s", status, body)
	}
	account := "/admin/v1/accounts/" + login.User.ID.String()
	if status, _ := adminCall(t, adminSrv, http.MethodPut, account+"/policy", `{"rank":"admin"}`); status != http.StatusBadRequest {
		t.Fatalf("staff rank accepted: %d", status)
	}
	adminJSON(t, adminSrv, http.MethodPut, account+"/policy",
		fmt.Sprintf(`{"rank":"user","premium_until":%q,"daily_tokens":1}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339)), nil)
	if e := entitlement(); e.Rank != domain.RankPremium {
		t.Fatalf("temporary premium not active: %+v", e)
	}
	if status, body := proxyCall(t, proxyURL, http.MethodPost, "/openai/groq/chat/completions", clientKey.Key, `{"messages":[]}`); status != http.StatusTooManyRequests || !strings.Contains(body, "account daily token limit") {
		t.Fatalf("premium bypassed account limit: %d %s", status, body)
	}
	adminJSON(t, adminSrv, http.MethodPost, account+"/suspension", `{"suspended":true}`, nil)
	if status, _ := proxyCall(t, proxyURL, http.MethodPost, "/openai/groq/chat/completions", clientKey.Key, `{"messages":[]}`); status != http.StatusUnauthorized {
		t.Fatalf("suspended client key: %d", status)
	}
	adminJSON(t, adminSrv, http.MethodPost, account+"/suspension", `{"suspended":false}`, nil)
	if status, _ := userCall(http.MethodGet, "/app/v1/me", userToken, ""); status != http.StatusUnauthorized {
		t.Fatalf("pre-suspension session restored: %d", status)
	}
	shutdown()
}
