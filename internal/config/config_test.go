package config

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"log/slog"
	"strings"
	"testing"
	"time"
)

var allEnv = []string{
	"RANDOMU_ADDR", "RANDOMU_DATABASE_URL", "RANDOMU_ADMIN_TOKEN",
	"RANDOMU_ENCRYPTION_KEY", "RANDOMU_UPSTREAM_BASE", "RANDOMU_LOG_LEVEL",
	"RANDOMU_MAX_ATTEMPTS", "RANDOMU_MAX_BODY_BYTES", "RANDOMU_SPOOL_MEMORY_BYTES",
	"RANDOMU_KEY_COOLDOWN", "RANDOMU_KEY_SHORT_COOLDOWN", "RANDOMU_UPSTREAM_TIMEOUT",
	"RANDOMU_SHUTDOWN_TIMEOUT", "RANDOMU_RATE_LIMIT_RPM", "RANDOMU_AUDIT_BUFFER",
}

func clearEnv(t *testing.T) {
	t.Helper()
	for _, name := range allEnv {
		t.Setenv(name, "")
	}
}

func TestDefaults(t *testing.T) {
	clearEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if cfg.UpstreamBase != "https://generativelanguage.googleapis.com" {
		t.Errorf("UpstreamBase = %q", cfg.UpstreamBase)
	}
	if cfg.MaxAttempts != 3 {
		t.Errorf("MaxAttempts = %d", cfg.MaxAttempts)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v", cfg.LogLevel)
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate should fail without database URL, admin token and encryption key")
	}
}

func TestParsesValues(t *testing.T) {
	clearEnv(t)
	t.Setenv("RANDOMU_MAX_BODY_BYTES", "64MiB")
	t.Setenv("RANDOMU_SPOOL_MEMORY_BYTES", "1MiB")
	t.Setenv("RANDOMU_KEY_COOLDOWN", "90s")
	t.Setenv("RANDOMU_LOG_LEVEL", "debug")
	t.Setenv("RANDOMU_MAX_ATTEMPTS", "5")
	t.Setenv("RANDOMU_RATE_LIMIT_RPM", "120")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxBodyBytes != 64<<20 || cfg.SpoolMemory != 1<<20 {
		t.Errorf("byte sizes = %d/%d", cfg.MaxBodyBytes, cfg.SpoolMemory)
	}
	if cfg.KeyCooldown != 90*time.Second {
		t.Errorf("KeyCooldown = %v", cfg.KeyCooldown)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v", cfg.LogLevel)
	}
	if cfg.MaxAttempts != 5 || cfg.RateLimitRPM != 120 {
		t.Errorf("MaxAttempts/RateLimitRPM = %d/%d", cfg.MaxAttempts, cfg.RateLimitRPM)
	}
}

func TestEncryptionKeyFormats(t *testing.T) {
	key := bytes.Repeat([]byte{0xab}, 32)
	inputs := []string{
		hex.EncodeToString(key),
		base64.StdEncoding.EncodeToString(key),
		base64.RawURLEncoding.EncodeToString(key),
	}
	for _, in := range inputs {
		clearEnv(t)
		t.Setenv("RANDOMU_ENCRYPTION_KEY", in)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load(%q): %v", in, err)
		}
		if !bytes.Equal(cfg.EncryptionKey, key) {
			t.Errorf("Load(%q) = %x", in, cfg.EncryptionKey)
		}
	}
}

func TestInvalidValues(t *testing.T) {
	cases := map[string]string{
		"RANDOMU_MAX_ATTEMPTS":   "many",
		"RANDOMU_MAX_BODY_BYTES": "12XB",
		"RANDOMU_KEY_COOLDOWN":   "soon",
		"RANDOMU_LOG_LEVEL":      "loud",
		"RANDOMU_ENCRYPTION_KEY": "not-a-key",
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(name, value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load with %s=%q should fail", name, value)
			}
		})
	}
}

func TestSpoolMemoryCappedByMaxBody(t *testing.T) {
	clearEnv(t)
	t.Setenv("RANDOMU_MAX_BODY_BYTES", "1MiB")
	t.Setenv("RANDOMU_SPOOL_MEMORY_BYTES", "100MiB")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SpoolMemory != 1<<20 {
		t.Errorf("SpoolMemory = %d, want 1MiB", cfg.SpoolMemory)
	}
}

func TestValidate(t *testing.T) {
	clearEnv(t)
	t.Setenv("RANDOMU_DATABASE_URL", "postgres://localhost/randomu")
	t.Setenv("RANDOMU_ADMIN_TOKEN", "token")
	t.Setenv("RANDOMU_ENCRYPTION_KEY", strings.Repeat("00", 32))
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}
