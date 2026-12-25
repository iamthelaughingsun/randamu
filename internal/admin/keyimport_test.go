package admin

import (
	"testing"

	"github.com/google/uuid"

	"randamu/internal/domain"
)

func testProviders() []domain.Provider {
	return []domain.Provider{
		{ID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Name: "gemini", Kind: "gemini"},
		{ID: uuid.MustParse("22222222-2222-2222-2222-222222222222"), Name: "groq", Kind: "openai"},
	}
}

func TestParseImportTXT(t *testing.T) {
	providers := testProviders()
	def := providers[1].ID
	content := "# comment\n\ngsk_key_one\ngroq:gsk_key_two\n\ngsk_key_one\n"
	items, errs, err := parseImportKeys("txt", content, &def, providers)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(items) != 3 {
		t.Fatalf("want 3 items (duplicates handled by store), got %d", len(items))
	}
	if items[0].ProviderID != def || items[0].APIKey != "gsk_key_one" {
		t.Fatalf("unexpected item 0: %+v", items[0])
	}
	if items[1].APIKey != "gsk_key_two" {
		t.Fatalf("unexpected provider-prefixed key: %q", items[1].APIKey)
	}
	if _, _, err := parseImportKeys("txt", "gsk_key", nil, providers); err == nil {
		t.Fatal("txt import without provider_id must fail")
	}
}

func TestParseImportCSV(t *testing.T) {
	providers := testProviders()
	content := "provider;api_key;label;daily_tokens\n" +
		"gemini;AIza_one;\"daily, key\";5000\n" +
		"22222222-2222-2222-2222-222222222222;gsk_two;groq key;\n" +
		"unknown;key_three;;\n" +
		"gemini;;missing key;\n"
	items, errs, err := parseImportKeys("csv", content, nil, providers)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("want 2 valid items, got %d: %+v", len(items), items)
	}
	if items[0].ProviderID != providers[0].ID || items[0].Label != "daily, key" || items[0].DailyTokens != 5000 {
		t.Fatalf("unexpected item 0: %+v", items[0])
	}
	if items[1].ProviderID != providers[1].ID || items[1].APIKey != "gsk_two" {
		t.Fatalf("unexpected item 1: %+v", items[1])
	}
	if len(errs) != 2 {
		t.Fatalf("want 2 errors, got %v", errs)
	}
	for _, e := range errs {
		if e.Message == "key_three" || e.Message == "missing key" {
			t.Fatalf("error leaks credential: %+v", e)
		}
	}
}

func TestParseImportJSON(t *testing.T) {
	providers := testProviders()
	content := `{"keys":[
		{"provider":"gemini","api_key":"AIza_one","label":"g","daily_tokens":100},
		{"provider_id":"22222222-2222-2222-2222-222222222222","key":"gsk_two"},
		{"provider":"nope","api_key":"x"}
	]}`
	items, errs, err := parseImportKeys("json", content, nil, providers)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].DailyTokens != 100 || items[1].ProviderID != providers[1].ID {
		t.Fatalf("unexpected items: %+v", items)
	}
	if len(errs) != 1 {
		t.Fatalf("want 1 error, got %v", errs)
	}
}

func TestParseImportJSONLines(t *testing.T) {
	providers := testProviders()
	content := "{\"provider\":\"groq\",\"api_key\":\"gsk_one\"}\n{\"provider\":\"gemini\",\"api_key\":\"AIza_two\"}\n"
	items, errs, err := parseImportKeys("auto", content, nil, providers)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || len(errs) != 0 {
		t.Fatalf("items=%+v errs=%+v", items, errs)
	}
}

func TestDetectImportFormat(t *testing.T) {
	cases := map[string]string{
		"AIza_abc\ngsk_def":                       "txt",
		"provider_id,api_key\nx,y":                "csv",
		`[{"provider":"gemini","api_key":"abc"}]`: "json",
		`{"provider":"groq","api_key":"abc"}`:     "json",
	}
	for content, want := range cases {
		if got := detectImportFormat(content); got != want {
			t.Errorf("detect(%q)=%q want %q", content, got, want)
		}
	}
}

func TestCSVTextNeutralizesFormulas(t *testing.T) {
	if got := csvText("=cmd()"); got != "'=cmd()" {
		t.Fatalf("got %q", got)
	}
	if got := csvText("normal"); got != "normal" {
		t.Fatalf("got %q", got)
	}
}
