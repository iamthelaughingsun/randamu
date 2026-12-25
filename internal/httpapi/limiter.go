package httpapi

import (
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Limiter is an in-memory token bucket per client key. The default RPM comes
// from the global configuration; a positive per-key RPM overrides it. A zero
// RPM (default and override) disables limiting for the key.
type Limiter struct {
	mu         sync.Mutex
	defaultRPM float64
	buckets    map[uuid.UUID]*bucket
	lastSweep  time.Time
}

type bucket struct {
	rpm    float64
	tokens float64
	last   time.Time
}

// NewLimiter returns a Limiter with the given default requests-per-minute
// limit. The limiter is never nil, so per-key overrides keep working when the
// global default is 0 (disabled).
func NewLimiter(rpm int) *Limiter {
	if rpm < 0 {
		rpm = 0
	}
	return &Limiter{
		defaultRPM: float64(rpm),
		buckets:    make(map[uuid.UUID]*bucket),
		lastSweep:  time.Now(),
	}
}

// Allow consumes one token for id if available. rpmOverride > 0 replaces the
// default RPM for this key.
func (l *Limiter) Allow(id uuid.UUID, rpmOverride int) bool {
	if l == nil {
		return true
	}
	rpm := l.defaultRPM
	if rpmOverride > 0 {
		rpm = float64(rpmOverride)
	}
	if rpm <= 0 {
		return true
	}
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[id]
	if !ok || b.rpm != rpm {
		b = &bucket{rpm: rpm, tokens: rpm, last: now}
		l.buckets[id] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	b.tokens = math.Min(b.rpm, b.tokens+elapsed*b.rpm/60)
	b.last = now

	l.sweep(now)
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// sweep drops idle buckets to bound memory. Must be called with mu held.
func (l *Limiter) sweep(now time.Time) {
	if len(l.buckets) < 10_000 || now.Sub(l.lastSweep) < 10*time.Minute {
		return
	}
	for id, b := range l.buckets {
		if now.Sub(b.last) > 10*time.Minute {
			delete(l.buckets, id)
		}
	}
	l.lastSweep = now
}
