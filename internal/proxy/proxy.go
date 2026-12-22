// Package proxy implements the upstream reverse proxy: client
// authentication, provider routing, key selection with retries and streaming.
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

	"randamu/internal/authkey"
	"randamu/internal/domain"
	"randamu/internal/httpapi"
	"randamu/internal/pool"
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
	Acquire(ctx context.Context, provider domain.Provider, exclude []uuid.UUID) (domain.Route, error)
	ReportSuccess(ctx context.Context, id uuid.UUID)
	ReportFailure(ctx context.Context, id uuid.UUID, status int, retryAfter time.Duration, message string)
	StickyKey(ctx context.Context, fileName string) (domain.Route, bool)
	RememberFile(ctx context.Context, fileName string, keyID uuid.UUID)
	ForgetFile(ctx context.Context, fileName string)
}

// Router resolves a request path to a provider and the upstream path.
type Router interface {
	Resolve(ctx context.Context, path string) (domain.Provider, string, bool)
}

// AuditRecorder persists request records without blocking the proxy.
type AuditRecorder interface {
	Record(entry domain.AuditEntry)
}

// Deps are the dependencies of a Proxy.
type Deps struct {
	HTTPClient       *http.Client
	Auth             Authenticator
	Keys             KeyManager
	Router           Router
	Audit            AuditRecorder
	Log              *slog.Logger
	Limiter          *httpapi.Limiter
	MaxAttempts      int
	MaxBodyBytes     int64
	SpoolMemoryBytes int64
	Now              func() time.Time
}

// Proxy is the upstream reverse proxy handler.
type Proxy struct {
	client       *http.Client
	auth         Authenticator
	keys         KeyManager
	router       Router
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
	if deps.Auth == nil || deps.Keys == nil || deps.Router == nil || deps.Audit == nil {
		return nil, errors.New("proxy: auth, keys, router and audit are required")
	}
	p := &Proxy{
		client:       deps.HTTPClient,
		auth:         deps.Auth,
		keys:         deps.Keys,
		router:       deps.Router,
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

// attemptFailure remembers the last upstream error so it can be reported to
// the client when the pool runs out of keys.
type attemptFailure struct {
	status     int
	retryAfter time.Duration
	message    string
}

// keySource remembers where the client sent its key, so the upstream
// credential is replaced in the same place.
type keySource int

const (
	keySourceHeader keySource = iota
	keySourceAuthorization
	keySourceQuery
)

// extractClientKey pulls the randamu key from the same places Gemini accepts
// its own key, plus the OpenAI-style Authorization header.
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
	if v := strings.TrimSpace(r.URL.Query().Get("api_key")); v != "" {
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

	provider, upstreamPath, ok := p.router.Resolve(r.Context(), r.URL.Path)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound,
			"unknown provider route: use /openai/<provider>/... for OpenAI-compatible providers")
		return
	}

	// WebSocket upgrades (Gemini Live API) are tunneled instead of proxied as
	// regular HTTP: after the handshake the bytes are opaque frames.
	if isWebSocketUpgrade(r) {
		p.serveWebSocket(w, r, identity, requestID, start, provider, upstreamPath, modelFromPath(upstreamPath))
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

	target := targetURL(provider, upstreamPath, r.URL)
	model := modelFromPath(upstreamPath)
	fileName := fileResourceName(r.Method, upstreamPath)

	exclude := make([]uuid.UUID, 0, p.maxAttempts)
	attempts := 0
	var lastErr error
	var lastFailure *attemptFailure
	var usedRoute domain.Route

	for attempts < p.maxAttempts {
		route, ok := p.pickKey(r.Context(), provider, fileName, attempts == 0, exclude)
		if !ok {
			if lastErr == nil {
				lastErr = pool.ErrNoKeys
			}
			break
		}
		attempts++
		usedRoute = route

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
		if req.Header.Get("x-goog-api-key") == rawKey {
			req.Header.Del("x-goog-api-key")
		}
		applyUpstreamKey(req.Header, route, source)

		resp, err := p.client.Do(req)
		if err != nil {
			lastErr = err
			exclude = append(exclude, route.Key.ID)
			p.log.Warn("upstream request failed", "request_id", requestID, "path", upstreamPath, "error", err)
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
			p.keys.ReportFailure(r.Context(), route.Key.ID, resp.StatusCode, retryAfter, truncate(string(peek), 512))
			lastFailure = &attemptFailure{
				status:     resp.StatusCode,
				retryAfter: retryAfter,
				message:    truncate(string(peek), 512),
			}
			exclude = append(exclude, route.Key.ID)
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			p.log.Warn("upstream error, retrying with another key",
				"request_id", requestID, "status", resp.StatusCode, "attempt", attempts, "path", upstreamPath)
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			p.keys.ReportSuccess(r.Context(), route.Key.ID)
		} else if isRetryableStatus(resp.StatusCode) {
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), peek, p.now())
			p.keys.ReportFailure(r.Context(), route.Key.ID, resp.StatusCode, retryAfter, truncate(string(peek), 512))
		}

		p.respond(w, r, resp, peek, route, identity, attempts, start, model, fileName)
		return
	}

	// No attempt produced a response.
	status, message, retryAfter := p.failureResponse(lastErr, lastFailure)
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
	}
	entry := domain.AuditEntry{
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
	}
	entry.ProviderID = &provider.ID
	if usedRoute.Key.ID != uuid.Nil {
		entry.UpstreamKeyID = &usedRoute.Key.ID
	}
	p.audit.Record(entry)
	httpapi.WriteError(w, status, message)
}

// applyUpstreamKey replaces the client credential with the pooled key using
// the authentication scheme of the provider.
func applyUpstreamKey(h http.Header, route domain.Route, source keySource) {
	switch route.Provider.Kind {
	case domain.ProviderOpenAI:
		h.Set("Authorization", "Bearer "+route.Key.APIKey)
		h.Del("x-goog-api-key")
	default:
		h.Set("x-goog-api-key", route.Key.APIKey)
		if source == keySourceAuthorization {
			h.Set("Authorization", "Bearer "+route.Key.APIKey)
		}
	}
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
// and falls back to the provider's pool.
func (p *Proxy) pickKey(ctx context.Context, provider domain.Provider, fileName string,
	first bool, exclude []uuid.UUID) (domain.Route, bool) {

	if first && fileName != "" {
		if route, ok := p.keys.StickyKey(ctx, fileName); ok {
			return route, true
		}
	}
	route, err := p.keys.Acquire(ctx, provider, exclude)
	if err != nil {
		return domain.Route{}, false
	}
	return route, true
}

// respond forwards the upstream response to the client and records the audit
// entry once the body has been streamed.
func (p *Proxy) respond(w http.ResponseWriter, r *http.Request, resp *http.Response,
	peek []byte, route domain.Route, identity domain.ClientIdentity,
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
				p.keys.RememberFile(ctx, name, route.Key.ID)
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
		UpstreamKeyID:  &route.Key.ID,
		ProviderID:     &route.Provider.ID,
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

// targetURL joins the provider base URL, its path prefix and the forwarded
// path with the incoming query, stripping the client key.
func targetURL(provider domain.Provider, upstreamPath string, u *url.URL) string {
	base := strings.TrimRight(provider.BaseURL, "/") + strings.TrimRight(provider.PathPrefix, "/")
	query := u.Query()
	query.Del("key")
	query.Del("api_key")
	target := base + upstreamPath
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
		Usage struct {
			PromptTokens *int64 `json:"prompt_tokens"`
			TotalTokens  *int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return nil, nil
	}
	prompt, total = payload.UsageMetadata.PromptTokenCount, payload.UsageMetadata.TotalTokenCount
	if prompt == nil && total == nil {
		prompt, total = payload.Usage.PromptTokens, payload.Usage.TotalTokens
	}
	return prompt, total
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
