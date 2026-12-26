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
	StickyKey(ctx context.Context, resourceName string) (domain.Route, bool)
	RememberResource(ctx context.Context, resourceName string, keyID uuid.UUID)
	ForgetResource(ctx context.Context, resourceName string)
}

// QuotaChecker enforces per-client-key request and token quotas as well as
// the user's daily inference share.
type QuotaChecker interface {
	// CheckQuota returns the decision for the key: either a rejection reason,
	// or the limits to apply (Unlimited skips all limits).
	CheckQuota(ctx context.Context, keyID uuid.UUID) (domain.QuotaDecision, error)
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
	Quotas           QuotaChecker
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
	quotas       QuotaChecker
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
		quotas:       deps.Quotas,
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
	inFlight.Add(1)
	defer inFlight.Add(-1)
	start := p.now()
	requestID := httpapi.GetRequestID(r.Context())

	rawKey, source := extractClientKey(r)
	if rawKey == "" {
		httpapi.WriteError(w, http.StatusUnauthorized,
			"missing API key: use x-goog-api-key, Authorization: Bearer or the key query parameter")
		return
	}
	userHeader := r.Header.Get("X-User-ID")
	r.Header.Del("X-User-ID")
	var identity domain.ClientIdentity
	var err error
	if userHeader != "" {
		agent, ok := p.auth.(interface {
			AuthenticateAgent(context.Context, []byte, uuid.UUID) (domain.ClientIdentity, error)
		})
		userID, parseErr := uuid.Parse(userHeader)
		if !ok || parseErr != nil {
			httpapi.WriteError(w, http.StatusUnauthorized, "invalid agent identity")
			return
		}
		identity, err = agent.AuthenticateAgent(r.Context(), authkey.Hash(rawKey), userID)
		if err == nil {
			r = r.WithContext(WithChannel(r.Context(), "chat"))
		}
	} else {
		identity, err = p.auth.Authenticate(r.Context(), authkey.Hash(rawKey))
	}
	if err != nil {
		p.log.Debug("client authentication failed", "request_id", requestID, "error", err)
		httpapi.WriteError(w, http.StatusUnauthorized, "invalid API key")
		return
	}
	reject := func(status int, message string) {
		now := p.now()
		p.audit.Record(domain.AuditEntry{
			RequestID: requestID, ClientKeyID: &identity.KeyID, Method: r.Method,
			Path: r.URL.Path, Channel: channelOf(r), Model: modelFromPath(r.URL.Path),
			StatusCode: status, Error: message, CreatedAt: now, LatencyMS: int(now.Sub(start).Milliseconds()),
		})
		httpapi.WriteError(w, status, message)
	}
	rpm := 0
	unlimited := false
	if p.quotas != nil {
		decision, err := p.quotas.CheckQuota(r.Context(), identity.KeyID)
		if err != nil {
			p.log.Warn("quota check failed", "request_id", requestID, "error", err)
			httpapi.WriteError(w, http.StatusServiceUnavailable, "quota check unavailable")
			return
		} else {
			rpm = decision.Limits.RPM
			unlimited = decision.Unlimited
			if decision.Reason != "" {
				reject(http.StatusTooManyRequests, decision.Reason)
				return
			}
		}
	}
	if !unlimited && p.limiter != nil && !p.limiter.Allow(identity.KeyID, rpm) {
		reject(http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	provider, upstreamPath, ok := p.router.Resolve(r.Context(), r.URL.Path)
	if !ok {
		reject(http.StatusNotFound,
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
			reject(http.StatusRequestEntityTooLarge,
				fmt.Sprintf("request body exceeds %d bytes", p.maxBodyBytes))
			return
		}
		p.log.Warn("cannot read request body", "request_id", requestID, "error", err)
		reject(http.StatusBadRequest, "cannot read request body")
		return
	}
	defer spooled.Cleanup()

	target := targetURL(provider, upstreamPath, r.URL)
	model := modelFromPath(upstreamPath)
	if model == "" && strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		model = bodyModel(spooled)
	}
	var details []domain.Attempt
	resourceName := resourceFromPath(r.Method, upstreamPath)

	exclude := make([]uuid.UUID, 0, p.maxAttempts)
	attempts := 0
	var lastErr error
	var lastFailure *attemptFailure
	var usedRoute domain.Route

	for attempts < p.maxAttempts {
		route, ok := p.pickKey(r.Context(), provider, resourceName, attempts == 0, exclude)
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

		sent := p.now()
		resp, err := p.client.Do(req)
		details = append(details, attempt(route.Key.ID, resp, p.now().Sub(sent)))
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
			p.keys.ReportFailure(r.Context(), route.Key.ID, resp.StatusCode, retryAfter, http.StatusText(resp.StatusCode))
			lastFailure = &attemptFailure{
				status:     resp.StatusCode,
				retryAfter: retryAfter,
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
			p.keys.ReportFailure(r.Context(), route.Key.ID, resp.StatusCode, retryAfter, http.StatusText(resp.StatusCode))
		}

		p.respond(w, r, resp, peek, route, identity, details, start, model, resourceName)
		return
	}

	// No attempt produced a response.
	status, message, retryAfter := p.failureResponse(lastErr, lastFailure)
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
	}
	entry := domain.AuditEntry{
		Channel:        channelOf(r),
		AttemptsDetail: details,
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
	// Error bodies and transport errors can include credentials or prompts.
	if lastFailure != nil && (lastErr == nil || errors.Is(lastErr, pool.ErrNoKeys)) {
		return fmt.Sprintf("upstream HTTP %d", lastFailure.status)
	}
	return fallback
}

// pickKey prefers the sticky key of a provider resource on the first attempt
// and falls back to the provider's pool.
func (p *Proxy) pickKey(ctx context.Context, provider domain.Provider, resourceName string,
	first bool, exclude []uuid.UUID) (domain.Route, bool) {

	if first && resourceName != "" {
		if route, ok := p.keys.StickyKey(ctx, resourceName); ok && route.Provider.ID == provider.ID {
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
	details []domain.Attempt, start time.Time, model, resourceName string) {

	defer resp.Body.Close()

	copyResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)

	contentType := resp.Header.Get("Content-Type")
	isUpload := r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/files")
	var capture *captureBuffer
	var streamUsage *usageTracker
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		switch {
		case strings.Contains(contentType, "text/event-stream") || strings.Contains(contentType, "ndjson"):
			// Streamed responses are scanned line by line for usage metadata
			// without buffering the whole stream.
			streamUsage = &usageTracker{now: p.now}
		case strings.Contains(contentType, "application/json") || resourceName != "" || isUpload:
			capture = newCaptureBuffer(captureLimit)
		}
	}

	var src io.Reader = io.MultiReader(bytes.NewReader(peek), resp.Body)
	if capture != nil {
		src = io.TeeReader(src, capture)
	}
	if streamUsage != nil {
		src = io.TeeReader(src, streamUsage)
	}
	_, copyErr := copyStream(w, src)

	ctx := r.Context()
	if copyErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			if name := createdResourceName(capture); name != "" {
				p.keys.RememberResource(ctx, name, route.Key.ID)
			}
		}
		if r.Method == http.MethodDelete && resourceName != "" {
			p.keys.ForgetResource(ctx, resourceName)
		}
	}

	var promptTokens, totalTokens *int64
	var ttft *int
	var tps *float64
	if streamUsage != nil {
		streamUsage.Flush()
		promptTokens, totalTokens = streamUsage.Usage()
		ttft, tps = streamUsage.timing(start, streamUsage.last)
	} else if capture != nil {
		promptTokens, totalTokens = parseUsage(capture.Bytes())
	}

	errText := ""
	switch {
	case copyErr != nil:
		errText = "stream interrupted"
	case resp.StatusCode >= 400:
		errText = http.StatusText(resp.StatusCode)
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
		Attempts:       len(details),
		AttemptsDetail: details,
		Channel:        channelOf(r),
		TTFTMS:         ttft,
		TPS:            tps,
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
	if m := modelPathRe.FindStringSubmatch(path); m != nil && modelName.MatchString(m[1]) {
		return m[1]
	}
	return ""
}

// resourcePathRe matches single-resource paths of the provider APIs whose
// resources belong to one upstream project (key): Files API, cachedContents,
// batches and tunedModels. A trailing action suffix (:cancel, ...) is ignored.
var resourcePathRe = regexp.MustCompile(`^/(?:upload/)?v1(?:alpha|beta)?/(files|cachedContents|batches|tunedModels)/([^/:]+)`)

// resourceFromPath returns the canonical resource name addressed by the
// request, e.g. "files/abc" or "cachedContents/xyz", or "" for collection
// endpoints (create, list) and unrelated paths.
func resourceFromPath(method, path string) string {
	if method == http.MethodPost {
		return ""
	}
	if m := resourcePathRe.FindStringSubmatch(path); m != nil {
		return m[1] + "/" + m[2]
	}
	return ""
}

// createdResourceName extracts the resource name from a create response.
// capture may be nil for non-JSON responses.
func createdResourceName(capture *captureBuffer) string {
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
	prefix, _, ok := strings.Cut(name, "/")
	if !ok || !stickyResourceTypes[prefix] {
		return ""
	}
	return name
}

// stickyResourceTypes are the resource collections that are bound to the
// upstream key (project) that created them.
var stickyResourceTypes = map[string]bool{
	"files":          true,
	"cachedContents": true,
	"batches":        true,
	"tunedModels":    true,
}
