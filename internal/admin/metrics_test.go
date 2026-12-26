package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"randamu/internal/domain"
	"randamu/internal/store"
)

func TestRequestFilterRejectsInvalidScope(t *testing.T) {
	for _, query := range []string{"user_id=bad", "provider_id=no", "hours=-1", "hours=2161", "before_id=overflow", "limit=501", "errors=maybe", "status=700"} {
		r := httptest.NewRequest("GET", "/admin/v1/requests?"+query, nil)
		if _, ok := requestFilter(r); ok {
			t.Errorf("invalid filter would expand query: %s", query)
		}
	}
}

type streamStore struct {
	Store
	cancel context.CancelFunc
}

func (s streamStore) ListRequestLogs(_ context.Context, f store.RequestLogFilter) ([]domain.RequestLogEntry, error) {
	s.cancel()
	if f.AfterID == 40 {
		return []domain.RequestLogEntry{{ID: 41}, {ID: 42}}, nil
	}
	return []domain.RequestLogEntry{{ID: 42}, {ID: 41}, {ID: 40}}, nil
}

func TestLiveResumesChronologically(t *testing.T) {
	for _, resume := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		h := Handler{store: streamStore{cancel: cancel}}
		r := httptest.NewRequestWithContext(ctx, "GET", "/admin/v1/live", nil)
		if resume {
			r.Header.Set("Last-Event-ID", "40")
		}
		w := httptest.NewRecorder()
		h.live(w, r)
		cancel()
		body := w.Body.String()
		first, next := strings.Index(body, "id: 41\ndata: "), strings.Index(body, "id: 42\ndata: ")
		if !w.Flushed || first < 0 || first >= next || strings.Contains(body, "id: 40\n") == resume {
			t.Fatalf("resume=%t unexpected stream: %q", resume, body)
		}
	}
}
