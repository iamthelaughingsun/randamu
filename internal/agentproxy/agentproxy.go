// Package agentproxy forwards authenticated user requests to the internal AI
// agent service. The agent is available only to users who contributed an
// upstream key (or have premium/admin rank).
package agentproxy

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"

	"github.com/google/uuid"

	"randamu/internal/domain"
	"randamu/internal/httpapi"
)

// AuthFunc resolves the authenticated user of a request.
type AuthFunc func(r *http.Request) (domain.User, bool)

// EntitlementFunc returns the user's inference entitlement.
type EntitlementFunc func(ctx context.Context, userID uuid.UUID) (domain.Entitlement, error)

// Handler proxies /agent/v1/* to the agent service.
type Handler struct {
	proxy       *httputil.ReverseProxy
	auth        AuthFunc
	entitlement EntitlementFunc
	log         *slog.Logger
}

// New builds the agent proxy handler for the given internal agent URL.
func New(agentURL string, auth AuthFunc, entitlement EntitlementFunc, log *slog.Logger) (*Handler, error) {
	target, err := url.Parse(agentURL)
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Error("agent proxy error", "error", err)
		httpapi.WriteError(w, http.StatusBadGateway, "agent is unavailable")
	}
	return &Handler{proxy: proxy, auth: auth, entitlement: entitlement, log: log}, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, ok := h.auth(r)
	if !ok {
		httpapi.WriteError(w, http.StatusUnauthorized, "valid user session required")
		return
	}
	ent, err := h.entitlement(r.Context(), user.ID)
	if err != nil {
		h.log.Error("agent entitlement check", "user_id", user.ID, "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if !ent.Unlimited && ent.ContributedKeys == 0 {
		httpapi.WriteError(w, http.StatusForbidden, "contribute an API key to use the agent")
		return
	}
	clone := r.Clone(r.Context())
	clone.Header.Set("X-User-ID", user.ID.String())
	clone.Header.Set("X-User-Rank", user.Rank)
	clone.Header.Set("X-User-Name", user.Name)
	clone.Header.Del("Authorization")
	h.proxy.ServeHTTP(w, clone)
}
