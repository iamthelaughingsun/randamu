package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"runtime/metrics"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"randamu/internal/audit"
	"randamu/internal/httpapi"
	"randamu/internal/proxy"
	"randamu/internal/store"
)

type MetricsStore interface {
	Analytics(context.Context, int) (json.RawMessage, error)
	DatabaseHealth(context.Context) (store.DatabaseHealth, error)
}

var startedAt = time.Now()

func (h *Handler) registerMetrics() {
	h.route("GET /admin/v1/analytics", "support", h.analytics)
	h.route("GET /admin/v1/health", "support", h.health)
	h.route("GET /admin/v1/requests", "moderator", h.requests)
	h.route("GET /admin/v1/live", "moderator", h.live)
}

func hoursParam(value string, fallback int) (int, bool) {
	if value == "" {
		return fallback, true
	}
	hours, err := strconv.Atoi(value)
	return hours, err == nil && hours >= 1 && hours <= 2160
}

func (h *Handler) analytics(w http.ResponseWriter, r *http.Request) {
	hours, ok := hoursParam(r.URL.Query().Get("hours"), 24)
	if !ok {
		httpapi.WriteError(w, 400, "hours must be between 1 and 2160")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	data, err := h.store.Analytics(ctx, hours)
	if err != nil {
		h.log.Error("analytics query", "error", err)
		httpapi.WriteError(w, 503, "analytics unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	db, err := h.store.DatabaseHealth(ctx)
	if err != nil {
		httpapi.WriteError(w, 503, "database unavailable")
		return
	}
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(samples)
	w.Header().Set("Cache-Control", "no-store")
	httpapi.WriteJSON(w, 200, struct {
		store.DatabaseHealth
		UptimeSeconds int64  `json:"uptime_seconds"`
		Goroutines    int    `json:"goroutines"`
		HeapBytes     uint64 `json:"heap_bytes"`
		AuditDropped  uint64 `json:"audit_dropped"`
		InFlight      int64  `json:"in_flight"`
	}{db, int64(time.Since(startedAt).Seconds()), runtime.NumGoroutine(), samples[0].Value.Uint64(), audit.Dropped(), proxy.InFlight()})
}

func requestFilter(r *http.Request) (store.RequestLogFilter, bool) {
	q := r.URL.Query()
	f := store.RequestLogFilter{Limit: 100, Model: q.Get("model"), RequestID: q.Get("request_id")}
	for name, dst := range map[string]**uuid.UUID{
		"client_key_id": &f.ClientKeyID, "upstream_key_id": &f.UpstreamKeyID,
		"provider_id": &f.ProviderID, "user_id": &f.UserID,
	} {
		if raw := q.Get(name); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				return f, false
			}
			*dst = &id
		}
	}
	if raw := q.Get("status"); raw != "" {
		code, err := strconv.Atoi(raw)
		if err != nil || code < 100 || code > 599 {
			return f, false
		}
		f.Status = &code
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			return f, false
		}
		f.Limit = n
	}
	if raw := q.Get("before_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 0 {
			return f, false
		}
		f.BeforeID = id
	}
	if raw := q.Get("errors"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return f, false
		}
		f.Errors = value
	}
	var ok bool
	f.Hours, ok = hoursParam(q.Get("hours"), 0)
	return f, ok
}

func (h *Handler) requests(w http.ResponseWriter, r *http.Request) {
	f, ok := requestFilter(r)
	if !ok {
		httpapi.WriteError(w, 400, "invalid request filter")
		return
	}
	rows, err := h.store.ListRequestLogs(r.Context(), f)
	if err != nil {
		h.log.Error("request history", "error", err)
		httpapi.WriteError(w, 503, "history unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpapi.WriteJSON(w, 200, map[string]any{"items": rows})
}

// Read committed audit entries, including those from other gateway processes.
// Bound stream lifetime so reconnects re-check staff grants and credentials.
func (h *Handler) live(w http.ResponseWriter, r *http.Request) {
	f := store.RequestLogFilter{Limit: 30}
	raw := r.URL.Query().Get("after_id")
	if raw == "" {
		raw = r.Header.Get("Last-Event-ID")
	}
	if raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 0 {
			httpapi.WriteError(w, 400, "invalid event id")
			return
		}
		f.AfterID = id
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	controller := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastWrite := time.Time{}
	recheck := time.Now().Add(10 * time.Second)
	for ctx.Err() == nil {
		if time.Now().After(recheck) {
			staff, err := h.authenticate(ctx, httpapi.APIKey(r))
			if err != nil || !allowed(staff.Role, "moderator") {
				return
			}
			recheck = time.Now().Add(10 * time.Second)
		}
		rows, err := h.store.ListRequestLogs(ctx, f)
		if err != nil {
			if ctx.Err() == nil {
				h.log.Error("live request stream", "error", err)
				if lastWrite.IsZero() {
					httpapi.WriteError(w, 503, "stream unavailable")
				}
			}
			return
		}
		catchingUp := f.AfterID > 0 && len(rows) == f.Limit
		if f.AfterID == 0 {
			slices.Reverse(rows)
		}
		if len(rows) > 0 || time.Since(lastWrite) >= 15*time.Second {
			_ = controller.SetWriteDeadline(time.Now().Add(20 * time.Second))
			if len(rows) == 0 {
				if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
					return
				}
			}
			for _, row := range rows {
				data, err := json.Marshal(row)
				if err != nil {
					return
				}
				if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", row.ID, data); err != nil {
					return
				}
				f.AfterID = row.ID
			}
			if controller.Flush() != nil {
				return
			}
			lastWrite = time.Now()
		}
		f.Limit = 500
		if !catchingUp {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}
}
