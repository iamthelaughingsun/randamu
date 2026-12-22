// Package registry resolves which provider serves an incoming request path.
//
// Routing scheme:
//
//	/openai/<provider>/v1/chat/completions -> that OpenAI-compatible provider
//	anything else                          -> the native Gemini provider
//
// The provider list is cached briefly so admin changes apply within seconds
// without a database round-trip on every proxied request.
package registry

import (
	"context"
	"strings"
	"sync"
	"time"

	"randamu/internal/domain"
)

// Store is the persistence dependency of the registry.
type Store interface {
	ListProviders(ctx context.Context) ([]domain.Provider, error)
}

// Registry maps request paths to providers.
type Registry struct {
	store Store
	ttl   time.Duration

	mu        sync.RWMutex
	providers []domain.Provider
	loadedAt  time.Time
}

// New returns a Registry that refreshes its cache every ttl.
func New(st Store, ttl time.Duration) *Registry {
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	return &Registry{store: st, ttl: ttl}
}

// Invalidate drops the cache so the next Resolve re-reads the database.
func (r *Registry) Invalidate() {
	r.mu.Lock()
	r.loadedAt = time.Time{}
	r.mu.Unlock()
}

func (r *Registry) list(ctx context.Context) []domain.Provider {
	r.mu.RLock()
	if !r.loadedAt.IsZero() && time.Since(r.loadedAt) < r.ttl {
		providers := r.providers
		r.mu.RUnlock()
		return providers
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.loadedAt.IsZero() && time.Since(r.loadedAt) < r.ttl {
		return r.providers
	}
	providers, err := r.store.ListProviders(ctx)
	if err != nil {
		// Keep serving the stale list: a database hiccup must not take
		// routing down, and the key claim will report the real error.
		return r.providers
	}
	r.providers = providers
	r.loadedAt = time.Now()
	return providers
}

// Resolve returns the provider that serves path and the path that must be
// forwarded upstream (with the /openai/<provider> prefix removed).
func (r *Registry) Resolve(ctx context.Context, path string) (domain.Provider, string, bool) {
	providers := r.list(ctx)

	if rest, name, ok := splitOpenAIPath(path); ok {
		for _, p := range providers {
			if p.Enabled && p.Kind == domain.ProviderOpenAI && p.Name == name {
				return p, rest, true
			}
		}
		return domain.Provider{}, "", false
	}

	for _, p := range providers {
		if p.Enabled && p.Kind == domain.ProviderGemini {
			return p, path, true
		}
	}
	return domain.Provider{}, "", false
}

// splitOpenAIPath recognizes /openai/<provider>/<rest>.
func splitOpenAIPath(path string) (rest, provider string, ok bool) {
	const prefix = "/openai/"
	if !strings.HasPrefix(path, prefix) {
		return "", "", false
	}
	tail := path[len(prefix):]
	name, rest, found := strings.Cut(tail, "/")
	if name == "" {
		return "", "", false
	}
	if !found {
		return "/", name, true
	}
	return "/" + rest, name, true
}
