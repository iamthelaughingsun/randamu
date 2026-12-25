package proxy

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"randamu/internal/authkey"
	"randamu/internal/domain"
	"randamu/internal/pool"
)

const testClientKey = "rnd_test_client_key"

type fakeAuth struct {
	identities map[string]domain.ClientIdentity
}

func (f *fakeAuth) Authenticate(_ context.Context, hash []byte) (domain.ClientIdentity, error) {
	id, ok := f.identities[hex.EncodeToString(hash)]
	if !ok {
		return domain.ClientIdentity{}, errors.New("unknown key")
	}
	return id, nil
}

type failureRecord struct {
	id         uuid.UUID
	status     int
	retryAfter time.Duration
}

type fakeKeys struct {
	mu         sync.Mutex
	keys       []domain.Key
	handed     map[uuid.UUID]domain.Key
	acquired   []uuid.UUID
	excluded   [][]uuid.UUID
	successes  []uuid.UUID
	failures   []failureRecord
	sticky     map[string]domain.Key
	remembered map[string]uuid.UUID
	forgotten  []string
	provider   domain.Provider
}

func (f *fakeKeys) Acquire(_ context.Context, provider domain.Provider, exclude []uuid.UUID) (domain.Route, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.excluded = append(f.excluded, append([]uuid.UUID(nil), exclude...))
	if len(f.keys) == 0 {
		return domain.Route{}, pool.ErrNoKeys
	}
	key := f.keys[0]
	f.keys = f.keys[1:]
	f.acquired = append(f.acquired, key.ID)
	if f.handed == nil {
		f.handed = map[uuid.UUID]domain.Key{}
	}
	f.handed[key.ID] = key
	return domain.Route{Key: key, Provider: provider}, nil
}

func (f *fakeKeys) ReportSuccess(_ context.Context, id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.successes = append(f.successes, id)
}

func (f *fakeKeys) ReportFailure(_ context.Context, id uuid.UUID, status int, retryAfter time.Duration, _ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures = append(f.failures, failureRecord{id: id, status: status, retryAfter: retryAfter})
}

func (f *fakeKeys) StickyKey(_ context.Context, resourceName string) (domain.Route, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key, ok := f.sticky[resourceName]
	if !ok {
		return domain.Route{}, false
	}
	provider := f.provider
	if provider.ID == uuid.Nil {
		provider = domain.Provider{Name: "gemini", Kind: domain.ProviderGemini}
	}
	return domain.Route{Key: key, Provider: provider}, true
}

func (f *fakeKeys) RememberResource(_ context.Context, resourceName string, keyID uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.remembered == nil {
		f.remembered = map[string]uuid.UUID{}
	}
	f.remembered[resourceName] = keyID
	if f.sticky == nil {
		f.sticky = map[string]domain.Key{}
	}
	if key, ok := f.handed[keyID]; ok {
		f.sticky[resourceName] = key
	}
}

func (f *fakeKeys) ForgetResource(_ context.Context, resourceName string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgotten = append(f.forgotten, resourceName)
	delete(f.sticky, resourceName)
}

func (f *fakeKeys) snapshot() (acquired []uuid.UUID, successes []uuid.UUID, failures []failureRecord, excluded [][]uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID(nil), f.acquired...),
		append([]uuid.UUID(nil), f.successes...),
		append([]failureRecord(nil), f.failures...),
		append([][]uuid.UUID(nil), f.excluded...)
}

type fakeAudit struct {
	mu      sync.Mutex
	entries []domain.AuditEntry
}

func (f *fakeAudit) Record(entry domain.AuditEntry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries = append(f.entries, entry)
}

func (f *fakeAudit) wait(t *testing.T, n int) []domain.AuditEntry {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		if len(f.entries) >= n {
			entries := append([]domain.AuditEntry(nil), f.entries...)
			f.mu.Unlock()
			return entries
		}
		f.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d audit entries", n)
	return nil
}

// fakeRouter maps every path to one provider, like the real registry does for
// the native Gemini routes.
type fakeRouter struct {
	provider domain.Provider
	path     string
	ok       bool
}

func (f *fakeRouter) Resolve(_ context.Context, path string) (domain.Provider, string, bool) {
	if f.path != "" {
		return f.provider, f.path, f.ok
	}
	return f.provider, path, f.ok
}

type testEnv struct {
	proxyURL string
	keys     *fakeKeys
	audit    *fakeAudit
	keyID    uuid.UUID
	userID   uuid.UUID
	provider domain.Provider
}

func newTestEnv(t *testing.T, upstream http.Handler, keys *fakeKeys) *testEnv {
	t.Helper()
	upstreamServer := httptest.NewServer(upstream)
	t.Cleanup(upstreamServer.Close)

	upstreamURL, err := url.Parse(upstreamServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	return newTestEnvWithProvider(t, domain.Provider{
		ID:      uuid.New(),
		Name:    "gemini",
		Kind:    domain.ProviderGemini,
		BaseURL: upstreamURL.String(),
		Enabled: true,
	}, "", keys)
}

func newTestEnvWithProvider(t *testing.T, provider domain.Provider, resolvedPath string, keys *fakeKeys) *testEnv {
	t.Helper()
	env := &testEnv{
		keys:     keys,
		audit:    &fakeAudit{},
		keyID:    uuid.New(),
		userID:   uuid.New(),
		provider: provider,
	}
	keys.provider = provider
	auth := &fakeAuth{identities: map[string]domain.ClientIdentity{
		hex.EncodeToString(authkey.Hash(testClientKey)): {KeyID: env.keyID, UserID: env.userID},
	}}
	p, err := New(Deps{
		Auth:             auth,
		Keys:             keys,
		Router:           &fakeRouter{provider: provider, path: resolvedPath, ok: true},
		Audit:            env.audit,
		MaxAttempts:      3,
		MaxBodyBytes:     1 << 20,
		SpoolMemoryBytes: 1 << 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(p)
	t.Cleanup(server.Close)
	env.proxyURL = server.URL
	return env
}

func doRequest(t *testing.T, method, target, body string, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestProxySuccess(t *testing.T) {
	upstreamID := uuid.New()
	var seenMu sync.Mutex
	var seen struct {
		path   string
		query  url.Values
		apiKey string
		body   string
	}
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seenMu.Lock()
		seen.path = r.URL.Path
		seen.query = r.URL.Query()
		seen.apiKey = r.Header.Get("x-goog-api-key")
		seen.body = string(body)
		seenMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[],"usageMetadata":{"promptTokenCount":11,"totalTokenCount":17}}`)
	})

	keys := &fakeKeys{keys: []domain.Key{{ID: upstreamID, APIKey: "upstream-1"}}}
	env := newTestEnv(t, upstream, keys)

	requestBody := `{"contents":[{"parts":[{"text":"hi"}]}]}`
	resp := doRequest(t, http.MethodPost,
		env.proxyURL+"/v1beta/models/gemini-2.5-pro:generateContent?key="+testClientKey+"&alt=sse",
		requestBody, map[string]string{"Content-Type": "application/json"})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, readBody(t, resp))
	}
	if got := readBody(t, resp); !strings.Contains(got, "usageMetadata") {
		t.Fatalf("body = %q", got)
	}
	seenMu.Lock()
	defer seenMu.Unlock()
	if seen.path != "/v1beta/models/gemini-2.5-pro:generateContent" {
		t.Errorf("upstream path = %q", seen.path)
	}
	if seen.query.Get("alt") != "sse" {
		t.Errorf("alt query lost: %v", seen.query)
	}
	if seen.query.Get("key") != "" {
		t.Errorf("client key leaked in query: %v", seen.query)
	}
	if seen.apiKey != "upstream-1" {
		t.Errorf("upstream key = %q", seen.apiKey)
	}
	if seen.body != requestBody {
		t.Errorf("body = %q", seen.body)
	}

	entries := env.audit.wait(t, 1)
	e := entries[0]
	if e.StatusCode != 200 || e.Model != "gemini-2.5-pro" || e.Attempts != 1 {
		t.Errorf("audit entry = %+v", e)
	}
	if e.UpstreamKeyID == nil || *e.UpstreamKeyID != upstreamID {
		t.Errorf("audit upstream key = %v", e.UpstreamKeyID)
	}
	if e.ProviderID == nil || *e.ProviderID != env.provider.ID {
		t.Errorf("audit provider = %v", e.ProviderID)
	}
	if e.ClientKeyID == nil || *e.ClientKeyID != env.keyID {
		t.Errorf("audit client key = %v", e.ClientKeyID)
	}
	if e.PromptTokens == nil || *e.PromptTokens != 11 || e.TotalTokens == nil || *e.TotalTokens != 17 {
		t.Errorf("audit tokens = %v/%v", e.PromptTokens, e.TotalTokens)
	}
}

func TestProxyOpenAIProvider(t *testing.T) {
	upstreamID := uuid.New()
	var mu sync.Mutex
	var gotAuth, gotGoog, gotPath string
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = r.Header.Get("Authorization")
		gotGoog = r.Header.Get("x-goog-api-key")
		gotPath = r.URL.Path
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[],"usage":{"prompt_tokens":4,"total_tokens":9}}`)
	})
	keys := &fakeKeys{keys: []domain.Key{{ID: upstreamID, APIKey: "gsk_upstream"}}}
	provider := domain.Provider{ID: uuid.New(), Name: "groq", Kind: domain.ProviderOpenAI,
		BaseURL: "http://placeholder", PathPrefix: "/openai/v1", Enabled: true}

	upstreamSrv := httptest.NewServer(upstream)
	t.Cleanup(upstreamSrv.Close)
	u, _ := url.Parse(upstreamSrv.URL)
	provider.BaseURL = u.String()

	env := newTestEnvWithProvider(t, provider, "/chat/completions", keys)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/openai/groq/chat/completions",
		`{"messages":[]}`, map[string]string{
			"Authorization": "Bearer " + testClientKey,
			"Content-Type":  "application/json",
		})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, readBody(t, resp))
	}
	readBody(t, resp)

	mu.Lock()
	defer mu.Unlock()
	if gotAuth != "Bearer gsk_upstream" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotGoog != "" {
		t.Errorf("x-goog-api-key must not be sent to an OpenAI provider: %q", gotGoog)
	}
	if gotPath != "/openai/v1/chat/completions" {
		t.Errorf("upstream path = %q, want the provider prefix + client path", gotPath)
	}

	entries := env.audit.wait(t, 1)
	if entries[0].PromptTokens == nil || *entries[0].PromptTokens != 4 ||
		entries[0].TotalTokens == nil || *entries[0].TotalTokens != 9 {
		t.Errorf("OpenAI usage not parsed: %+v", entries[0])
	}
}

func TestProxyGeminiAuthorizationMode(t *testing.T) {
	var mu sync.Mutex
	var gotAuth, gotGoog string
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = r.Header.Get("Authorization")
		gotGoog = r.Header.Get("x-goog-api-key")
		mu.Unlock()
		io.WriteString(w, "{}")
	})
	keys := &fakeKeys{keys: []domain.Key{{ID: uuid.New(), APIKey: "upstream-1"}}}
	env := newTestEnv(t, upstream, keys)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/v1beta/openai/chat/completions", "{}",
		map[string]string{"Authorization": "Bearer " + testClientKey})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	readBody(t, resp)
	env.audit.wait(t, 1)

	mu.Lock()
	defer mu.Unlock()
	if gotAuth != "Bearer upstream-1" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotGoog != "upstream-1" {
		t.Errorf("x-goog-api-key = %q", gotGoog)
	}
}

func TestProxyUnknownRoute(t *testing.T) {
	auth := &fakeAuth{identities: map[string]domain.ClientIdentity{
		hex.EncodeToString(authkey.Hash(testClientKey)): {KeyID: uuid.New(), UserID: uuid.New()},
	}}
	p, err := New(Deps{
		Auth:             auth,
		Keys:             &fakeKeys{},
		Router:           &fakeRouter{ok: false},
		Audit:            &fakeAudit{},
		MaxAttempts:      3,
		MaxBodyBytes:     1 << 20,
		SpoolMemoryBytes: 1 << 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(p)
	t.Cleanup(server.Close)

	resp := doRequest(t, http.MethodGet, server.URL+"/v1beta/models", "", map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for an unroutable path", resp.StatusCode)
	}
}
