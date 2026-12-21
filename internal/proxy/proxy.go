// Package proxy implements the Gemini API reverse proxy: client
// authentication, upstream key selection with retries and streaming.
package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"randomu/internal/authkey"
	"randomu/internal/domain"
	"randomu/internal/httpapi"
	"randomu/internal/pool"
)

const (
	peekLimit    = 64 << 10
	captureLimit = 1 << 20
)

// Authenticator resolves a hashed client key to its identity.
type Authenticator interface {
	Authenticate(ctx context.Context, keyHash []byte) (domain.ClientIdentity, error)
}

// KeyManager hands out upstream keys and records their health.
type KeyManager interface {
	Acquire(ctx context.Context, exclude []uuid.UUID) (domain.UpstreamKey, error)
	ReportSuccess(ctx context.Context, id uuid.UUID)
	ReportFailure(ctx context.Context, id uuid.UUID, status int, retryAfter time.Duration, message string)
	StickyKey(ctx context.Context, fileName string) (domain.UpstreamKey, bool)
	RememberFile(ctx context.Context, fileName string, keyID uuid.UUID)
	ForgetFile(ctx context.Context, fileName string)
}

// AuditRecorder persists request records without blocking the proxy.
type AuditRecorder interface {
	Record(entry domain.AuditEntry)
}

// Deps are the dependencies of a Proxy.
type Deps struct {
	Upstream         *url.URL
	HTTPClient       *http.Client
	Auth             Authenticator
	Keys             KeyManager
	Audit            AuditRecorder
	Log              *slog.Logger
	Limiter          *httpapi.Limiter
	MaxAttempts      int
	MaxBodyBytes     int64
	SpoolMemoryBytes int64
	Now              func() time.Time
}

// Proxy is the Gemini API reverse proxy handler.
type Proxy struct {
	upstream     *url.URL
	client       *http.Client
	auth         Authenticator
	keys         KeyManager
	audit        AuditRecorder
	log          *slog.Logger
	limiter      *httpapi.Limiter
	maxAttempts  int
	maxBodyBytes int64
	spoolMemory  int64
	now          func() time.Time
}

// New validates deps and returns a Proxy.
func New(deps Deps) (*Proxy, error) {
	if deps.Upstream == nil {
		return nil, errors.New("proxy: upstream URL is required")
	}
	if deps.Auth == nil || deps.Keys == nil || deps.Audit == nil {
		return nil, errors.New("proxy: auth, keys and audit are required")
	}
	p := &Proxy{
		upstream:     deps.Upstream,
		client:       deps.HTTPClient,
		auth:         deps.Auth,
		keys:         deps.Keys,
		audit:        deps.Audit,
		log:          deps.Log,
		limiter:      deps.Limiter,
		maxAttempts:  deps.MaxAttempts,
		maxBodyBytes: deps.MaxBodyBytes,
		spoolMemory:  deps.SpoolMemoryBytes,
		now:          deps.Now,
	}
	if p.client == nil {
		p.client = &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}
	}
	if p.log == nil {
		p.log = slog.Default()
	}
	if p.maxAttempts < 1 {
		p.maxAttempts = 3
	}
	if p.maxBodyBytes <= 0 {
		p.maxBodyBytes = 64 << 20
	}
	if p.spoolMemory < 0 {
		p.spoolMemory = 0
	}
	if p.spoolMemory > p.maxBodyBytes {
		p.spoolMemory = p.maxBodyBytes
	}
	if p.now == nil {
		p.now = time.Now
	}
	return p, nil
}

type keySource int

// attemptFailure remembers the last upstream error so it can be reported to
// the client when the pool runs out of keys.
type attemptFailure struct {
	status     int
	retryAfter time.Duration
	message    string
}

const (
	keySourceHeader keySource = iota
	keySourceAuthorization
	keySourceQuery
)

// extractClientKey pulls the randomu key from the same places Gemini accepts
// its own key.
func extractClientKey(r *http.Request) (string, keySource) {
	if v := strings.TrimSpace(r.Header.Get("x-goog-api-key")); v != "" {
		return v, keySourceHeader
	}
	if v := bearerToken(r.Header.Get("Authorization")); v != "" {
		return v, keySourceAuthorization
	}
	if v := strings.TrimSpace(r.URL.Query().Get("key")); v != "" {
		return v, keySourceQuery
	}
	return "", keySourceHeader
}

func bearerToken(header string) string {
	const prefix = "bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := p.now()
	requestID := httpapi.GetRequestID(r.Context())

	rawKey, source := extractClientKey(r)
	if rawKey == "" {
		httpapi.WriteError(w, http.StatusUnauthorized,
			"missing API key: use x-goog-api-key, Authorization: Bearer or the key query parameter")
		return
	}
	identity, err := p.auth.Authenticate(r.Context(), authkey.Hash(rawKey))
	if err != nil {
		p.log.Debug("client authentication failed", "request_id", requestID, "error", err)
		httpapi.WriteError(w, http.StatusUnauthorized, "invalid API key")
		return
	}
	if p.limiter != nil && !p.limiter.Allow(identity.KeyID) {
		httpapi.WriteError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	// WebSocket upgrades (Gemini Live API) are tunneled instead of proxied as
	// regular HTTP: after the handshake the bytes are opaque frames.
	if isWebSocketUpgrade(r) {
		p.serveWebSocket(w, r, identity, source, requestID, start, modelFromPath(r.URL.Path))
		return
	}

	spooled, err := Spool(r.Body, p.spoolMemory, p.maxBodyBytes)
	if err != nil {
		if errors.Is(err, ErrBodyTooLarge) {
			httpapi.WriteError(w, http.StatusRequestEntityTooLarge,
				fmt.Sprintf("request body exceeds %d bytes", p.maxBodyBytes))
			return
		}
		p.log.Warn("cannot read request body", "request_id", requestID, "error", err)
		httpapi.WriteError(w, http.StatusBadRequest, "cannot read request body")
		return
	}
	defer spooled.Cleanup()

	target := p.targetURL(r.URL)
	model := modelFromPath(r.URL.Path)
	fileName := fileResourceName(r.Method, r.URL.Path)

	exclude := make([]uuid.UUID, 0, p.maxAttempts)
	attempts := 0
	var lastErr error
	var lastFailure *attemptFailure

	for attempts < p.maxAttempts {
		key, ok := p.pickKey(r.Context(), fileName, attempts == 0, exclude)
		if !ok {
			if lastErr == nil {
				lastErr = pool.ErrNoKeys
			}
			break
		}
		attempts++

		body, err := spooled.Reader()
		if err != nil {
			lastErr = err
			break
		}
		req, err := http.NewRequestWithContext(r.Context(), r.Method, target, body)
		if err != nil {
			_ = body.Close()
			lastErr = err
			break
		}
		if spooled.Size() == 0 {
			req.Body = nil
		}
		req.ContentLength = spooled.Size()
		req.Header = forwardRequestHeaders(r.Header)
		// Never forward the client's own key upstream, in any header.
		if auth := req.Header.Get("Authorization"); bearerToken(auth) == rawKey {
			req.Header.Del("Authorization")
		}
		req.Header.Set("x-goog-api-key", key.APIKey)
		if source == keySourceAuthorization {
			req.Header.Set("Authorization", "Bearer "+key.APIKey)
		}

		resp, err := p.client.Do(req)
		if err != nil {
			lastErr = err
			exclude = append(exclude, key.ID)
			p.log.Warn("upstream request failed", "request_id", requestID, "path", r.URL.Path, "error", err)
			continue
		}
		// Only error responses are peeked: their bodies are small and finite,
		// unlike a successful SSE stream, which must never be buffered here.
		var peek []byte
		if resp.StatusCode >= 400 {
			peek, _ = io.ReadAll(io.LimitReader(resp.Body, peekLimit))
		}

		if isRetryableStatus(resp.StatusCode) && attempts < p.maxAttempts {
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), peek, p.now())
			p.keys.ReportFailure(r.Context(), key.ID, resp.StatusCode, retryAfter, truncate(string(peek), 512))
			lastFailure = &attemptFailure{
				status:     resp.StatusCode,
				retryAfter: retryAfter,
				message:    truncate(string(peek), 512),
			}
			exclude = append(exclude, key.ID)
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			p.log.Warn("upstream error, retrying with another key",
				"request_id", requestID, "status", resp.StatusCode, "attempt", attempts, "path", r.URL.Path)
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			p.keys.ReportSuccess(r.Context(), key.ID)
		} else if isRetryableStatus(resp.StatusCode) {
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), peek, p.now())
			p.keys.ReportFailure(r.Context(), key.ID, resp.StatusCode, retryAfter, truncate(string(peek), 512))
		}

		p.respond(w, r, resp, peek, key, identity, attempts, start, model, fileName)
		return
	}

	// No attempt produced a response.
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

// failureResponse maps the state of an exhausted attempt loop to the response
// returned to the client.
func (p *Proxy) failureResponse(lastErr error, lastFailure *attemptFailure) (status int, message string, retryAfter time.Duration) {
	status = http.StatusServiceUnavailable
	message = "no upstream keys available"
	if lastErr != nil && !errors.Is(lastErr, pool.ErrNoKeys) {
		status = http.StatusBadGateway
		message = "upstream request failed"
	}
	if lastFailure != nil && (lastErr == nil || errors.Is(lastErr, pool.ErrNoKeys)) {
		switch {
		case lastFailure.status == http.StatusTooManyRequests:
			status = http.StatusTooManyRequests
			message = "all upstream keys are rate limited, retry later"
			retryAfter = lastFailure.retryAfter
		case lastFailure.status >= 500:
			status = http.StatusBadGateway
			message = "upstream service unavailable"
		default:
			status = http.StatusServiceUnavailable
			message = "no healthy upstream keys available"
		}
	}
	return status, message, retryAfter
}

// failureErrorText picks the most useful error message for the audit log.
func (p *Proxy) failureErrorText(lastErr error, lastFailure *attemptFailure, fallback string) string {
	if lastFailure != nil && lastFailure.message != "" && (lastErr == nil || errors.Is(lastErr, pool.ErrNoKeys)) {
		return lastFailure.message
	}
	if lastErr != nil {
		return lastErr.Error()
	}
	return fallback
}

// pickKey prefers the sticky key of a Files API resource on the first attempt
// and falls back to the shared pool.
func (p *Proxy) pickKey(ctx context.Context, fileName string, first bool, exclude []uuid.UUID) (domain.UpstreamKey, bool) {
	if first && fileName != "" {
		if key, ok := p.keys.StickyKey(ctx, fileName); ok {
			return key, true
		}
	}
	key, err := p.keys.Acquire(ctx, exclude)
	if err != nil {
		return domain.UpstreamKey{}, false
	}
	return key, true
}

// respond forwards the upstream response to the client and records the audit
// entry once the body has been streamed.
func (p *Proxy) respond(w http.ResponseWriter, r *http.Request, resp *http.Response,
	peek []byte, key domain.UpstreamKey, identity domain.ClientIdentity,
	attempts int, start time.Time, model, fileName string) {

	defer resp.Body.Close()

	copyResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)

	contentType := resp.Header.Get("Content-Type")
	isUpload := r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/files")
	var capture *captureBuffer
	if resp.StatusCode >= 200 && resp.StatusCode < 300 &&
		(strings.Contains(contentType, "application/json") || fileName != "" || isUpload) {
		capture = newCaptureBuffer(captureLimit)
	}

	var src io.Reader = io.MultiReader(bytes.NewReader(peek), resp.Body)
	if capture != nil {
		src = io.TeeReader(src, capture)
	}
	_, copyErr := copyStream(w, src)

	ctx := r.Context()
	if copyErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if isUpload {
			if name := uploadedFileName(capture); name != "" {
				p.keys.RememberFile(ctx, name, key.ID)
			}
		}
		if r.Method == http.MethodDelete && fileName != "" {
			p.keys.ForgetFile(ctx, fileName)
		}
	}

	var promptTokens, totalTokens *int64
	if capture != nil {
		promptTokens, totalTokens = parseUsage(capture.Bytes())
	}

	errText := ""
	switch {
	case copyErr != nil:
		errText = copyErr.Error()
	case resp.StatusCode >= 400:
		errText = truncate(string(peek), 512)
	}

	clientKeyID := identity.KeyID
	p.audit.Record(domain.AuditEntry{
		RequestID:      httpapi.GetRequestID(ctx),
		ClientKeyID:    &clientKeyID,
		GeminiKeyID:    &key.ID,
		Method:         r.Method,
		Path:           r.URL.Path,
		Model:          model,
		StatusCode:     resp.StatusCode,
		UpstreamStatus: resp.StatusCode,
		Attempts:       attempts,
		LatencyMS:      int(p.now().Sub(start).Milliseconds()),
		PromptTokens:   promptTokens,
		TotalTokens:    totalTokens,
		Error:          errText,
		CreatedAt:      p.now(),
	})
}

// targetURL joins the upstream base with the incoming path and query,
// stripping the client key from the query string.
func (p *Proxy) targetURL(u *url.URL) string {
	base := strings.TrimRight(p.upstream.String(), "/")
	query := u.Query()
	query.Del("key")
	target := base + u.EscapedPath()
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	return target
}

func isRetryableStatus(status int) bool {
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden,
		status == http.StatusRequestTimeout, status == http.StatusTooManyRequests:
		return true
	case status >= 500:
		return true
	default:
		return false
	}
}

// parseRetryAfter understands both the Retry-After header and Google's
// retryDelay error detail.
func parseRetryAfter(header string, body []byte, now time.Time) time.Duration {
	if header = strings.TrimSpace(header); header != "" {
		if secs, err := strconv.Atoi(header); err == nil && secs >= 0 {
			return time.Duration(secs) * time.Second
		}
		if t, err := http.ParseTime(header); err == nil {
			if d := t.Sub(now); d > 0 {
				return d
			}
		}
	}
	var payload struct {
		Error struct {
			Details []struct {
				RetryDelay string `json:"retryDelay"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil {
		for _, detail := range payload.Error.Details {
			if detail.RetryDelay == "" {
				continue
			}
			if d, err := time.ParseDuration(detail.RetryDelay); err == nil && d > 0 {
				return d
			}
		}
	}
	return 0
}

var modelPathRe = regexp.MustCompile(`/models/([^/:]+)`)

func modelFromPath(path string) string {
	if m := modelPathRe.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	return ""
}

var filePathRe = regexp.MustCompile(`^/(?:upload/)?v1(?:alpha|beta)?/files/([^/:]+)$`)

// fileResourceName returns the canonical Files API resource name addressed by
// the request, if any. Listing files has no single resource and returns "".
func fileResourceName(method, path string) string {
	if method != http.MethodGet && method != http.MethodDelete {
		return ""
	}
	if m := filePathRe.FindStringSubmatch(path); m != nil {
		return "files/" + m[1]
	}
	return ""
}

// uploadedFileName extracts the Files API resource name from an upload
// response. capture may be nil for non-JSON responses.
func uploadedFileName(capture *captureBuffer) string {
	if capture == nil {
		return ""
	}
	var payload struct {
		Name string `json:"name"`
		File struct {
			Name string `json:"name"`
		} `json:"file"`
	}
	if json.Unmarshal(capture.Bytes(), &payload) != nil {
		return ""
	}
	name := payload.File.Name
	if name == "" {
		name = payload.Name
	}
	if !strings.HasPrefix(name, "files/") {
		return ""
	}
	return name
}

func parseUsage(body []byte) (prompt, total *int64) {
	var payload struct {
		UsageMetadata struct {
			PromptTokenCount *int64 `json:"promptTokenCount"`
			TotalTokenCount  *int64 `json:"totalTokenCount"`
		} `json:"usageMetadata"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return nil, nil
	}
	return payload.UsageMetadata.PromptTokenCount, payload.UsageMetadata.TotalTokenCount
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
