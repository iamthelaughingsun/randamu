package pool

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"randomu/internal/domain"
	"randomu/internal/secrets"
	"randomu/internal/store"
)

type failureRecord struct {
	id      uuid.UUID
	until   time.Time
	message string
}

type fakeStore struct {
	claimed     domain.ClaimedKey
	claimErr    error
	byID        domain.ClaimedKey
	byIDErr     error
	lastExclude []uuid.UUID
	successes   []uuid.UUID
	failures    []failureRecord
	invalids    []uuid.UUID
	routes      map[string]domain.FileRoute
	remembered  map[string]uuid.UUID
	forgotten   []string
}

func (f *fakeStore) ClaimGeminiKey(_ context.Context, exclude []uuid.UUID) (domain.ClaimedKey, error) {
	f.lastExclude = exclude
	return f.claimed, f.claimErr
}

func (f *fakeStore) ClaimGeminiKeyByID(_ context.Context, _ uuid.UUID) (domain.ClaimedKey, error) {
	return f.byID, f.byIDErr
}

func (f *fakeStore) MarkGeminiKeySuccess(_ context.Context, id uuid.UUID) error {
	f.successes = append(f.successes, id)
	return nil
}

func (f *fakeStore) MarkGeminiKeyFailure(_ context.Context, id uuid.UUID, until time.Time, message string) error {
	f.failures = append(f.failures, failureRecord{id: id, until: until, message: message})
	return nil
}

func (f *fakeStore) MarkGeminiKeyInvalid(_ context.Context, id uuid.UUID, _ string) error {
	f.invalids = append(f.invalids, id)
	return nil
}

func (f *fakeStore) FileRoute(_ context.Context, name string) (domain.FileRoute, error) {
	if route, ok := f.routes[name]; ok {
		return route, nil
	}
	return domain.FileRoute{}, store.ErrNotFound
}

func (f *fakeStore) RememberFile(_ context.Context, name string, keyID uuid.UUID) error {
	if f.remembered == nil {
		f.remembered = map[string]uuid.UUID{}
	}
	f.remembered[name] = keyID
	return nil
}

func (f *fakeStore) ForgetFile(_ context.Context, name string) error {
	f.forgotten = append(f.forgotten, name)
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

func TestAcquireDecryptsKey(t *testing.T) {
	box := testBox(t)
	id := uuid.New()
	fs := &fakeStore{claimed: domain.ClaimedKey{ID: id, Ciphertext: encrypted(t, box, "gemini-key-1")}}
	p := New(fs, box, nil, 0, 0)

	key, err := p.Acquire(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if key.ID != id || key.APIKey != "gemini-key-1" {
		t.Fatalf("got %+v", key)
	}
}

func TestAcquireNoKeys(t *testing.T) {
	box := testBox(t)
	fs := &fakeStore{claimErr: store.ErrNotFound}
	p := New(fs, box, nil, 0, 0)
	if _, err := p.Acquire(context.Background(), nil); !errors.Is(err, ErrNoKeys) {
		t.Fatalf("err = %v, want ErrNoKeys", err)
	}
}

func TestAcquirePassesExclusions(t *testing.T) {
	box := testBox(t)
	id1, id2 := uuid.New(), uuid.New()
	fs := &fakeStore{claimed: domain.ClaimedKey{ID: uuid.New(), Ciphertext: encrypted(t, box, "k")}}
	p := New(fs, box, nil, 0, 0)
	if _, err := p.Acquire(context.Background(), []uuid.UUID{id1, id2}); err != nil {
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
	if _, err := p.Acquire(context.Background(), nil); err == nil {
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
	id := uuid.New()
	fs := &fakeStore{
		routes: map[string]domain.FileRoute{"files/abc": {FileName: "files/abc", GeminiKeyID: id}},
		byID:   domain.ClaimedKey{ID: id, Ciphertext: encrypted(t, box, "sticky-key")},
	}
	p := New(fs, box, nil, 0, 0)

	key, ok := p.StickyKey(context.Background(), "files/abc")
	if !ok || key.ID != id || key.APIKey != "sticky-key" {
		t.Fatalf("got %+v ok=%v", key, ok)
	}

	if _, ok := p.StickyKey(context.Background(), "files/unknown"); ok {
		t.Fatal("unknown file must not be sticky")
	}
}

func TestStickyKeyFallsBackWhenUnhealthy(t *testing.T) {
	box := testBox(t)
	fs := &fakeStore{
		routes:  map[string]domain.FileRoute{"files/abc": {FileName: "files/abc", GeminiKeyID: uuid.New()}},
		byIDErr: store.ErrNotFound,
	}
	p := New(fs, box, nil, 0, 0)
	if _, ok := p.StickyKey(context.Background(), "files/abc"); ok {
		t.Fatal("unhealthy key must not be returned")
	}
}

func TestFileRouteBookkeeping(t *testing.T) {
	box := testBox(t)
	fs := &fakeStore{}
	p := New(fs, box, nil, 0, 0)
	id := uuid.New()
	p.RememberFile(context.Background(), "files/x", id)
	if fs.remembered["files/x"] != id {
		t.Fatalf("remembered = %v", fs.remembered)
	}
	p.ForgetFile(context.Background(), "files/x")
	if len(fs.forgotten) != 1 || fs.forgotten[0] != "files/x" {
		t.Fatalf("forgotten = %v", fs.forgotten)
	}
}
