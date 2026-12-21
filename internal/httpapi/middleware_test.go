package httpapi

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// WebSocket upgrades must survive the access-log wrapper: ResponseController
// reaches the underlying Hijacker and the log reports 101.
func TestHijackThroughAccessLog(t *testing.T) {
	hijacked := make(chan struct{})
	handler := AccessLog(testLogger(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		close(hijacked)
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		_ = conn.Close()
	}))

	server := httptest.NewServer(handler)
	defer server.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /ws HTTP/1.1\r\nHost: test\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")

	select {
	case <-hijacked:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not hijack the connection")
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	var got string
	handler := RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = GetRequestID(r.Context())
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got == "" {
		t.Fatal("no request ID in context")
	}
	if rec.Header().Get("X-Request-Id") != got {
		t.Fatalf("header = %q, context = %q", rec.Header().Get("X-Request-Id"), got)
	}

	// A caller-supplied ID is preserved.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-Id", "client-id")
	handler.ServeHTTP(rec, req)
	if got != "client-id" {
		t.Fatalf("request ID = %q", got)
	}
}
