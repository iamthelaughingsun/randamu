package proxy

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"randamu/internal/domain"
	"randamu/internal/httpapi"
	"randamu/internal/pool"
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
// the provider. Upstream rejections are retried with another key before the
// client connection is hijacked; once upgraded, frames are relayed as-is.
func (p *Proxy) serveWebSocket(w http.ResponseWriter, r *http.Request, identity domain.ClientIdentity,
	requestID string, start time.Time, provider domain.Provider, upstreamPath, model string) {

	exclude := make([]uuid.UUID, 0, p.maxAttempts)
	attempts := 0
	var lastErr error
	var lastFailure *attemptFailure

	for attempts < p.maxAttempts {
		route, ok := p.pickKey(r.Context(), provider, "", attempts == 0, exclude)
		if !ok {
			if lastErr == nil {
				lastErr = pool.ErrNoKeys
			}
			break
		}
		attempts++

		upstreamConn, upstreamReader, resp, err := p.dialWebSocketUpstream(r, route, upstreamPath)
		if err != nil {
			lastErr = err
			exclude = append(exclude, route.Key.ID)
			p.log.Warn("websocket upstream dial failed",
				"request_id", requestID, "path", upstreamPath, "error", err)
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
			p.keys.ReportSuccess(r.Context(), route.Key.ID)
			p.audit.Record(domain.AuditEntry{
				RequestID:      requestID,
				ClientKeyID:    &identity.KeyID,
				UpstreamKeyID:  &route.Key.ID,
				ProviderID:     &route.Provider.ID,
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
		p.keys.ReportFailure(r.Context(), route.Key.ID, resp.StatusCode, retryAfter, truncate(string(peek), 512))
		lastFailure = &attemptFailure{
			status:     resp.StatusCode,
			retryAfter: retryAfter,
			message:    truncate(string(peek), 512),
		}
		exclude = append(exclude, route.Key.ID)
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
		ProviderID:     &provider.ID,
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

// dialWebSocketUpstream performs the WebSocket handshake against the provider
// with the given upstream key. On a 101 response the returned reader may
// already contain frame bytes that arrived together with the headers.
func (p *Proxy) dialWebSocketUpstream(r *http.Request, route domain.Route, upstreamPath string) (net.Conn, *bufio.Reader, *http.Response, error) {
	base, err := url.Parse(route.Provider.BaseURL)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parse provider URL: %w", err)
	}
	secure := base.Scheme == "https" || base.Scheme == "wss"
	port := base.Port()
	if port == "" {
		if secure {
			port = "443"
		} else {
			port = "80"
		}
	}
	address := net.JoinHostPort(base.Hostname(), port)

	dialer := &net.Dialer{Timeout: wsHandshakeTimeout}
	var conn net.Conn
	if secure {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, &tls.Config{
			ServerName: base.Hostname(),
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
	query.Del("key")
	query.Del("api_key")
	if route.Provider.Kind == domain.ProviderGemini {
		query.Set("key", route.Key.APIKey)
	}

	path := upstreamPath
	if path == "" {
		path = "/"
	}
	path = strings.TrimRight(route.Provider.PathPrefix, "/") + path

	var handshake strings.Builder
	fmt.Fprintf(&handshake, "GET %s?%s HTTP/1.1\r\n", path, query.Encode())
	fmt.Fprintf(&handshake, "Host: %s\r\n", base.Host)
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
	switch route.Provider.Kind {
	case domain.ProviderOpenAI:
		fmt.Fprintf(&handshake, "Authorization: Bearer %s\r\n", route.Key.APIKey)
	default:
		fmt.Fprintf(&handshake, "x-goog-api-key: %s\r\n", route.Key.APIKey)
	}
	handshake.WriteString("\r\n")

	if _, err := io.WriteString(conn, handshake.String()); err != nil {
		return fail(fmt.Errorf("write handshake: %w", err))
	}

	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, r)
	if err != nil {
		return fail(fmt.Errorf("read handshake response: %w", err))
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, reader, resp, nil
}

// finishWebSocket relays bytes in both directions until either side closes.
func finishWebSocket(client net.Conn, clientRW *bufio.ReadWriter, upstream net.Conn, upstreamReader *bufio.Reader, resp *http.Response) {
	defer client.Close()
	defer upstream.Close()
	defer resp.Body.Close()

	// Anything buffered by the client reader must be sent before relaying.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(upstream, clientRW.Reader)
		_ = upstream.SetReadDeadline(time.Now().Add(wsCloseGrace))
	}()
	_, _ = io.Copy(client, upstreamReader)
	_ = client.SetReadDeadline(time.Now().Add(wsCloseGrace))
	<-done
}
