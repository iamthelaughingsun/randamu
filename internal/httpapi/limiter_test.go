package httpapi

import (
	"testing"

	"github.com/google/uuid"
)

func TestNilLimiterAllowsEverything(t *testing.T) {
	var l *Limiter
	for range 100 {
		if !l.Allow(uuid.New(), 0) {
			t.Fatal("nil limiter must allow")
		}
	}
}

func TestLimiterBurst(t *testing.T) {
	l := NewLimiter(2)
	id := uuid.New()
	if !l.Allow(id, 0) || !l.Allow(id, 0) {
		t.Fatal("first two requests must pass")
	}
	if l.Allow(id, 0) {
		t.Fatal("third request must be limited")
	}
	// Other clients have their own bucket.
	if !l.Allow(uuid.New(), 0) {
		t.Fatal("another client must not be affected")
	}
}

func TestLimiterDisabled(t *testing.T) {
	l := NewLimiter(0)
	id := uuid.New()
	for range 100 {
		if !l.Allow(id, 0) {
			t.Fatal("rpm 0 must disable limiting")
		}
	}
}

func TestLimiterPerKeyOverride(t *testing.T) {
	l := NewLimiter(0)
	id := uuid.New()
	if !l.Allow(id, 1) {
		t.Fatal("first request within the per-key limit must pass")
	}
	if l.Allow(id, 1) {
		t.Fatal("second request must hit the per-key rpm limit")
	}
	if !l.Allow(uuid.New(), 1) {
		t.Fatal("per-key limit must not leak to other keys")
	}
}
