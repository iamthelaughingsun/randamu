package proxy

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"randomu/internal/domain"
	"randomu/internal/httpapi"
	"randomu/internal/pool"
)

const (
	// wsHandshakeTimeout bounds dialing the upstream and completing the
	// WebSocket handshake.
	wsHandshakeTimeout = 30 * time.Second
	// wsCloseGrace lets the remaining direction drain after one side is done.
	wsCloseGrace = 30 * time.Second
)

// isWebSocketUpgrade reports whether the request asks for an HTTP Upgrade to
// WebSocket, as used by the Gemini Live API.
func isWebSocketUpgrade(r *http.Request) bool {
	return headerHasToken(r.Header, "Connection", "upgrade") &&
		strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket")
}

func headerHasToken(h http.Header, name, token string) bool {
	for _, value := range h.Values(name) {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// serveWebSocket picks an upstream key and establishes a WebSocket tunnel to
// the Gemini Live API. Upstream rejections are retried with another key before
// the client connection is hijacked; once upgraded, frames are relayed as-is.
func (p *Proxy) serveWebSocket(w http.ResponseWriter, r *http.Request, identity domain.ClientIdentity,
	source keySource, requestID string, start time.Time, model string) {

	exclude := make([]uuid.UUID, 0, p.maxAttempts)
	attempts := 0
	var lastErr error
	var lastFailure *attemptFailure

	for attempts < p.maxAttempts {
		key, ok := p.pickKey(r.Context(), "", attempts == 0, exclude)
		if !ok {
			if lastErr == nil {
				lastErr = pool.ErrNoKeys
			}
			break
		}
		attempts++

		upstreamConn, upstreamReader, resp, err := p.dialWebSocketUpstream(r, key, source)
		if err != nil {
			lastErr = err
			exclude = append(exclude, key.ID)
			p.log.Warn("websocket upstream dial failed",
				"request_id", requestID, "path", r.URL.Path, "error", err)
			continue
		}

		if resp.StatusCode == http.StatusSwitchingProtocols {
			clientConn, clientRW, err := http.NewResponseController(w).Hijack()
			if err != nil {
				_ = upstreamConn.Close()
				p.log.Error("hijack client connection", "request_id", requestID, "error", err)
				httpapi.WriteError(w, http.StatusNotImplemented,
					"websocket upgrade is not supported on this connection")
				return
			}
			p.keys.ReportSuccess(r.Context(), key.ID)
			p.audit.Record(domain.AuditEntry{
				RequestID:      requestID,
				ClientKeyID:    &identity.KeyID,
				GeminiKeyID:    &key.ID,
				Method:         r.Method,
				Path:           r.URL.Path,
				Model:          model,
				StatusCode:     http.StatusSwitchingProtocols,
				UpstreamStatus: http.StatusSwitchingProtocols,
				Attempts:       attempts,
				LatencyMS:      int(p.now().Sub(start).Milliseconds()),
				CreatedAt:      p.now(),
			})
			finishWebSocket(clientConn, clientRW, upstreamConn, upstreamReader, resp)
			return
		}

		peek, _ := io.ReadAll(io.LimitReader(resp.Body, peekLimit))
		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), peek, p.now())
		p.keys.ReportFailure(r.Context(), key.ID, resp.StatusCode, retryAfter, truncate(string(peek), 512))
		lastFailure = &attemptFailure{
			status:     resp.StatusCode,
			retryAfter: retryAfter,
			message:    truncate(string(peek), 512),
		}
		exclude = append(exclude, key.ID)
		_ = resp.Body.Close()
		_ = upstreamConn.Close()
		p.log.Warn("websocket upstream rejected, retrying with another key",
			"request_id", requestID, "status", resp.StatusCode, "attempt", attempts)
	}

	status, message, retryAfter := p.failureResponse(lastErr, lastFailure)
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
	}
	p.audit.Record(domain.AuditEntry{
		RequestID:      requestID,
		ClientKeyID:    &identity.KeyID,
		Method:         r.Method,
		Path:           r.URL.Path,
		Model:          model,
		StatusCode:     status,
		UpstreamStatus: 0,
		Attempts:       attempts,
		LatencyMS:      int(p.now().Sub(start).Milliseconds()),
		Error:          p.failureErrorText(lastErr, lastFailure, message),
		CreatedAt:      p.now(),
	})
	httpapi.WriteError(w, status, message)
}

// dialWebSocketUpstream performs the WebSocket handshake against Gemini with
// the given upstream key. On a 101 response the returned reader may already
// contain frame bytes that arrived together with the response headers.
func (p *Proxy) dialWebSocketUpstream(r *http.Request, key domain.UpstreamKey, source keySource) (net.Conn, *bufio.Reader, *http.Response, error) {
	secure := p.upstream.Scheme == "https" || p.upstream.Scheme == "wss"
	port := p.upstream.Port()
	if port == "" {
		if secure {
			port = "443"
		} else {
			port = "80"
		}
	}
	address := net.JoinHostPort(p.upstream.Hostname(), port)

	dialer := &net.Dialer{Timeout: wsHandshakeTimeout}
	var (
		conn net.Conn
		err  error
	)
	if secure {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, &tls.Config{
			ServerName: p.upstream.Hostname(),
			MinVersion: tls.VersionTLS12,
		})
	} else {
		conn, err = dialer.Dial("tcp", address)
	}
	if err != nil {
		return nil, nil, nil, fmt.Errorf("dial upstream: %w", err)
	}
	fail := func(err error) (net.Conn, *bufio.Reader, *http.Response, error) {
		_ = conn.Close()
		return nil, nil, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(wsHandshakeTimeout))

	query := r.URL.Query()
	query.Set("key", key.APIKey)

	path := r.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	if base := strings.TrimRight(p.upstream.EscapedPath(), "/"); base != "" {
		path = base + path
	}

	var handshake strings.Builder
	fmt.Fprintf(&handshake, "GET %s?%s HTTP/1.1\r\n", path, query.Encode())
	fmt.Fprintf(&handshake, "Host: %s\r\n", p.upstream.Host)
	for name, values := range r.Header {
		switch {
		case strings.EqualFold(name, "Host"),
			strings.EqualFold(name, "x-goog-api-key"),
			strings.EqualFold(name, "Authorization"),
			strings.EqualFold(name, "Content-Length"),
			strings.EqualFold(name, "Proxy-Connection"):
			continue
		}
		for _, value := range values {
			fmt.Fprintf(&handshake, "%s: %s\r\n", name, value)
		}
	}
	fmt.Fprintf(&handshake, "x-goog-api-key: %s\r\n", key.APIKey)
	if source == keySourceAuthorization {
		fmt.Fprintf(&handshake, "Authorization: Bearer %s\r\n", key.APIKey)
	}
	handshake.WriteString("\r\n")

	if _, err := io.WriteString(conn, handshake.String()); err != nil {
		return fail(fmt.Errorf("write handshake: %w", err))
	}

	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		return fail(fmt.Errorf("read handshake response: %w", err))
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, reader, resp, nil
}

// finishWebSocket forwards the upstream 101 response to the (already
// hijacked) client connection and relays bytes in both directions.
func finishWebSocket(clientConn net.Conn, clientRW *bufio.ReadWriter, upstream net.Conn, upstreamReader *bufio.Reader, resp *http.Response) {
	_ = clientConn.SetDeadline(time.Time{})

	var head strings.Builder
	head.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	for name, values := range resp.Header {
		if strings.EqualFold(name, "Content-Length") || strings.EqualFold(name, "Transfer-Encoding") {
			continue
		}
		for _, value := range values {
			fmt.Fprintf(&head, "%s: %s\r\n", name, value)
		}
	}
	head.WriteString("\r\n")

	if _, err := io.WriteString(clientRW, head.String()); err != nil {
		_ = clientConn.Close()
		_ = upstream.Close()
		return
	}
	if err := clientRW.Flush(); err != nil {
		_ = clientConn.Close()
		_ = upstream.Close()
		return
	}

	tunnel(clientConn, clientRW.Reader, upstream, upstreamReader)
}

// tunnel copies bytes in both directions until both sides are done. When one
// direction finishes, the other gets a grace period before being closed.
func tunnel(client net.Conn, clientReader io.Reader, upstream net.Conn, upstreamReader io.Reader) {
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, clientReader)
		closeWrite(upstream)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, upstreamReader)
		closeWrite(client)
		done <- struct{}{}
	}()

	<-done
	timer := time.AfterFunc(wsCloseGrace, func() {
		_ = client.Close()
		_ = upstream.Close()
	})
	<-done
	timer.Stop()
	_ = client.Close()
	_ = upstream.Close()
}

func closeWrite(conn net.Conn) {
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}
