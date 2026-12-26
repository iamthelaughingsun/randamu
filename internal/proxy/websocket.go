package proxy

import (
	"bufio"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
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
	var details []domain.Attempt

	for attempts < p.maxAttempts {
		route, ok := p.pickKey(r.Context(), provider, "", attempts == 0, exclude)
		if !ok {
			if lastErr == nil {
				lastErr = pool.ErrNoKeys
			}
			break
		}
		attempts++

		sent := p.now()
		upstreamConn, upstreamReader, resp, err := p.dialWebSocketUpstream(r, route, upstreamPath)
		details = append(details, attempt(route.Key.ID, resp, p.now().Sub(sent)))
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
			// Server frames may carry usage metadata (Gemini Live sends
			// usageMetadata; OpenAI realtime sends usage in response.done),
			// so the frame stream is parsed while it is relayed.
			usage := &usageTracker{}
			finishWebSocket(clientConn, clientRW, upstreamConn, upstreamReader, resp, usage)
			promptTokens, totalTokens := usage.Usage()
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
				AttemptsDetail: details,
				Channel:        channelOf(r),
				LatencyMS:      int(p.now().Sub(start).Milliseconds()),
				PromptTokens:   promptTokens,
				TotalTokens:    totalTokens,
				CreatedAt:      p.now(),
			})
			return
		}

		peek, _ := io.ReadAll(io.LimitReader(resp.Body, peekLimit))
		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), peek, p.now())
		p.keys.ReportFailure(r.Context(), route.Key.ID, resp.StatusCode, retryAfter, http.StatusText(resp.StatusCode))
		lastFailure = &attemptFailure{
			status:     resp.StatusCode,
			retryAfter: retryAfter,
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
		AttemptsDetail: details,
		Channel:        channelOf(r),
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
// Server-to-client frames are parsed for usage metadata on the way through.
func finishWebSocket(client net.Conn, clientRW *bufio.ReadWriter, upstream net.Conn, upstreamReader *bufio.Reader, resp *http.Response, usage *usageTracker) {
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
	_ = relayWebSocketFrames(client, upstreamReader, usage)
	_ = client.SetReadDeadline(time.Now().Add(wsCloseGrace))
	<-done
}

// relayWebSocketFrames copies WebSocket frames from src to dst unchanged and
// extracts usage metadata from text frames. Server frames are unmasked per
// RFC 6455; masked frames are relayed without parsing.
func relayWebSocketFrames(dst net.Conn, src *bufio.Reader, usage *usageTracker) error {
	var msg []byte
	textMsg := false
	tooBig := false

	for {
		var hdr [2]byte
		if _, err := io.ReadFull(src, hdr[:]); err != nil {
			return err
		}
		fin := hdr[0]&0x80 != 0
		opcode := hdr[0] & 0x0f
		masked := hdr[1]&0x80 != 0
		length := int64(hdr[1] & 0x7f)
		header := append([]byte(nil), hdr[:]...)

		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(src, ext[:]); err != nil {
				return err
			}
			length = int64(binary.BigEndian.Uint16(ext[:]))
			header = append(header, ext[:]...)
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(src, ext[:]); err != nil {
				return err
			}
			u := binary.BigEndian.Uint64(ext[:])
			if u > math.MaxInt64 {
				return errors.New("websocket frame too large")
			}
			length = int64(u)
			header = append(header, ext[:]...)
		}
		if masked {
			var mask [4]byte
			if _, err := io.ReadFull(src, mask[:]); err != nil {
				return err
			}
			header = append(header, mask[:]...)
		}
		if _, err := dst.Write(header); err != nil {
			return err
		}

		control := opcode >= 0x8
		if opcode == 0x1 {
			textMsg = !control
			msg = msg[:0]
			tooBig = false
		}
		collect := !control && !masked && (opcode == 0x1 || (opcode == 0x0 && textMsg))

		buf := make([]byte, 32*1024)
		remaining := length
		for remaining > 0 {
			n := int64(len(buf))
			if remaining < n {
				n = remaining
			}
			if _, err := io.ReadFull(src, buf[:n]); err != nil {
				return err
			}
			chunk := buf[:n]
			if _, err := dst.Write(chunk); err != nil {
				return err
			}
			if collect && !tooBig {
				if len(msg)+len(chunk) > maxUsageLine {
					tooBig = true
					msg = msg[:0]
				} else {
					msg = append(msg, chunk...)
				}
			}
			remaining -= n
		}
		if fin {
			if collect && !tooBig && len(msg) > 0 {
				usage.ParseMessage(msg)
			}
			msg = msg[:0]
			textMsg = false
		}
	}
}
