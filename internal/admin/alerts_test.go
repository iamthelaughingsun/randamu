package admin

import (
	"slices"
	"strings"
	"testing"
	"time"

	"randamu/internal/store"
)

func TestAlertOwnersOnlyUniquePrivateChats(t *testing.T) {
	ids := []int64{-100123456789, 0, 21, 21, -22, 42}
	if got := alertOwners(ids); !slices.Equal(got, []int64{21, 42}) {
		t.Fatalf("unsafe recipients: %v", got)
	}
}

func TestDigestScheduleUTC(t *testing.T) {
	s := store.AlertSettings{Enabled: true, Digest: true, Threshold: 10, DigestUTC: "08:30"}
	now := time.Date(2026, 8, 1, 11, 30, 0, 0, time.FixedZone("local", 3*3600))
	if !validAlertSettings(s) || digestDue(s, now.Add(-time.Second)) || !digestDue(s, now) || !digestDue(s, now.Add(time.Hour)) {
		t.Fatal("digest should become due at 08:30 UTC and allow catch-up")
	}
	s.Enabled = false
	if digestDue(s, now) {
		t.Fatal("disabled alerts must suppress the digest")
	}
	s.Enabled, s.Digest = true, false
	if digestDue(s, now) {
		t.Fatal("digest must require separate opt-in")
	}
	for _, clock := range []string{"8:30", "24:00", "11:60", "08:30:00", ""} {
		s.DigestUTC = clock
		if validAlertSettings(s) {
			t.Errorf("accepted %q", clock)
		}
	}
}

func TestAlertBoundaries(t *testing.T) {
	p := store.AlertProvider{Name: "test", Available: 1, Capacity: 1000, Remaining: 101,
		Requests: 100, Failures: 19, Limited: 4, Prior: 151, Suspicious: 19}
	if got := alertMessages([]store.AlertProvider{p, {Gateway: true}}, 10, 99, 0); len(got) != 0 {
		t.Fatalf("false alarm: %v", got)
	}
	p.Available, p.Invalid, p.Remaining = 0, 1, 100
	p.Failures, p.Limited, p.Prior, p.Suspicious = 20, 5, 150, 20
	got := alertMessages([]store.AlertProvider{p}, 10, 100, 0)
	for _, category := range []string{"outage", "invalid", "capacity", "errors", "limited", "usage", "suspicious", "overload"} {
		if got[category] == "" {
			t.Errorf("missing alarm: %s", category)
		}
	}
	if !strings.Contains(got["capacity"], "100 из 1000") || alertMessages(nil, 10, 0, 1)["overload"] == "" {
		t.Fatal("missing capacity details or audit loss warning")
	}
}
