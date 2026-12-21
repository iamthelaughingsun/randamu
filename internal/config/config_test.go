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
	"RANDAMU_ADDR", "RANDAMU_DATABASE_URL", "RANDAMU_ADMIN_TOKEN",
	"RANDAMU_ENCRYPTION_KEY", "RANDAMU_UPSTREAM_BASE", "RANDAMU_LOG_LEVEL",
	"RANDAMU_MAX_ATTEMPTS", "RANDAMU_MAX_BODY_BYTES", "RANDAMU_SPOOL_MEMORY_BYTES",
	"RANDAMU_KEY_COOLDOWN", "RANDAMU_KEY_SHORT_COOLDOWN", "RANDAMU_UPSTREAM_TIMEOUT",
	"RANDAMU_SHUTDOWN_TIMEOUT", "RANDAMU_RATE_LIMIT_RPM", "RANDAMU_AUDIT_BUFFER",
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
	t.Setenv("RANDAMU_MAX_BODY_BYTES", "64MiB")
	t.Setenv("RANDAMU_SPOOL_MEMORY_BYTES", "1MiB")
	t.Setenv("RANDAMU_KEY_COOLDOWN", "90s")
	t.Setenv("RANDAMU_LOG_LEVEL", "debug")
	t.Setenv("RANDAMU_MAX_ATTEMPTS", "5")
	t.Setenv("RANDAMU_RATE_LIMIT_RPM", "120")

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
		t.Setenv("RANDAMU_ENCRYPTION_KEY", in)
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
		"RANDAMU_MAX_ATTEMPTS":   "many",
		"RANDAMU_MAX_BODY_BYTES": "12XB",
		"RANDAMU_KEY_COOLDOWN":   "soon",
		"RANDAMU_LOG_LEVEL":      "loud",
		"RANDAMU_ENCRYPTION_KEY": "not-a-key",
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
	t.Setenv("RANDAMU_MAX_BODY_BYTES", "1MiB")
	t.Setenv("RANDAMU_SPOOL_MEMORY_BYTES", "100MiB")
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
	t.Setenv("RANDAMU_DATABASE_URL", "postgres://localhost/randamu")
	t.Setenv("RANDAMU_ADMIN_TOKEN", "token")
	t.Setenv("RANDAMU_ENCRYPTION_KEY", strings.Repeat("00", 32))
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}
