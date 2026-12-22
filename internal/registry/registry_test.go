package registry

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

type fakeStore struct {
	providers []domain.Provider
	err       error
	calls     int
}

func (f *fakeStore) ListProviders(context.Context) ([]domain.Provider, error) {
	f.calls++
	return f.providers, f.err
}

func testProviders() []domain.Provider {
	geminiID, groqID, localID := uuid.New(), uuid.New(), uuid.New()
	return []domain.Provider{
		{ID: geminiID, Name: "gemini", Kind: domain.ProviderGemini, BaseURL: "https://generativelanguage.googleapis.com", Enabled: true},
		{ID: groqID, Name: "groq", Kind: domain.ProviderOpenAI, BaseURL: "https://api.groq.com", PathPrefix: "/openai/v1", Enabled: true},
		{ID: localID, Name: "local", Kind: domain.ProviderOpenAI, BaseURL: "http://vllm:8000", PathPrefix: "/v1", Enabled: false},
	}
}

func TestResolveRoutesByPath(t *testing.T) {
	fs := &fakeStore{providers: testProviders()}
	r := New(fs, 0)
	ctx := context.Background()

	t.Run("gemini is the default", func(t *testing.T) {
		provider, path, ok := r.Resolve(ctx, "/v1beta/models/gemini-2.5-pro:generateContent")
		if !ok || provider.Kind != domain.ProviderGemini ||
			path != "/v1beta/models/gemini-2.5-pro:generateContent" {
			t.Fatalf("provider=%+v path=%q ok=%v", provider, path, ok)
		}
	})

	t.Run("openai provider strips its prefix", func(t *testing.T) {
		provider, path, ok := r.Resolve(ctx, "/openai/groq/chat/completions")
		if !ok || provider.Name != "groq" || path != "/chat/completions" {
			t.Fatalf("provider=%+v path=%q ok=%v", provider, path, ok)
		}
	})

	t.Run("openai provider without a version prefix", func(t *testing.T) {
		_, path, ok := r.Resolve(ctx, "/openai/groq/v1/chat/completions")
		if !ok || path != "/v1/chat/completions" {
			t.Fatalf("path=%q ok=%v", path, ok)
		}
	})

	t.Run("bare provider path maps to root", func(t *testing.T) {
		_, path, ok := r.Resolve(ctx, "/openai/groq")
		if !ok || path != "/" {
			t.Fatalf("path=%q ok=%v", path, ok)
		}
	})

	t.Run("unknown provider is not found", func(t *testing.T) {
		if _, _, ok := r.Resolve(ctx, "/openai/nope/v1/chat/completions"); ok {
			t.Fatal("unknown provider must not resolve")
		}
	})

	t.Run("disabled provider is not found", func(t *testing.T) {
		if _, _, ok := r.Resolve(ctx, "/openai/local/v1/chat/completions"); ok {
			t.Fatal("disabled provider must not resolve")
		}
	})
}

func TestResolveCaches(t *testing.T) {
	fs := &fakeStore{providers: testProviders()}
	r := New(fs, 60*1e9) // one minute
	ctx := context.Background()
	for range 5 {
		r.Resolve(ctx, "/v1beta/models")
	}
	if fs.calls != 1 {
		t.Fatalf("store calls = %d, want a single load", fs.calls)
	}
	r.Invalidate()
	r.Resolve(ctx, "/v1beta/models")
	if fs.calls != 2 {
		t.Fatalf("store calls = %d after invalidate, want 2", fs.calls)
	}
}

func TestResolveKeepsStaleListOnStoreError(t *testing.T) {
	fs := &fakeStore{providers: testProviders()}
	r := New(fs, 60*1e9)
	ctx := context.Background()
	if _, _, ok := r.Resolve(ctx, "/v1beta/models"); !ok {
		t.Fatal("initial resolve failed")
	}

	fs.err = errors.New("database down")
	r.Invalidate()
	if provider, _, ok := r.Resolve(ctx, "/v1beta/models"); !ok || provider.Kind != domain.ProviderGemini {
		t.Fatalf("stale list must keep serving: provider=%+v ok=%v", provider, ok)
	}
}

func TestResolveWithoutGeminiProvider(t *testing.T) {
	fs := &fakeStore{providers: []domain.Provider{
		{ID: uuid.New(), Name: "groq", Kind: domain.ProviderOpenAI, Enabled: true},
	}}
	r := New(fs, 0)
	if _, _, ok := r.Resolve(context.Background(), "/v1beta/models"); ok {
		t.Fatal("no gemini provider means native paths are unroutable")
	}
}
