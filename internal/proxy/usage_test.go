package proxy

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"randamu/internal/authkey"
	"randamu/internal/domain"
)

func TestUsageTrackerSSE(t *testing.T) {
	var u usageTracker
	// Gemini SSE: usage arrives in the last data line.
	gemini := "data: {\"candidates\":[{\"content\":{}}]}\n\n" +
		"data: {\"candidates\":[],\"usageMetadata\":{\"promptTokenCount\":12,\"totalTokenCount\":34}}\n\n" +
		"data: [DONE]\n"
	if _, err := io.WriteString(&u, gemini); err != nil {
		t.Fatal(err)
	}
	u.Flush()
	prompt, total := u.Usage()
	if prompt == nil || *prompt != 12 || total == nil || *total != 34 {
		t.Fatalf("gemini usage = %v/%v", prompt, total)
	}

	var o usageTracker
	// OpenAI SSE with stream_options.include_usage: empty choices + usage.
	openai := "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":5,\"total_tokens\":9}}\n\n" +
		"data: [DONE]\n\n"
	_, _ = io.WriteString(&o, openai)
	o.Flush()
	prompt, total = o.Usage()
	if prompt == nil || *prompt != 5 || total == nil || *total != 9 {
		t.Fatalf("openai usage = %v/%v", prompt, total)
	}
}

func TestUsageTrackerSplitWrites(t *testing.T) {
	var u usageTracker
	line := "data: {\"usageMetadata\":{\"promptTokenCount\":7,\"totalTokenCount\":8}}\n"
	for i := range len(line) {
		_, _ = io.WriteString(&u, line[i:i+1])
	}
	u.Flush()
	prompt, total := u.Usage()
	if prompt == nil || *prompt != 7 || total == nil || *total != 8 {
		t.Fatalf("usage = %v/%v", prompt, total)
	}
}

func TestUsageTrackerRealtimeMessage(t *testing.T) {
	var u usageTracker
	u.ParseMessage([]byte(`{"type":"response.done","response":{"usage":{"input_tokens":20,"output_tokens":5}}}`))
	prompt, total := u.Usage()
	if prompt == nil || *prompt != 20 || total == nil || *total != 25 {
		t.Fatalf("realtime usage = %v/%v", prompt, total)
	}
}

func TestResourceFromPath(t *testing.T) {
	cases := []struct {
		method, path, want string
	}{
		{http.MethodGet, "/v1beta/files/abc", "files/abc"},
		{http.MethodDelete, "/v1beta/files/abc", "files/abc"},
		{http.MethodPost, "/upload/v1beta/files", ""},
		{http.MethodGet, "/v1beta/cachedContents/c1", "cachedContents/c1"},
		{http.MethodPatch, "/v1beta/cachedContents/c1", "cachedContents/c1"},
		{http.MethodDelete, "/v1beta/batches/b1", "batches/b1"},
		{http.MethodGet, "/v1beta/batches/b1", "batches/b1"},
		{http.MethodGet, "/v1beta/tunedModels/t1", "tunedModels/t1"},
		{http.MethodPost, "/v1beta/cachedContents", ""},
		{http.MethodGet, "/v1beta/models/gemini-2.5-pro", ""},
	}
	for _, c := range cases {
		if got := resourceFromPath(c.method, c.path); got != c.want {
			t.Errorf("resourceFromPath(%s %s) = %q, want %q", c.method, c.path, got, c.want)
		}
	}
}

func TestCreatedResourceName(t *testing.T) {
	cases := []struct {
		body string
		want string
	}{
		{`{"file":{"name":"files/abc"}}`, "files/abc"},
		{`{"name":"cachedContents/c1"}`, "cachedContents/c1"},
		{`{"name":"batches/b1"}`, "batches/b1"},
		{`{"name":"tunedModels/t1"}`, "tunedModels/t1"},
		{`{"name":"models/gemini"}`, ""},
		{`{"name":""}`, ""},
		{`not json`, ""},
	}
	for _, c := range cases {
		cap := newCaptureBuffer(captureLimit)
		_, _ = cap.Write([]byte(c.body))
		if got := createdResourceName(cap); got != c.want {
			t.Errorf("createdResourceName(%s) = %q, want %q", c.body, got, c.want)
		}
	}
	if got := createdResourceName(nil); got != "" {
		t.Errorf("createdResourceName(nil) = %q", got)
	}
}

func TestProxyStreamsUsageFromSSE(t *testing.T) {
	upstreamID := uuid.New()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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
	})
	keys := &fakeKeys{keys: []domain.Key{{ID: upstreamID, APIKey: "upstream-1"}}}
	env := newTestEnv(t, upstream, keys)

	resp := doRequest(t, http.MethodPost,
		env.proxyURL+"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse",
		`{"contents":[]}`, map[string]string{"x-goog-api-key": testClientKey})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, readBody(t, resp))
	}
	body := readBody(t, resp)
	if !strings.Contains(body, "usageMetadata") {
		t.Fatalf("stream body was altered: %q", body)
	}
	entries := env.audit.wait(t, 1)
	e := entries[0]
	if e.PromptTokens == nil || *e.PromptTokens != 21 || e.TotalTokens == nil || *e.TotalTokens != 42 {
		t.Fatalf("audit tokens = %v/%v, want 21/42", e.PromptTokens, e.TotalTokens)
	}
}

func TestProxyStickyCachedContent(t *testing.T) {
	keyA, keyB := uuid.New(), uuid.New()
	var mu = make(chan string, 10)
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu <- r.Method + " " + r.URL.Path + " " + r.Header.Get("x-goog-api-key")
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/cachedContents") {
			io.WriteString(w, `{"name":"cachedContents/c1"}`)
			return
		}
		io.WriteString(w, `{"ok":true}`)
	})
	keys := &fakeKeys{keys: []domain.Key{
		{ID: keyA, APIKey: "key-A"},
		{ID: keyB, APIKey: "key-B"},
	}}
	env := newTestEnv(t, upstream, keys)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/v1beta/cachedContents",
		`{"model":"models/gemini-2.5-flash"}`, map[string]string{"x-goog-api-key": testClientKey})
	readBody(t, resp)
	first := <-mu
	if !strings.HasSuffix(first, "key-A") {
		t.Fatalf("create request used %q, want key-A", first)
	}
	// Sticky route must survive even though the pool now hands out key-B.
	resp = doRequest(t, http.MethodGet, env.proxyURL+"/v1beta/cachedContents/c1", "",
		map[string]string{"x-goog-api-key": testClientKey})
	readBody(t, resp)
	second := <-mu
	if !strings.HasSuffix(second, "key-A") {
		t.Fatalf("follow-up request used %q, want sticky key-A", second)
	}
}

type fakeQuotas struct {
	limits    domain.ClientKeyLimits
	unlimited bool
	reason    string
	err       error
	calls     int
}

func (f *fakeQuotas) CheckQuota(_ context.Context, _ uuid.UUID) (domain.QuotaDecision, error) {
	f.calls++
	return domain.QuotaDecision{Limits: f.limits, Unlimited: f.unlimited, Reason: f.reason}, f.err
}

func newQuotaTestEnv(t *testing.T, quotas *fakeQuotas, upstream http.Handler) *testEnv {
	t.Helper()
	upstreamSrv := httptest.NewServer(upstream)
	t.Cleanup(upstreamSrv.Close)
	provider := domain.Provider{ID: uuid.New(), Name: "gemini", Kind: domain.ProviderGemini, BaseURL: upstreamSrv.URL, Enabled: true}
	keys := &fakeKeys{keys: []domain.Key{{ID: uuid.New(), APIKey: "upstream-1"}}}
	audit := &fakeAudit{}
	env := &testEnv{keys: keys, audit: audit, keyID: uuid.New(), userID: uuid.New(), provider: provider}
	auth := &fakeAuth{identities: map[string]domain.ClientIdentity{
		hex.EncodeToString(authkey.Hash(testClientKey)): {KeyID: env.keyID, UserID: env.userID},
	}}
	p, err := New(Deps{
		Auth:             auth,
		Keys:             keys,
		Router:           &fakeRouter{provider: provider, ok: true},
		Audit:            audit,
		Quotas:           quotas,
		MaxAttempts:      3,
		MaxBodyBytes:     1 << 20,
		SpoolMemoryBytes: 1 << 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	env.proxyURL = srv.URL
	return env
}

func TestProxyQuotaExceeded(t *testing.T) {
	upstreamCalled := false
	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalled = true
		io.WriteString(w, `{}`)
	})
	quotas := &fakeQuotas{reason: "daily token limit exceeded"}
	env := newQuotaTestEnv(t, quotas, upstream)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/v1beta/models/gemini-2.5-pro:generateContent",
		`{}`, map[string]string{"x-goog-api-key": testClientKey})
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusTooManyRequests || !strings.Contains(body, "daily token limit exceeded") {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
	}
	if upstreamCalled {
		t.Fatal("quota-rejected request must not reach the upstream")
	}
	entries := env.audit.wait(t, 1)
	if entries[0].StatusCode != http.StatusTooManyRequests || entries[0].ClientKeyID == nil {
		t.Fatalf("audit entry = %+v", entries[0])
	}
}

func TestProxyQuotaLookupErrorFailsClosed(t *testing.T) {
	upstream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{}`)
	})
	quotas := &fakeQuotas{err: errors.New("db down")}
	env := newQuotaTestEnv(t, quotas, upstream)

	resp := doRequest(t, http.MethodPost, env.proxyURL+"/v1beta/models/gemini-2.5-pro:generateContent",
		`{}`, map[string]string{"x-goog-api-key": testClientKey})
	readBody(t, resp)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 when the quota lookup fails", resp.StatusCode)
	}
	if quotas.calls != 1 {
		t.Fatalf("quota calls = %d", quotas.calls)
	}
}
