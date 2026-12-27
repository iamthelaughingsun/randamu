package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// AgentSettings are the admin-editable generation options. Field set matches
// the previous agent console contract; unknown fields are rejected.
type AgentSettings struct {
	Model         string  `json:"model"`
	Provider      string  `json:"provider"`
	MaxTokens     int     `json:"max_tokens"`
	ContextWindow int     `json:"context_window"`
	Temperature   float64 `json:"temperature"`
	Iterations    int     `json:"iterations"`
	Sandbox       bool    `json:"sandbox"`
}

var (
	modelPattern    = regexp.MustCompile(`^[a-zA-Z0-9._:/-]+$`)
	providerPattern = regexp.MustCompile(`^([a-zA-Z0-9_-]+)?$`)
)

func defaultSettings(model string) AgentSettings {
	return AgentSettings{
		Model:         model,
		Provider:      "",
		MaxTokens:     4096,
		ContextWindow: 128000,
		Temperature:   0.2,
		Iterations:    30,
		Sandbox:       true,
	}
}

// validate mirrors the agent console validation rules. The returned error is
// safe to log; API handlers answer with a generic message.
func (s AgentSettings) validate() error {
	if s.Model == "" || len(s.Model) > 160 || !modelPattern.MatchString(s.Model) {
		return fmt.Errorf("invalid model")
	}
	if len(s.Provider) > 80 || !providerPattern.MatchString(s.Provider) {
		return fmt.Errorf("invalid provider")
	}
	if s.MaxTokens < 128 || s.MaxTokens > 131072 {
		return fmt.Errorf("invalid max_tokens")
	}
	if s.ContextWindow < 1024 || s.ContextWindow > 2000000 {
		return fmt.Errorf("invalid context_window")
	}
	if s.Temperature < 0 || s.Temperature > 2 {
		return fmt.Errorf("invalid temperature")
	}
	if s.Iterations < 1 || s.Iterations > 60 {
		return fmt.Errorf("invalid iterations")
	}
	if s.MaxTokens >= s.ContextWindow {
		return fmt.Errorf("max_tokens must fit context")
	}
	return nil
}

// parseSettings decodes a PUT payload into defaults, rejecting unknown fields.
func parseSettings(data []byte, model string) (AgentSettings, error) {
	out := defaultSettings(model)
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return AgentSettings{}, err
	}
	if dec.More() {
		return AgentSettings{}, fmt.Errorf("trailing data")
	}
	if err := out.validate(); err != nil {
		return AgentSettings{}, err
	}
	return out, nil
}

type settingsStore struct {
	mu   sync.RWMutex
	path string
	cur  AgentSettings
}

func newSettingsStore(dataDir, model string) (*settingsStore, error) {
	st := &settingsStore{path: filepath.Join(dataDir, "settings.json"), cur: defaultSettings(model)}
	data, err := os.ReadFile(st.path)
	if err == nil {
		loaded, err := parseSettings(data, model)
		if err == nil {
			st.cur = loaded
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return st, nil
}

func (s *settingsStore) Get() AgentSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur
}

func (s *settingsStore) Set(next AgentSettings) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	s.mu.Lock()
	s.cur = next
	s.mu.Unlock()
	return nil
}

// llmBaseFor resolves the gateway base URL for the configured provider.
// Only the path of the configured gateway is changed; host stays fixed.
func llmBaseFor(base, provider string) string {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return strings.TrimRight(base, "/")
	}
	if provider == "gemini" {
		return replaceURLPath(base, "/v1beta/openai")
	}
	return replaceURLPath(base, "/openai/"+provider)
}

func replaceURLPath(raw, path string) string {
	raw = strings.TrimRight(raw, "/")
	if idx := strings.Index(raw, "://"); idx >= 0 {
		rest := raw[idx+3:]
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			return raw[:idx+3+slash] + path
		}
		return raw + path
	}
	return path
}
