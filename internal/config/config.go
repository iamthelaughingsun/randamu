// Package config loads randomu settings from the environment.
package config

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"randomu/internal/secrets"
)

// Config is the complete runtime configuration.
type Config struct {
	Addr             string
	DatabaseURL      string
	AdminToken       string
	EncryptionKey    []byte
	UpstreamBase     string
	LogLevel         slog.Level
	MaxAttempts      int
	MaxBodyBytes     int64
	SpoolMemory      int64
	KeyCooldown      time.Duration
	KeyShortCooldown time.Duration
	UpstreamTimeout  time.Duration
	ShutdownTimeout  time.Duration
	RateLimitRPM     int
	AuditBuffer      int
}

// Load reads configuration from the environment. Malformed values are an
// error; missing required values are reported by Validate.
func Load() (Config, error) {
	cfg := Config{
		Addr:             env("RANDOMU_ADDR", ":8080"),
		DatabaseURL:      os.Getenv("RANDOMU_DATABASE_URL"),
		AdminToken:       os.Getenv("RANDOMU_ADMIN_TOKEN"),
		UpstreamBase:     env("RANDOMU_UPSTREAM_BASE", "https://generativelanguage.googleapis.com"),
		MaxAttempts:      3,
		MaxBodyBytes:     512 << 20, // 512 MiB
		SpoolMemory:      8 << 20,   // 8 MiB
		KeyCooldown:      60 * time.Second,
		KeyShortCooldown: 10 * time.Second,
		UpstreamTimeout:  10 * time.Minute,
		ShutdownTimeout:  30 * time.Second,
		RateLimitRPM:     0,
		AuditBuffer:      4096,
	}

	rawKey := os.Getenv("RANDOMU_ENCRYPTION_KEY")
	if rawKey != "" {
		key, err := parseKey(rawKey)
		if err != nil {
			return Config{}, err
		}
		cfg.EncryptionKey = key
	}

	level, err := parseLevel(env("RANDOMU_LOG_LEVEL", "info"))
	if err != nil {
		return Config{}, err
	}
	cfg.LogLevel = level

	var errs []error
	if cfg.MaxAttempts, err = envInt("RANDOMU_MAX_ATTEMPTS", cfg.MaxAttempts); err != nil {
		errs = append(errs, err)
	}
	if cfg.MaxBodyBytes, err = envBytes("RANDOMU_MAX_BODY_BYTES", cfg.MaxBodyBytes); err != nil {
		errs = append(errs, err)
	}
	if cfg.SpoolMemory, err = envBytes("RANDOMU_SPOOL_MEMORY_BYTES", cfg.SpoolMemory); err != nil {
		errs = append(errs, err)
	}
	if cfg.KeyCooldown, err = envDuration("RANDOMU_KEY_COOLDOWN", cfg.KeyCooldown); err != nil {
		errs = append(errs, err)
	}
	if cfg.KeyShortCooldown, err = envDuration("RANDOMU_KEY_SHORT_COOLDOWN", cfg.KeyShortCooldown); err != nil {
		errs = append(errs, err)
	}
	if cfg.UpstreamTimeout, err = envDuration("RANDOMU_UPSTREAM_TIMEOUT", cfg.UpstreamTimeout); err != nil {
		errs = append(errs, err)
	}
	if cfg.ShutdownTimeout, err = envDuration("RANDOMU_SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout); err != nil {
		errs = append(errs, err)
	}
	if cfg.RateLimitRPM, err = envInt("RANDOMU_RATE_LIMIT_RPM", cfg.RateLimitRPM); err != nil {
		errs = append(errs, err)
	}
	if cfg.AuditBuffer, err = envInt("RANDOMU_AUDIT_BUFFER", cfg.AuditBuffer); err != nil {
		errs = append(errs, err)
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	if cfg.MaxAttempts < 1 {
		return Config{}, errors.New("RANDOMU_MAX_ATTEMPTS must be >= 1")
	}
	if cfg.SpoolMemory > cfg.MaxBodyBytes {
		cfg.SpoolMemory = cfg.MaxBodyBytes
	}
	return cfg, nil
}

// Validate reports missing or contradictory required settings.
func (c Config) Validate() error {
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("RANDOMU_DATABASE_URL is required"))
	}
	if c.AdminToken == "" {
		errs = append(errs, errors.New("RANDOMU_ADMIN_TOKEN is required"))
	}
	if len(c.EncryptionKey) != secrets.KeySize {
		errs = append(errs, fmt.Errorf("RANDOMU_ENCRYPTION_KEY is required and must decode to %d bytes", secrets.KeySize))
	}
	if c.UpstreamBase == "" {
		errs = append(errs, errors.New("RANDOMU_UPSTREAM_BASE must not be empty"))
	}
	return errors.Join(errs...)
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func envInt(name string, def int) (int, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return v, nil
}

// envBytes parses a plain byte count or a suffixed value such as "64MiB".
func envBytes(name string, def int64) (int64, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def, nil
	}
	mult := int64(1)
	switch {
	case strings.HasSuffix(raw, "KiB"):
		mult, raw = 1<<10, strings.TrimSuffix(raw, "KiB")
	case strings.HasSuffix(raw, "MiB"):
		mult, raw = 1<<20, strings.TrimSuffix(raw, "MiB")
	case strings.HasSuffix(raw, "GiB"):
		mult, raw = 1<<30, strings.TrimSuffix(raw, "GiB")
	case strings.HasSuffix(raw, "KB"):
		mult, raw = 1000, strings.TrimSuffix(raw, "KB")
	case strings.HasSuffix(raw, "MB"):
		mult, raw = 1000*1000, strings.TrimSuffix(raw, "MB")
	case strings.HasSuffix(raw, "GB"):
		mult, raw = 1000*1000*1000, strings.TrimSuffix(raw, "GB")
	}
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	if n < 0 {
		return 0, fmt.Errorf("%s must be positive", name)
	}
	return n * mult, nil
}

func envDuration(name string, def time.Duration) (time.Duration, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return def, nil
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return v, nil
}

func parseLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(raw) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unknown log level %q", raw)
	}
}

// parseKey accepts 32 raw bytes, base64 (std or url, padded or not) or hex.
func parseKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == secrets.KeySize {
		return decoded, nil
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding,
		base64.URLEncoding, base64.RawURLEncoding,
	} {
		if decoded, err := enc.DecodeString(raw); err == nil && len(decoded) == secrets.KeySize {
			return decoded, nil
		}
	}
	return nil, fmt.Errorf("RANDOMU_ENCRYPTION_KEY must be %d bytes encoded as hex or base64", secrets.KeySize)
}
