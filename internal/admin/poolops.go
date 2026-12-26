package admin

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"randamu/internal/domain"
	"randamu/internal/httpapi"
	"randamu/internal/store"
)

type PoolOpsStore interface {
	PoolOverview(context.Context) ([]store.PoolEntry, error)
	UpdatePool(context.Context, []uuid.UUID, *string, *int64) error
	PoolProbes(context.Context, []uuid.UUID) ([]store.PoolProbe, error)
	SavePoolCheck(context.Context, uuid.UUID, string) error
}

func (h *Handler) registerPoolOps() {
	h.route("GET /admin/v1/upstream-keys/overview", "support", h.poolOverview)
	h.route("POST /admin/v1/upstream-keys/bulk", "admin", h.poolBulk)
}

func (h *Handler) poolOverview(w http.ResponseWriter, r *http.Request) {
	entries, err := h.store.PoolOverview(r.Context())
	if err != nil {
		h.internal(w, "pool overview", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, entries)
}

func (h *Handler) poolBulk(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs         []uuid.UUID `json:"ids"`
		Action      string      `json:"action"`
		DailyTokens *int64      `json:"daily_tokens"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid pool operation")
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > 1000 || (body.Action == "check" && len(body.IDs) > 16) {
		httpapi.WriteError(w, http.StatusBadRequest, "select 1–1000 keys (up to 16 per check)")
		return
	}
	var err error
	ctx := r.Context()
	switch body.Action {
	case "check":
		err = h.checkPool(ctx, body.IDs)
	case "enable", "disable":
		status := string(domain.UpstreamKeyActive)
		if body.Action == "disable" {
			status = string(domain.UpstreamKeyDisabled)
		}
		err = h.store.UpdatePool(ctx, body.IDs, &status, nil)
	case "limit":
		if body.DailyTokens == nil || *body.DailyTokens < 0 {
			httpapi.WriteError(w, http.StatusBadRequest, "daily_tokens must be a non-negative integer")
			return
		}
		err = h.store.UpdatePool(ctx, body.IDs, nil, body.DailyTokens)
	default:
		httpapi.WriteError(w, http.StatusBadRequest, "unknown pool operation")
		return
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "upstream key missing or duplicated")
	case err != nil:
		h.internal(w, "pool operation", err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, map[string]int{"processed": len(body.IDs)})
	}
}

var probeSlots = make(chan struct{}, 8)

func (h *Handler) checkPool(ctx context.Context, ids []uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	probes, err := h.store.PoolProbes(ctx, ids)
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	var first sync.Once
	var saveErr error
	for _, key := range probes {
		wg.Go(func() {
			select {
			case probeSlots <- struct{}{}:
				defer func() { <-probeSlots }()
			case <-ctx.Done():
				return
			}
			result := h.probeProvider(ctx, key)
			if err := h.store.SavePoolCheck(ctx, key.ID, result); err != nil {
				first.Do(func() { saveErr = err })
			}
		})
	}
	wg.Wait()
	if saveErr != nil {
		return saveErr
	}
	return ctx.Err()
}

var errProbeTarget = errors.New("non-public probe target")

// Check the resolved socket address, not a preliminary DNS lookup. Never forward
// credentials via an environment proxy, plain HTTP or a redirect.
var probeClient = &http.Client{
	Timeout:       8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 64 << 10,
		DialContext: (&net.Dialer{Control: func(_, addr string, _ syscall.RawConn) error {
			dst, err := netip.ParseAddrPort(addr)
			ip := dst.Addr().Unmap()
			if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" ||
				netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || netip.MustParsePrefix("64:ff9b::/96").Contains(ip) {
				return errProbeTarget
			}
			return nil
		}}).DialContext,
	},
}

func (h *Handler) probeProvider(ctx context.Context, k store.PoolProbe) string {
	p := k.Provider
	if !p.Enabled {
		return "provider_disabled"
	}
	u, err := url.Parse(p.BaseURL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" {
		return "blocked"
	}
	path := "/models"
	if p.Kind == domain.ProviderGemini {
		path = "/v1beta/models"
	}
	u.Path = strings.TrimRight(u.Path, "/") + strings.TrimRight(p.PathPrefix, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "blocked"
	}
	secret, err := h.box.Decrypt(k.Ciphertext)
	if err != nil {
		return "decrypt_error"
	}
	if p.Kind == domain.ProviderGemini {
		req.Header.Set("x-goog-api-key", string(secret))
	} else {
		req.Header.Set("Authorization", "Bearer "+string(secret))
	}
	resp, err := probeClient.Do(req)
	if errors.Is(err, errProbeTarget) {
		return "blocked"
	}
	if err != nil {
		return "unreachable"
	}
	resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return "ok"
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return "denied"
	case resp.StatusCode == 429:
		return "rate_limited"
	default:
		return "provider_error"
	}
}
