package httpapi

import (
	"testing"

	"github.com/google/uuid"
)

func TestNilLimiterAllowsEverything(t *testing.T) {
	var l *Limiter
	for range 100 {
		if !l.Allow(uuid.New()) {
			t.Fatal("nil limiter must allow")
		}
	}
}

func TestLimiterBurst(t *testing.T) {
	l := NewLimiter(2)
	id := uuid.New()
	if !l.Allow(id) || !l.Allow(id) {
		t.Fatal("first two requests must pass")
	}
	if l.Allow(id) {
		t.Fatal("third request must be limited")
	}
	// Other clients have their own bucket.
	if !l.Allow(uuid.New()) {
		t.Fatal("another client must not be affected")
	}
}

func TestLimiterDisabled(t *testing.T) {
	if NewLimiter(0) != nil || NewLimiter(-1) != nil {
		t.Fatal("rpm <= 0 must disable the limiter")
	}
}
