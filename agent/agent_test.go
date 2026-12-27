package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testUID   = "00000000-0000-0000-0000-000000000001"
	testOther = "00000000-0000-0000-0000-000000000002"
	testCID   = "1530ee0b-13de-4e8c-a345-7c5aa389ed2c"
	testKey   = "local-test-key"
)

type fakeLLM struct {
	mu       sync.Mutex
	requests []map[string]any
	replies  []string
	handler  func(w http.ResponseWriter, r *http.Request)
	paths    []string
	models   []string
}

func (f *fakeLLM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	f.requests = append(f.requests, body)
	f.paths = append(f.paths, r.URL.Path)
	if m, ok := body["model"].(string); ok {
		f.models = append(f.models, m)
	}
	custom := f.handler
	var reply string
	if custom == nil && len(f.replies) > 0 {
		reply = f.replies[0]
		f.replies = f.replies[1:]
	}
	f.mu.Unlock()
	if custom != nil {
		custom(w, r)
		return
	}
	if reply == "" {
		http.Error(w, "no scripted reply", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, reply)
}

func okReply(text string) string {
	data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": text}}}})
	return string(data)
}

type testEnv struct {
	t     *testing.T
	srv   *Server
	http  *httptest.Server
	llm   *fakeLLM
	data  string
	logs  *bytes.Buffer
	close func()
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	llm := &fakeLLM{}
	llmSrv := httptest.NewServer(llm)
	data := t.TempDir()
	cfg := Config{
		Addr:           "127.0.0.1:0",
		DataDir:        data,
		SandboxURL:     "http://127.0.0.1:1",
		LLMBase:        llmSrv.URL + "/v1beta/openai",
		LLMKey:         testKey,
		LLMModel:       "gemini-3.5-flash-lite",
		RequestTimeout: 5 * time.Second,
	}
	var logs bytes.Buffer
	srv := NewServer(cfg, slog.New(slog.NewTextHandler(&logs, nil)))
	hs := httptest.NewServer(srv.Handler())
	env := &testEnv{t: t, srv: srv, http: hs, llm: llm, data: data, logs: &logs}
	env.close = func() { hs.Close(); llmSrv.Close() }
	return env
}

func (e *testEnv) do(method, path, uid string, body any, auth string) *http.Response {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, e.http.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	if uid != "" {
		req.Header.Set("X-User-ID", uid)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func (e *testEnv) decode(resp *http.Response) map[string]any {
	e.t.Helper()
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out
}

func TestInternalSettingsRequireGatewayAndPersist(t *testing.T) {
	env := newEnv(t)
	defer env.close()
	resp := env.do("GET", "/internal/settings", "", nil, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("settings without auth: %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = env.do("PUT", "/internal/settings", testUID, map[string]any{"provider": "https://example.com"}, "Bearer "+testKey)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid provider must be 422, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = env.do("PUT", "/internal/settings", testUID, map[string]any{"provider": "groq", "model": "test/model", "temperature": 0.4, "sandbox": false}, "Bearer "+testKey)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid settings: %d", resp.StatusCode)
	}
	resp.Body.Close()
	raw, _ := os.ReadFile(filepath.Join(env.data, "settings.json"))
	if strings.Contains(string(raw), testKey) {
		t.Fatal("settings.json must not contain the gateway key")
	}
	if got := llmBaseFor(env.srv.cfg.LLMBase, "groq"); !strings.HasSuffix(got, "/openai/groq") {
		t.Fatalf("provider base = %s", got)
	}
	if got := llmBaseFor(env.srv.cfg.LLMBase, "gemini"); !strings.HasSuffix(got, "/v1beta/openai") {
		t.Fatalf("gemini base = %s", got)
	}
	if got := env.srv.settings.Get(); got.Model != "test/model" || got.Temperature != 0.4 || got.Sandbox {
		t.Fatalf("settings not applied: %+v", got)
	}
	// New server instance loads persisted settings.
	restarted := NewServer(env.srv.cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if restarted.settings.Get().Model != "test/model" {
		t.Fatal("settings must survive restart")
	}
	// Unknown fields are rejected.
	resp = env.do("PUT", "/internal/settings", testUID, map[string]any{"model": "ok", "evil": true}, "Bearer "+testKey)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field must be 422, got %d", resp.StatusCode)
	}
	resp.Body.Close()
	// max_tokens must fit context.
	resp = env.do("PUT", "/internal/settings", testUID, map[string]any{"max_tokens": 5000, "context_window": 1024}, "Bearer "+testKey)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("max_tokens/context mismatch must be 422, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestChatSuccessAndProviderAttribution(t *testing.T) {
	env := newEnv(t)
	defer env.close()
	env.llm.replies = []string{okReply("hello")}
	resp := env.do("POST", "/agent/v1/chat", testUID, map[string]any{"message": "hello"}, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("chat status %d", resp.StatusCode)
	}
	body := env.decode(resp)
	if body["reply"] != "hello" {
		t.Fatalf("reply = %v", body["reply"])
	}
	if tools, ok := body["tools_used"].([]any); !ok || len(tools) != 0 {
		t.Fatalf("tools_used = %v", body["tools_used"])
	}
	req := env.llm.requests[0]
	if req["model"] != "gemini-3.5-flash-lite" {
		t.Fatalf("model = %v", req["model"])
	}
	if _, has := req["stream"]; !has || req["stream"] != false {
		t.Fatal("request must be non-streaming")
	}
	msgs := req["messages"].([]any)
	if len(msgs) < 2 || msgs[0].(map[string]any)["role"] != "system" {
		t.Fatalf("messages = %v", msgs)
	}
}

func TestChatErrorHidesProviderDetails(t *testing.T) {
	env := newEnv(t)
	defer env.close()
	env.llm.handler = func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "provider secret detail", http.StatusInternalServerError)
	}
	resp := env.do("POST", "/agent/v1/chat", testUID, map[string]any{"message": "hello"}, "")
	body := env.decode(resp)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if strings.Contains(env.logs.String(), "provider secret detail") || strings.Contains(body["detail"].(string), "provider secret detail") {
		t.Fatal("provider details leaked")
	}
	if body["detail"] == "" {
		t.Fatal("error must have a detail")
	}
	// Failed turn is not saved.
	resp = env.do("GET", "/agent/v1/conversations", testUID, nil, "")
	defer resp.Body.Close()
	var list struct {
		Conversations []any `json:"conversations"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&list)
	if len(list.Conversations) != 0 {
		t.Fatalf("failed turn saved: %+v", list)
	}
}

func TestToolLoopAndSandboxFiles(t *testing.T) {
	env := newEnv(t)
	defer env.close()
	var gotExec map[string]any
	sandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/exec" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotExec)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"exit_code": 0, "stdout": "ok", "stderr": "", "timed_out": false, "duration_ms": 5,
			"files": []any{map[string]any{"name": "report.txt", "content_b64": "aGk="}},
		})
	}))
	defer sandbox.Close()
	env.srv.sandbox = newSandboxClient(sandbox.URL)

	toolCall := `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","extra_content":{"google":{"thought_signature":"sig123"}},"function":{"name":"sandbox_exec","arguments":"{\"command\":\"make report\"}"}}]}}]}`
	env.llm.replies = []string{toolCall, okReply("done")}
	resp := env.do("POST", "/agent/v1/chat", testUID, map[string]any{"message": "make a report"}, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, env.logs.String())
	}
	body := env.decode(resp)
	if body["reply"] != "done" {
		t.Fatalf("reply = %v", body["reply"])
	}
	tools := body["tools_used"].([]any)
	if len(tools) != 1 || tools[0] != "sandbox_exec" {
		t.Fatalf("tools_used = %v", tools)
	}
	if gotExec["command"] != "make report" {
		t.Fatalf("sandbox command = %v", gotExec["command"])
	}
	ws := filepath.Join(env.data, "users", testUID, "workspace")
	got, err := os.ReadFile(filepath.Join(ws, "report.txt"))
	if err != nil || string(got) != "hi" {
		t.Fatalf("sandbox file not saved: %q err=%v", got, err)
	}
	// The second LLM request must contain the assistant tool call and tool result.
	second := env.llm.requests[1]["messages"].([]any)
	foundTool, foundSignature := false, false
	for _, m := range second {
		mm := m.(map[string]any)
		if mm["role"] == "tool" && mm["tool_call_id"] == "call_1" && strings.Contains(mm["content"].(string), "report.txt") {
			foundTool = true
		}
		if mm["role"] == "assistant" {
			if calls, ok := mm["tool_calls"].([]any); ok && len(calls) == 1 {
				extra := calls[0].(map[string]any)["extra_content"].(map[string]any)
				if extra["google"].(map[string]any)["thought_signature"] == "sig123" {
					foundSignature = true
				}
			}
		}
	}
	if !foundTool {
		t.Fatalf("tool result missing from second request: %v", second)
	}
	if !foundSignature {
		t.Fatalf("thought_signature must be echoed back: %v", second)
	}
}

func TestHistoryPersistenceOrderAndResetScope(t *testing.T) {
	env := newEnv(t)
	defer env.close()
	message := "Первый\n  вопрос " + strings.Repeat("а", 70)
	env.llm.replies = []string{okReply("один"), okReply("два"), okReply("три")}
	for _, turn := range []struct{ cid, text string }{{"main", message}, {testCID, "второй"}, {"main", "ещё"}} {
		resp := env.do("POST", "/agent/v1/chat", testUID, map[string]any{"message": turn.text, "conversation_id": turn.cid}, "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("chat %q status %d", turn.text, resp.StatusCode)
		}
		resp.Body.Close()
	}
	resp := env.do("GET", "/agent/v1/conversations", testUID, nil, "")
	var list struct {
		Model         string `json:"model"`
		Conversations []struct {
			ID        string  `json:"id"`
			Title     string  `json:"title"`
			UpdatedAt float64 `json:"updated_at"`
		} `json:"conversations"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if list.Model != "gemini-3.5-flash-lite" {
		t.Fatalf("model = %s", list.Model)
	}
	if len(list.Conversations) != 2 || list.Conversations[0].ID != "main" || list.Conversations[1].ID != testCID {
		t.Fatalf("conversations = %+v", list.Conversations)
	}
	wantTitle := string([]rune(strings.Join(strings.Fields(message), " "))[:64]) + "…"
	if list.Conversations[0].Title != wantTitle {
		t.Fatalf("title = %q, want %q", list.Conversations[0].Title, wantTitle)
	}

	// History survives a restart.
	restarted := NewServer(env.srv.cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	hs := httptest.NewServer(restarted.Handler())
	defer hs.Close()
	req, _ := http.NewRequest("GET", hs.URL+"/agent/v1/conversations/main", nil)
	req.Header.Set("X-User-ID", testUID)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var detail struct {
		Messages []historyMessage `json:"messages"`
	}
	_ = json.NewDecoder(r.Body).Decode(&detail)
	r.Body.Close()
	if len(detail.Messages) != 4 || detail.Messages[0].Text != message || detail.Messages[3].Text != "три" {
		t.Fatalf("messages = %+v", detail.Messages)
	}

	// Isolation between users.
	resp = env.do("GET", "/agent/v1/conversations", testOther, nil, "")
	var otherList struct {
		Conversations []any `json:"conversations"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&otherList)
	resp.Body.Close()
	if len(otherList.Conversations) != 0 {
		t.Fatalf("other user sees conversations: %+v", otherList)
	}
	// Other user same conversation id stays independent.
	env.llm.replies = []string{okReply("other")}
	resp = env.do("POST", "/agent/v1/chat", testOther, map[string]any{"message": "other", "conversation_id": testCID}, "")
	resp.Body.Close()

	// Reset only testCID of testUID.
	resp = env.do("POST", "/agent/v1/reset", testUID, map[string]any{"conversation_id": testCID}, "")
	if body := env.decode(resp); body["ok"] != true {
		t.Fatalf("reset body = %v", body)
	}
	resp = env.do("GET", "/agent/v1/conversations", testUID, nil, "")
	var after struct {
		Conversations []struct{ ID string } `json:"conversations"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&after)
	resp.Body.Close()
	if len(after.Conversations) != 1 || after.Conversations[0].ID != "main" {
		t.Fatalf("after reset = %+v", after)
	}
	resp = env.do("GET", "/agent/v1/conversations/"+testCID, testOther, nil, "")
	var otherDetail struct {
		Messages []historyMessage `json:"messages"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&otherDetail)
	resp.Body.Close()
	if len(otherDetail.Messages) != 2 || otherDetail.Messages[0].Text != "other" {
		t.Fatalf("other user's history damaged: %+v", otherDetail)
	}
}

func TestAgentStatsDoNotExposeContents(t *testing.T) {
	env := newEnv(t)
	defer env.close()
	env.llm.replies = []string{okReply("private")}
	resp := env.do("POST", "/agent/v1/chat", testUID, map[string]any{"message": "personal"}, "")
	resp.Body.Close()
	ws, err := env.srv.workspace(testUID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "secret.txt"), []byte("private"), 0o644); err != nil {
		t.Fatal(err)
	}
	url := "/internal/users/" + testUID
	resp = env.do("GET", url, "", nil, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("stats without auth: %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = env.do("GET", url, "", nil, "Bearer "+testKey)
	body := env.decode(resp)
	if body["files"] != float64(1) || body["bytes"] != float64(7) || body["conversations"] != float64(1) || body["turns"] != float64(1) {
		t.Fatalf("stats = %v", body)
	}
}

func TestFilesHideInternalPaths(t *testing.T) {
	env := newEnv(t)
	defer env.close()
	ws, err := env.srv.workspace(testUID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "sessions", "private.jsonl"), []byte("private tool output"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "open.txt"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp := env.do("GET", "/agent/v1/files/sessions/private.jsonl", testUID, nil, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("internal file download status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = env.do("GET", "/agent/v1/files", testUID, nil, "")
	var files []fileEntry
	_ = json.NewDecoder(resp.Body).Decode(&files)
	resp.Body.Close()
	if len(files) != 1 || files[0].Path != "open.txt" {
		t.Fatalf("files = %+v", files)
	}
	resp = env.do("GET", "/agent/v1/files/open.txt", testUID, nil, "")
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(data) != "content" {
		t.Fatalf("download status=%d data=%q", resp.StatusCode, data)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Fatalf("content-disposition = %q", cd)
	}
	// Symlinks are never served.
	if err := os.Symlink(filepath.Join(ws, "open.txt"), filepath.Join(ws, "link.txt")); err == nil {
		resp = env.do("GET", "/agent/v1/files/link.txt", testUID, nil, "")
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("symlink download status = %d", resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestInvalidIdentityAndConversationRejected(t *testing.T) {
	env := newEnv(t)
	defer env.close()
	for _, url := range []string{"/agent/v1/conversations", "/agent/v1/conversations/main", "/agent/v1/files"} {
		resp := env.do("GET", url, "not-a-user", nil, "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s invalid identity status = %d", url, resp.StatusCode)
		}
		resp.Body.Close()
	}
	for _, action := range []string{"chat", "reset"} {
		resp := env.do("POST", "/agent/v1/"+action, testUID, map[string]any{"message": "hello", "conversation_id": "other:session"}, "")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("%s invalid conversation status = %d", action, resp.StatusCode)
		}
		resp.Body.Close()
	}
	for _, msg := range []any{"", "   ", strings.Repeat("x", 8001)} {
		resp := env.do("POST", "/agent/v1/chat", testUID, map[string]any{"message": msg}, "")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("invalid message status = %d", resp.StatusCode)
		}
		resp.Body.Close()
	}
	if len(env.llm.requests) != 0 {
		t.Fatal("invalid requests must not reach the LLM")
	}
}

func TestDisconnectCancelsRunAndReleasesLock(t *testing.T) {
	env := newEnv(t)
	defer env.close()
	started := make(chan struct{})
	cancelled := make(chan struct{})
	var once sync.Once
	env.llm.handler = func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(env.llm.paths) == 0 {
			http.Error(w, "bad", http.StatusInternalServerError)
			return
		}
		// First call blocks until its context is cancelled; later calls answer.
		once.Do(func() {
			close(started)
			<-r.Context().Done()
			close(cancelled)
		})
		if r.Context().Err() != nil {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, okReply("after"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	data, _ := json.Marshal(map[string]any{"message": "hello"})
	req, _ := http.NewRequestWithContext(ctx, "POST", env.http.URL+"/agent/v1/chat", bytes.NewReader(data))
	req.Header.Set("X-User-ID", testUID)
	req.Header.Set("Content-Type", "application/json")
	done := make(chan struct{})
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("agent run never started")
	}
	cancel()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("LLM request was not cancelled on disconnect")
	}
	<-done
	// Lock must be released and the cancelled turn not saved.
	env.llm.handler = nil
	env.llm.replies = []string{okReply("second")}
	resp := env.do("POST", "/agent/v1/chat", testUID, map[string]any{"message": "again"}, "")
	body := env.decode(resp)
	if resp.StatusCode != http.StatusOK || body["reply"] != "second" {
		t.Fatalf("follow-up chat failed: %d %v", resp.StatusCode, body)
	}
	resp = env.do("GET", "/agent/v1/conversations/main", testUID, nil, "")
	var detail struct {
		Messages []historyMessage `json:"messages"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&detail)
	resp.Body.Close()
	if len(detail.Messages) != 2 || detail.Messages[0].Text != "again" {
		t.Fatalf("cancelled turn leaked into history: %+v", detail.Messages)
	}
}

func TestWorkspacePathSafety(t *testing.T) {
	if _, err := safeRel("../etc/passwd"); err == nil {
		t.Fatal("traversal must be rejected")
	}
	if got, err := safeRel("/foo//./bar.txt"); err != nil || got != "foo/bar.txt" {
		t.Fatalf("safeRel = %q err=%v", got, err)
	}
	ws := t.TempDir()
	if _, err := secureJoin(ws, "../escape"); err == nil {
		t.Fatal("secureJoin must reject escape")
	}
	if err := writeWorkspaceFile(ws, "AGENTS.md", []byte("x")); err == nil {
		t.Fatal("internal file write must be rejected")
	}
	if err := writeWorkspaceFile(ws, "notes/a.md", []byte("ok")); err != nil {
		t.Fatalf("workspace write failed: %v", err)
	}
	data, err := readWorkspaceFile(ws, "notes/a.md", maxReadBytes)
	if err != nil || string(data) != "ok" {
		t.Fatalf("workspace read = %q err=%v", data, err)
	}
	if _, err := readWorkspaceFile(ws, "AGENTS.md", maxReadBytes); err == nil {
		t.Fatal("internal file read must be hidden")
	}
}
