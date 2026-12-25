package userapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCreateUpstreamKeyRequiresValidEmail(t *testing.T) {
	for _, email := range []string{"", "   ", "invalid", "Name <user@example.com>", strings.Repeat("a", 250) + "@example.com"} {
		t.Run(fmt.Sprintf("email_%q", email), func(t *testing.T) {
			body := fmt.Sprintf(`{"provider_id":%q,"api_key":"secret","email":%q}`, uuid.New(), email)
			rec := httptest.NewRecorder()
			(&Handler{}).createUpstreamKey(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "valid email is required") {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Fatal("response exposed API key")
			}
		})
	}
}
