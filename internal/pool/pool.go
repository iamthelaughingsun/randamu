// Package pool manages the shared pool of upstream API keys: selection per
// provider, decryption, health tracking and Files API stickiness.
package pool

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"randamu/internal/domain"
	"randamu/internal/secrets"
	"randamu/internal/store"
)

// ErrNoKeys means no healthy upstream key is currently available.
var ErrNoKeys = errors.New("no upstream keys available")

// Store is the persistence dependency of the pool.
type Store interface {
	ClaimKey(ctx context.Context, providerID uuid.UUID, exclude []uuid.UUID) (domain.ClaimedKey, error)
	ClaimKeyByID(ctx context.Context, id uuid.UUID) (domain.ClaimedKey, error)
	MarkKeySuccess(ctx context.Context, id uuid.UUID) error
	MarkKeyFailure(ctx context.Context, id uuid.UUID, cooldownUntil time.Time, message string) error
	MarkKeyInvalid(ctx context.Context, id uuid.UUID, message string) error
	GetProvider(ctx context.Context, id uuid.UUID) (domain.Provider, error)
	ResourceRoute(ctx context.Context, resourceName string) (domain.ResourceRoute, error)
	RememberResource(ctx context.Context, resourceName string, keyID uuid.UUID) error
	ForgetResource(ctx context.Context, resourceName string) error
	RecordQuotaHit(ctx context.Context, keyID uuid.UUID) error
}

// Pool distributes requests over the stored upstream keys of each provider.
type Pool struct {
	store         Store
	box           *secrets.Box
	log           *slog.Logger
	cooldown      time.Duration
	shortCooldown time.Duration
	maxCooldown   time.Duration
}

// New returns a Pool. cooldown applies to 403/429 responses, shortCooldown to
// upstream 5xx errors.
func New(st Store, box *secrets.Box, log *slog.Logger, cooldown, shortCooldown time.Duration) *Pool {
	if log == nil {
		log = slog.Default()
	}
	if cooldown <= 0 {
		cooldown = time.Minute
	}
	if shortCooldown <= 0 {
		shortCooldown = 10 * time.Second
	}
	return &Pool{
		store:         st,
		box:           box,
		log:           log,
		cooldown:      cooldown,
		shortCooldown: shortCooldown,
		maxCooldown:   15 * time.Minute,
	}
}

// Acquire claims a healthy key of the provider, decrypts it and returns the
// full route. exclude contains keys already tried for the current request.
func (p *Pool) Acquire(ctx context.Context, provider domain.Provider, exclude []uuid.UUID) (domain.Route, error) {
	claimed, err := p.store.ClaimKey(ctx, provider.ID, exclude)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Route{}, ErrNoKeys
	}
	if err != nil {
		return domain.Route{}, fmt.Errorf("claim upstream key: %w", err)
	}
	key, err := p.decrypt(ctx, claimed)
	if err != nil {
		return domain.Route{}, err
	}
	return domain.Route{Key: key, Provider: provider}, nil
}

// StickyKey returns the key that owns a provider resource (Files API,
// cachedContents, batches, tunedModels), if it is healthy, together with its
// provider.
func (p *Pool) StickyKey(ctx context.Context, resourceName string) (domain.Route, bool) {
	route, err := p.store.ResourceRoute(ctx, resourceName)
	if err != nil {
		return domain.Route{}, false
	}
	claimed, err := p.store.ClaimKeyByID(ctx, route.UpstreamKeyID)
	if err != nil {
		return domain.Route{}, false
	}
	key, err := p.decrypt(ctx, claimed)
	if err != nil {
		return domain.Route{}, false
	}
	provider, err := p.store.GetProvider(ctx, claimed.ProviderID)
	if err != nil {
		return domain.Route{}, false
	}
	return domain.Route{Key: key, Provider: provider}, true
}

func (p *Pool) decrypt(ctx context.Context, claimed domain.ClaimedKey) (domain.Key, error) {
	plain, err := p.box.Decrypt(claimed.Ciphertext)
	if err != nil {
		if markErr := p.store.MarkKeyInvalid(ctx, claimed.ID, "stored key cannot be decrypted"); markErr != nil {
			p.log.Error("mark key invalid", "key_id", claimed.ID, "error", markErr)
		}
		return domain.Key{}, fmt.Errorf("decrypt upstream key %s: %w", claimed.ID, err)
	}
	key := domain.Key{ID: claimed.ID, ProviderID: claimed.ProviderID, APIKey: string(plain)}
	for i := range plain {
		plain[i] = 0
	}
	return key, nil
}

// ReportSuccess clears the failure state of a key.
func (p *Pool) ReportSuccess(ctx context.Context, id uuid.UUID) {
	if err := p.store.MarkKeySuccess(ctx, id); err != nil {
		p.log.Error("mark key success", "key_id", id, "error", err)
	}
}

// ReportFailure applies a cooldown (or invalidates the key) after an upstream
// error. HTTP 400/404 style client errors are not the key's fault and are
// ignored.
func (p *Pool) ReportFailure(ctx context.Context, id uuid.UUID, status int, retryAfter time.Duration, message string) {
	var cooldown time.Duration
	switch {
	case status == http.StatusUnauthorized:
		if err := p.store.MarkKeyInvalid(ctx, id, message); err != nil {
			p.log.Error("mark key invalid", "key_id", id, "error", err)
		}
		return
	case status == http.StatusTooManyRequests:
		cooldown = retryAfter
		if cooldown < p.cooldown {
			cooldown = p.cooldown
		}
		// A 429 means the key ran out of its quota: remember how many tokens
		// it served today as its observed daily capacity.
		if err := p.store.RecordQuotaHit(ctx, id); err != nil {
			p.log.Error("record quota hit", "key_id", id, "error", err)
		}
	case status == http.StatusForbidden:
		cooldown = p.cooldown
	case status >= 500 || status == http.StatusRequestTimeout:
		cooldown = p.shortCooldown
	default:
		return
	}
	if cooldown > p.maxCooldown {
		cooldown = p.maxCooldown
	}
	until := time.Now().Add(cooldown)
	if err := p.store.MarkKeyFailure(ctx, id, until, message); err != nil {
		p.log.Error("mark key failure", "key_id", id, "error", err)
	}
}

// RememberResource records the key that created a provider resource.
func (p *Pool) RememberResource(ctx context.Context, resourceName string, keyID uuid.UUID) {
	if err := p.store.RememberResource(ctx, resourceName, keyID); err != nil {
		p.log.Error("remember resource route", "resource", resourceName, "error", err)
	}
}

// ForgetResource drops the sticky route of a deleted resource.
func (p *Pool) ForgetResource(ctx context.Context, resourceName string) {
	if err := p.store.ForgetResource(ctx, resourceName); err != nil {
		p.log.Error("forget resource route", "resource", resourceName, "error", err)
	}
}
