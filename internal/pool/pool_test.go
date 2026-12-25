package pool

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"randamu/internal/domain"
	"randamu/internal/secrets"
	"randamu/internal/store"
)

type failureRecord struct {
	id      uuid.UUID
	until   time.Time
	message string
}

type fakeStore struct {
	claimed      domain.ClaimedKey
	claimErr     error
	providerSeen uuid.UUID
	byID         domain.ClaimedKey
	byIDErr      error
	lastExclude  []uuid.UUID
	successes    []uuid.UUID
	failures     []failureRecord
	invalids     []uuid.UUID
	providers    map[uuid.UUID]domain.Provider
	routes       map[string]domain.ResourceRoute
	remembered   map[string]uuid.UUID
	forgotten    []string
	quotaHits    []uuid.UUID
}

func (f *fakeStore) ClaimKey(_ context.Context, providerID uuid.UUID, exclude []uuid.UUID) (domain.ClaimedKey, error) {
	f.providerSeen = providerID
	f.lastExclude = exclude
	return f.claimed, f.claimErr
}

func (f *fakeStore) ClaimKeyByID(_ context.Context, _ uuid.UUID) (domain.ClaimedKey, error) {
	return f.byID, f.byIDErr
}

func (f *fakeStore) MarkKeySuccess(_ context.Context, id uuid.UUID) error {
	f.successes = append(f.successes, id)
	return nil
}

func (f *fakeStore) MarkKeyFailure(_ context.Context, id uuid.UUID, until time.Time, message string) error {
	f.failures = append(f.failures, failureRecord{id: id, until: until, message: message})
	return nil
}

func (f *fakeStore) MarkKeyInvalid(_ context.Context, id uuid.UUID, _ string) error {
	f.invalids = append(f.invalids, id)
	return nil
}

func (f *fakeStore) GetProvider(_ context.Context, id uuid.UUID) (domain.Provider, error) {
	if p, ok := f.providers[id]; ok {
		return p, nil
	}
	return domain.Provider{}, store.ErrNotFound
}

func (f *fakeStore) ResourceRoute(_ context.Context, name string) (domain.ResourceRoute, error) {
	if route, ok := f.routes[name]; ok {
		return route, nil
	}
	return domain.ResourceRoute{}, store.ErrNotFound
}

func (f *fakeStore) RememberResource(_ context.Context, name string, keyID uuid.UUID) error {
	if f.remembered == nil {
		f.remembered = map[string]uuid.UUID{}
	}
	f.remembered[name] = keyID
	return nil
}

func (f *fakeStore) ForgetResource(_ context.Context, name string) error {
	f.forgotten = append(f.forgotten, name)
	return nil
}

func (f *fakeStore) RecordQuotaHit(_ context.Context, id uuid.UUID) error {
	f.quotaHits = append(f.quotaHits, id)
	return nil
}

func testBox(t *testing.T) *secrets.Box {
	t.Helper()
	box, err := secrets.New(bytes.Repeat([]byte{9}, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func encrypted(t *testing.T, box *secrets.Box, key string) []byte {
	t.Helper()
	ct, err := box.Encrypt([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	return ct
}

func TestAcquireDecryptsKeyForProvider(t *testing.T) {
	box := testBox(t)
	id, providerID := uuid.New(), uuid.New()
	provider := domain.Provider{ID: providerID, Name: "groq", Kind: domain.ProviderOpenAI}
	fs := &fakeStore{claimed: domain.ClaimedKey{ID: id, ProviderID: providerID, Ciphertext: encrypted(t, box, "groq-key-1")}}
	p := New(fs, box, nil, 0, 0)

	route, err := p.Acquire(context.Background(), provider, nil)
	if err != nil {
		t.Fatal(err)
	}
	if route.Key.ID != id || route.Key.APIKey != "groq-key-1" || route.Key.ProviderID != providerID {
		t.Fatalf("got %+v", route)
	}
	if route.Provider.Name != "groq" || route.Provider.Kind != domain.ProviderOpenAI {
		t.Fatalf("provider = %+v", route.Provider)
	}
	if fs.providerSeen != providerID {
		t.Fatalf("claim was not scoped to the provider: %v", fs.providerSeen)
	}
}

func TestAcquireNoKeys(t *testing.T) {
	box := testBox(t)
	fs := &fakeStore{claimErr: store.ErrNotFound}
	p := New(fs, box, nil, 0, 0)
	if _, err := p.Acquire(context.Background(), domain.Provider{ID: uuid.New()}, nil); !errors.Is(err, ErrNoKeys) {
		t.Fatalf("err = %v, want ErrNoKeys", err)
	}
}

func TestAcquirePassesExclusions(t *testing.T) {
	box := testBox(t)
	id1, id2 := uuid.New(), uuid.New()
	fs := &fakeStore{claimed: domain.ClaimedKey{ID: uuid.New(), Ciphertext: encrypted(t, box, "k")}}
	p := New(fs, box, nil, 0, 0)
	if _, err := p.Acquire(context.Background(), domain.Provider{ID: uuid.New()}, []uuid.UUID{id1, id2}); err != nil {
		t.Fatal(err)
	}
	if len(fs.lastExclude) != 2 || fs.lastExclude[0] != id1 || fs.lastExclude[1] != id2 {
		t.Fatalf("exclusions = %v", fs.lastExclude)
	}
}

func TestAcquireUndecryptableKeyIsInvalidated(t *testing.T) {
	box := testBox(t)
	id := uuid.New()
	fs := &fakeStore{claimed: domain.ClaimedKey{ID: id, Ciphertext: []byte("garbage")}}
	p := New(fs, box, nil, 0, 0)
	if _, err := p.Acquire(context.Background(), domain.Provider{ID: uuid.New()}, nil); err == nil {
		t.Fatal("expected error")
	}
	if len(fs.invalids) != 1 || fs.invalids[0] != id {
		t.Fatalf("invalids = %v", fs.invalids)
	}
}

func TestReportFailureCooldowns(t *testing.T) {
	now := time.Now()
	box := testBox(t)
	id := uuid.New()

	t.Run("429 uses retry-after", func(t *testing.T) {
		fs := &fakeStore{}
		New(fs, box, nil, time.Minute, 5*time.Second).ReportFailure(context.Background(), id, 429, 90*time.Second, "quota")
		if len(fs.failures) != 1 {
			t.Fatalf("failures = %v", fs.failures)
		}
		if d := fs.failures[0].until.Sub(now); d < 85*time.Second || d > 95*time.Second {
			t.Fatalf("cooldown = %v, want ~90s", d)
		}
	})

	t.Run("429 has a minimum", func(t *testing.T) {
		fs := &fakeStore{}
		New(fs, box, nil, time.Minute, 5*time.Second).ReportFailure(context.Background(), id, 429, time.Second, "quota")
		if d := fs.failures[0].until.Sub(now); d < 55*time.Second || d > 65*time.Second {
			t.Fatalf("cooldown = %v, want ~60s", d)
		}
	})

	t.Run("429 is capped", func(t *testing.T) {
		fs := &fakeStore{}
		New(fs, box, nil, time.Minute, 5*time.Second).ReportFailure(context.Background(), id, 429, time.Hour, "quota")
		if d := fs.failures[0].until.Sub(now); d > 16*time.Minute {
			t.Fatalf("cooldown = %v, want <= 15m", d)
		}
	})

	t.Run("403 uses normal cooldown", func(t *testing.T) {
		fs := &fakeStore{}
		New(fs, box, nil, time.Minute, 5*time.Second).ReportFailure(context.Background(), id, 403, 0, "forbidden")
		if d := fs.failures[0].until.Sub(now); d < 55*time.Second || d > 65*time.Second {
			t.Fatalf("cooldown = %v, want ~60s", d)
		}
	})

	t.Run("5xx uses short cooldown", func(t *testing.T) {
		fs := &fakeStore{}
		New(fs, box, nil, time.Minute, 5*time.Second).ReportFailure(context.Background(), id, 503, 0, "unavailable")
		if d := fs.failures[0].until.Sub(now); d < 4*time.Second || d > 6*time.Second {
			t.Fatalf("cooldown = %v, want ~5s", d)
		}
	})

	t.Run("401 invalidates", func(t *testing.T) {
		fs := &fakeStore{}
		New(fs, box, nil, time.Minute, 5*time.Second).ReportFailure(context.Background(), id, 401, 0, "bad key")
		if len(fs.invalids) != 1 || fs.invalids[0] != id {
			t.Fatalf("invalids = %v", fs.invalids)
		}
		if len(fs.failures) != 0 {
			t.Fatalf("failures = %v", fs.failures)
		}
	})

	t.Run("400 is ignored", func(t *testing.T) {
		fs := &fakeStore{}
		New(fs, box, nil, time.Minute, 5*time.Second).ReportFailure(context.Background(), id, 400, 0, "bad request")
		if len(fs.failures) != 0 || len(fs.invalids) != 0 {
			t.Fatalf("unexpected reports: %v %v", fs.failures, fs.invalids)
		}
	})
}

func TestReportSuccess(t *testing.T) {
	box := testBox(t)
	id := uuid.New()
	fs := &fakeStore{}
	New(fs, box, nil, 0, 0).ReportSuccess(context.Background(), id)
	if len(fs.successes) != 1 || fs.successes[0] != id {
		t.Fatalf("successes = %v", fs.successes)
	}
}

func TestStickyKey(t *testing.T) {
	box := testBox(t)
	id, providerID := uuid.New(), uuid.New()
	fs := &fakeStore{
		routes:    map[string]domain.ResourceRoute{"files/abc": {ResourceName: "files/abc", UpstreamKeyID: id}},
		byID:      domain.ClaimedKey{ID: id, ProviderID: providerID, Ciphertext: encrypted(t, box, "sticky-key")},
		providers: map[uuid.UUID]domain.Provider{providerID: {ID: providerID, Name: "gemini", Kind: domain.ProviderGemini}},
	}
	p := New(fs, box, nil, 0, 0)

	route, ok := p.StickyKey(context.Background(), "files/abc")
	if !ok || route.Key.ID != id || route.Key.APIKey != "sticky-key" || route.Provider.ID != providerID {
		t.Fatalf("got %+v ok=%v", route, ok)
	}

	if _, ok := p.StickyKey(context.Background(), "files/unknown"); ok {
		t.Fatal("unknown file must not be sticky")
	}
}

func TestStickyKeyFallsBackWhenUnhealthy(t *testing.T) {
	box := testBox(t)
	fs := &fakeStore{
		routes:  map[string]domain.ResourceRoute{"files/abc": {ResourceName: "files/abc", UpstreamKeyID: uuid.New()}},
		byIDErr: store.ErrNotFound,
	}
	p := New(fs, box, nil, 0, 0)
	if _, ok := p.StickyKey(context.Background(), "files/abc"); ok {
		t.Fatal("unhealthy key must not be returned")
	}
}

func TestResourceRouteBookkeeping(t *testing.T) {
	box := testBox(t)
	fs := &fakeStore{}
	p := New(fs, box, nil, 0, 0)
	id := uuid.New()
	p.RememberResource(context.Background(), "files/x", id)
	if fs.remembered["files/x"] != id {
		t.Fatalf("remembered = %v", fs.remembered)
	}
	p.ForgetResource(context.Background(), "files/x")
	if len(fs.forgotten) != 1 || fs.forgotten[0] != "files/x" {
		t.Fatalf("forgotten = %v", fs.forgotten)
	}
}
