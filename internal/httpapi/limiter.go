package httpapi

import (
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Limiter is an in-memory token bucket per client key. A nil Limiter allows
// everything, which is how the rate limit is disabled.
type Limiter struct {
	mu        sync.Mutex
	rpm       float64
	buckets   map[uuid.UUID]*bucket
	lastSweep time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewLimiter returns nil when rpm <= 0 (disabled).
func NewLimiter(rpm int) *Limiter {
	if rpm <= 0 {
		return nil
	}
	return &Limiter{
		rpm:       float64(rpm),
		buckets:   make(map[uuid.UUID]*bucket),
		lastSweep: time.Now(),
	}
}

// Allow consumes one token for id if available.
func (l *Limiter) Allow(id uuid.UUID) bool {
	if l == nil {
		return true
	}
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[id]
	if !ok {
		b = &bucket{tokens: l.rpm, last: now}
		l.buckets[id] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	b.tokens = math.Min(l.rpm, b.tokens+elapsed*l.rpm/60)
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
