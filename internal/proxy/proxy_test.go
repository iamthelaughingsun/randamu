package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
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
	keys       []domain.UpstreamKey
	handed     map[uuid.UUID]domain.UpstreamKey
	acquired   []uuid.UUID
	excluded   [][]uuid.UUID
	successes  []uuid.UUID
	failures   []failureRecord
	sticky     map[string]domain.UpstreamKey
	remembered map[string]uuid.UUID
	forgotten  []string
}

func (f *fakeKeys) Acquire(_ context.Context, exclude []uuid.UUID) (domain.UpstreamKey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.excluded = append(f.excluded, append([]uuid.UUID(nil), exclude...))
	if len(f.keys) == 0 {
		return domain.UpstreamKey{}, pool.ErrNoKeys
	}
	key := f.keys[0]
	f.keys = f.keys[1:]
	f.acquired = append(f.acquired, key.ID)
	if f.handed == nil {
		f.handed = map[uuid.UUID]domain.UpstreamKey{}
	}
	f.handed[key.ID] = key
	return key, nil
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

func (f *fakeKeys) StickyKey(_ context.Context, fileName string) (domain.UpstreamKey, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key, ok := f.sticky[fileName]
	return key, ok
}

func (f *fakeKeys) RememberFile(_ context.Context, fileName string, keyID uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.remembered == nil {
		f.remembered = map[string]uuid.UUID{}
	}
	f.remembered[fileName] = keyID
	if f.sticky == nil {
		f.sticky = map[string]domain.UpstreamKey{}
	}
	if key, ok := f.handed[keyID]; ok {
		f.sticky[fileName] = key
	}
}

func (f *fakeKeys) ForgetFile(_ context.Context, fileName string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgotten = append(f.forgotten, fileName)
	delete(f.sticky, fileName)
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

type testEnv struct {
	proxyURL string
	keys     *fakeKeys
	audit    *fakeAudit
	keyID    uuid.UUID
	userID   uuid.UUID
}

func newTestEnv(t *testing.T, upstream http.Handler, keys *fakeKeys) *testEnv {
	t.Helper()
	upstreamServer := httptest.NewServer(upstream)
	t.Cleanup(upstreamServer.Close)

	upstreamURL, err := url.Parse(upstreamServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	return newTestEnvWithUpstream(t, upstreamURL, keys)
}

func newTestEnvWithUpstream(t *testing.T, upstreamURL *url.URL, keys *fakeKeys) *testEnv {
	t.Helper()
	env := &testEnv{
		keys:   keys,
		audit:  &fakeAudit{},
		keyID:  uuid.New(),
		userID: uuid.New(),
	}
	auth := &fakeAuth{identities: map[string]domain.ClientIdentity{
		hex.EncodeToString(authkey.Hash(testClientKey)): {KeyID: env.keyID, UserID: env.userID},
	}}
	p, err := New(Deps{
		Upstream:         upstreamURL,
		Auth:             auth,
		Keys:             keys,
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

	keys := &fakeKeys{keys: []domain.UpstreamKey{{ID: upstreamID, APIKey: "upstream-1"}}}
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
	if e.GeminiKeyID == nil || *e.GeminiKeyID != upstreamID {
		t.Errorf("audit gemini key = %v", e.GeminiKeyID)
	}
	if e.ClientKeyID == nil || *e.ClientKeyID != env.keyID {
		t.Errorf("audit client key = %v", e.ClientKeyID)
	}
	if e.PromptTokens == nil || *e.PromptTokens != 11 || e.TotalTokens == nil || *e.TotalTokens != 17 {
		t.Errorf("audit tokens = %v/%v", e.PromptTokens, e.TotalTokens)
	}
}

func TestProxyRetriesRetryableStatusAndReplaysBody(t *testing.T) {
	key1, key2 := uuid.New(), uuid.New()
	var calls atomic.Int32
	var bodies []string
	var bodyMu sync.Mutex
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodyMu.Lock()
		bodies = append(bodies, string(body))
		bodyMu.Unlock()
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":{"code":429,"details":[{"retryDelay":"9s"}]}}`)
			return
		}
		io.WriteString(w, `{"ok":true}`)
	})

	keys := &fakeKeys{keys: []domain.UpstreamKey{
		{ID: key1, APIKey: "upstream-1"},
		{ID: key2, APIKey: "upstream-2"},
	}}
	env := newTestEnv(t, upstream, keys)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/v1beta/models/gemini-2.5-pro:generateContent",
		"payload", map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	readBody(t, resp)

	acquired, successes, failures, excluded := keys.snapshot()
	if len(acquired) != 2 || acquired[0] != key1 || acquired[1] != key2 {
		t.Fatalf("acquired = %v", acquired)
	}
	if len(failures) != 1 || failures[0].id != key1 || failures[0].status != 429 || failures[0].retryAfter != 7*time.Second {
		t.Fatalf("failures = %+v", failures)
	}
	if len(successes) != 1 || successes[0] != key2 {
		t.Fatalf("successes = %v", successes)
	}
	if len(excluded) != 2 || len(excluded[1]) != 1 || excluded[1][0] != key1 {
		t.Fatalf("excluded = %v", excluded)
	}

	bodyMu.Lock()
	defer bodyMu.Unlock()
	if len(bodies) != 2 || bodies[0] != "payload" || bodies[1] != "payload" {
		t.Fatalf("bodies = %q", bodies)
	}

	entries := env.audit.wait(t, 1)
	if entries[0].Attempts != 2 || entries[0].StatusCode != 200 {
		t.Fatalf("audit = %+v", entries[0])
	}
}

func TestProxyDoesNotRetryBadRequest(t *testing.T) {
	keyID := uuid.New()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"code":400,"message":"bad"}}`)
	})
	keys := &fakeKeys{keys: []domain.UpstreamKey{{ID: keyID, APIKey: "upstream-1"}}}
	env := newTestEnv(t, upstream, keys)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/v1beta/models/x:generateContent",
		"{}", map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if body := readBody(t, resp); !strings.Contains(body, `"bad"`) {
		t.Fatalf("body = %q", body)
	}

	acquired, _, failures, _ := keys.snapshot()
	if len(acquired) != 1 || len(failures) != 0 {
		t.Fatalf("acquired=%v failures=%v", acquired, failures)
	}
	entries := env.audit.wait(t, 1)
	if entries[0].StatusCode != 400 || entries[0].Attempts != 1 {
		t.Fatalf("audit = %+v", entries[0])
	}
}

func TestProxyMissingKey(t *testing.T) {
	env := newTestEnv(t, http.NotFoundHandler(), &fakeKeys{})
	resp := doRequest(t, http.MethodGet, env.proxyURL+"/v1beta/models", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestProxyInvalidKey(t *testing.T) {
	env := newTestEnv(t, http.NotFoundHandler(), &fakeKeys{})
	resp := doRequest(t, http.MethodGet, env.proxyURL+"/v1beta/models", "",
		map[string]string{"x-goog-api-key": "rnd_wrong"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestProxyNoKeysAvailable(t *testing.T) {
	env := newTestEnv(t, http.NotFoundHandler(), &fakeKeys{})
	resp := doRequest(t, http.MethodGet, env.proxyURL+"/v1beta/models", "",
		map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	entries := env.audit.wait(t, 1)
	if entries[0].StatusCode != 503 || entries[0].GeminiKeyID != nil {
		t.Fatalf("audit = %+v", entries[0])
	}
}

func TestProxyAuthorizationHeaderIsReplaced(t *testing.T) {
	upstreamID := uuid.New()
	var mu sync.Mutex
	var gotAuth, gotKey string
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = r.Header.Get("Authorization")
		gotKey = r.Header.Get("x-goog-api-key")
		mu.Unlock()
		for _, values := range r.Header {
			for _, value := range values {
				if strings.Contains(value, testClientKey) {
					t.Errorf("client key leaked upstream in header %q", value)
				}
			}
		}
		io.WriteString(w, "{}")
	})
	keys := &fakeKeys{keys: []domain.UpstreamKey{{ID: upstreamID, APIKey: "upstream-1"}}}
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
	if gotKey != "upstream-1" {
		t.Errorf("x-goog-api-key = %q", gotKey)
	}
}

func TestProxyTransportErrorsRetryThenBadGateway(t *testing.T) {
	upstreamURL, err := url.Parse("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	key1, key2 := uuid.New(), uuid.New()
	keys := &fakeKeys{keys: []domain.UpstreamKey{
		{ID: key1, APIKey: "k1"},
		{ID: key2, APIKey: "k2"},
	}}
	env := newTestEnvWithUpstream(t, upstreamURL, keys)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/v1beta/models/x:generateContent",
		"{}", map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	acquired, _, failures, _ := keys.snapshot()
	if len(acquired) != 2 || len(failures) != 0 {
		t.Fatalf("acquired=%v failures=%v", acquired, failures)
	}
	entries := env.audit.wait(t, 1)
	if entries[0].StatusCode != 502 {
		t.Fatalf("audit = %+v", entries[0])
	}
}

func TestProxyReturnsLastUpstreamErrorWhenPoolIsExhausted(t *testing.T) {
	keyID := uuid.New()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":{"code":429}}`)
	})
	keys := &fakeKeys{keys: []domain.UpstreamKey{{ID: keyID, APIKey: "upstream-1"}}}
	env := newTestEnv(t, upstream, keys)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/v1beta/models/x:generateContent", "{}",
		map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", resp.StatusCode)
	}
	if got := resp.Header.Get("Retry-After"); got != "3" {
		t.Fatalf("Retry-After = %q", got)
	}
	acquired, _, failures, _ := keys.snapshot()
	if len(acquired) != 1 || len(failures) != 1 {
		t.Fatalf("acquired=%v failures=%v", acquired, failures)
	}
	entries := env.audit.wait(t, 1)
	if entries[0].StatusCode != http.StatusTooManyRequests {
		t.Fatalf("audit = %+v", entries[0])
	}
}

func TestProxyStreamsImmediately(t *testing.T) {
	gate := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(gate) }) }

	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		io.WriteString(w, "data: first\n\n")
		flusher.Flush()
		<-gate
		io.WriteString(w, "data: second\n\n")
		flusher.Flush()
	})
	keys := &fakeKeys{keys: []domain.UpstreamKey{{ID: uuid.New(), APIKey: "upstream-1"}}}
	env := newTestEnv(t, upstream, keys)

	req, err := http.NewRequest(http.MethodGet,
		env.proxyURL+"/v1beta/models/x:streamGenerateContent?alt=sse&key="+testClientKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	timer := time.AfterFunc(5*time.Second, release)
	defer timer.Stop()
	defer release()

	reader := bufio.NewReader(resp.Body)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if line != "data: first\n" {
		t.Fatalf("first line = %q", line)
	}
	if !timer.Stop() {
		t.Fatal("proxy buffered the stream: first chunk did not arrive before the timeout")
	}
	release()
	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rest), "data: second") {
		t.Fatalf("rest = %q", rest)
	}
}

func TestProxyFilesAPIIsSticky(t *testing.T) {
	keyID := uuid.New()
	var seen []string
	var seenMu sync.Mutex
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("x-goog-api-key"))
		seenMu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"file":{"name":"files/abc","uri":"https://example/files/abc"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1beta/files/abc":
			io.WriteString(w, "file-content")
		case r.Method == http.MethodDelete && r.URL.Path == "/v1beta/files/abc":
			io.WriteString(w, "{}")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	keys := &fakeKeys{keys: []domain.UpstreamKey{{ID: keyID, APIKey: "upstream-1"}}}
	env := newTestEnv(t, upstream, keys)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/upload/v1beta/files", "file-bytes",
		map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload status = %d", resp.StatusCode)
	}
	readBody(t, resp)
	env.audit.wait(t, 1)

	// The pool is now empty: only the sticky route can serve the file.
	resp = doRequest(t, http.MethodGet, env.proxyURL+"/v1beta/files/abc", "",
		map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d", resp.StatusCode)
	}
	if body := readBody(t, resp); body != "file-content" {
		t.Fatalf("get body = %q", body)
	}
	env.audit.wait(t, 2)

	resp = doRequest(t, http.MethodDelete, env.proxyURL+"/v1beta/files/abc", "",
		map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	readBody(t, resp)
	env.audit.wait(t, 3)

	keys.mu.Lock()
	defer keys.mu.Unlock()
	if keys.remembered["files/abc"] != keyID {
		t.Fatalf("remembered = %v", keys.remembered)
	}
	if len(keys.forgotten) != 1 || keys.forgotten[0] != "files/abc" {
		t.Fatalf("forgotten = %v", keys.forgotten)
	}
	if len(keys.acquired) != 1 {
		t.Fatalf("sticky requests must not acquire new keys, acquired = %v", keys.acquired)
	}
	seenMu.Lock()
	defer seenMu.Unlock()
	for _, s := range seen {
		if !strings.HasSuffix(s, "upstream-1") {
			t.Errorf("request used a different key: %q", s)
		}
	}
}

// wsHandshake sends a WebSocket upgrade through the proxy and returns the
// parsed 101 response plus a reader positioned at the tunneled bytes.
func wsHandshake(t *testing.T, proxyURL, path string) (net.Conn, *bufio.Reader, *http.Response) {
	t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(proxyURL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })

	fmt.Fprintf(conn, "GET %s HTTP/1.1\r\n", path)
	fmt.Fprintf(conn, "Host: randamu.local\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n")
	fmt.Fprintf(conn, "Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")

	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	return conn, reader, resp
}

func TestProxyWebSocketTunnel(t *testing.T) {
	upstreamID := uuid.New()
	var mu sync.Mutex
	var gotHeaderKey, gotQueryKey string

	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotHeaderKey = r.Header.Get("x-goog-api-key")
		gotQueryKey = r.URL.Query().Get("key")
		mu.Unlock()

		hijacker, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "hijacking unsupported", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: test-accept\r\n\r\n")
		rw.Flush()
		// Echo raw bytes: the proxy must not care about frame structure.
		_, _ = io.Copy(conn, rw.Reader)
	})

	keys := &fakeKeys{keys: []domain.UpstreamKey{{ID: upstreamID, APIKey: "upstream-1"}}}
	env := newTestEnv(t, upstream, keys)

	conn, reader, resp := wsHandshake(t, env.proxyURL,
		"/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key="+testClientKey)
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Sec-WebSocket-Accept"); got != "test-accept" {
		t.Fatalf("Sec-WebSocket-Accept = %q", got)
	}

	payload := []byte("opaque-frame-bytes")
	if _, err := conn.Write(payload); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, len(payload))
	if _, err := io.ReadFull(reader, echo); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(echo, payload) {
		t.Fatalf("echo = %q, want %q", echo, payload)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotHeaderKey != "upstream-1" {
		t.Errorf("x-goog-api-key = %q", gotHeaderKey)
	}
	if gotQueryKey != "upstream-1" {
		t.Errorf("query key = %q", gotQueryKey)
	}
}

func TestProxyWebSocketRetriesOn429(t *testing.T) {
	key1, key2 := uuid.New(), uuid.New()
	var mu sync.Mutex
	calls := 0

	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "hijacking unsupported", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		rw.Flush()
		_, _ = io.Copy(io.Discard, rw.Reader)
	})

	keys := &fakeKeys{keys: []domain.UpstreamKey{
		{ID: key1, APIKey: "upstream-1"},
		{ID: key2, APIKey: "upstream-2"},
	}}
	env := newTestEnv(t, upstream, keys)

	conn, _, resp := wsHandshake(t, env.proxyURL,
		"/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key="+testClientKey)
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	conn.Close()

	acquired, _, failures, excluded := keys.snapshot()
	if len(acquired) != 2 || acquired[0] != key1 || acquired[1] != key2 {
		t.Fatalf("acquired = %v", acquired)
	}
	if len(failures) != 1 || failures[0].id != key1 || failures[0].status != http.StatusTooManyRequests {
		t.Fatalf("failures = %+v", failures)
	}
	if len(excluded) != 2 || len(excluded[1]) != 1 || excluded[1][0] != key1 {
		t.Fatalf("excluded = %v", excluded)
	}
}
