package userapi

import "testing"

func TestGuideIssuerRequiresOfficialOrigin(t *testing.T) {
	for base, want := range map[string]string{
		"https://generativelanguage.googleapis.com/v1beta/openai/": "gemini",
		"https://API.GROQ.COM:443/openai/v1":                       "groq",
		"https://api.groq.com.example.org":                         "",
		"https://api.groq.com@proxy.example":                       "",
		"https://gateway.example/https://api.groq.com":             "",
		"https://api.groq.com:8080":                                "",
		"http://generativelanguage.googleapis.com":                 "",
	} {
		if got := guideID(base); got != want {
			t.Errorf("guideID(%q) = %q, want %q", base, got, want)
		}
	}
}
