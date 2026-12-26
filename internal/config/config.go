// Package config loads randamu settings from the environment.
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

	"randamu/internal/secrets"
)

// Config is the complete runtime configuration.
type Config struct {
	Addr             string
	DatabaseURL      string
	AdminToken       string
	EncryptionKey    []byte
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
	// ProviderCacheTTL bounds how stale the provider routing table may be.
	ProviderCacheTTL time.Duration
	// Telegram Mini App login: TelegramBotToken is the user bot (app Mini
	// App), TelegramAdminBotToken is the admin bot (admin Mini App); the admin
	// IDs are the only Telegram users allowed into the admin panel.
	TelegramBotToken      string
	TelegramAdminBotToken string
	TelegramAdminIDs      []int64
	// AI agent service: AgentURL is the internal agent base URL, AgentKey is
	// the randamu client key the agent uses to call the LLM pool.
	AgentURL string
	AgentKey string
	// BotToken is the shared secret community-bot uses on the bot access
	// endpoint. Empty disables that endpoint.
	BotToken string
}

// Load reads configuration from the environment. Malformed values are an
// error; missing required values are reported by Validate.
func Load() (Config, error) {
	cfg := Config{
		Addr:             env("RANDAMU_ADDR", ":8080"),
		DatabaseURL:      os.Getenv("RANDAMU_DATABASE_URL"),
		AdminToken:       os.Getenv("RANDAMU_ADMIN_TOKEN"),
		MaxAttempts:      3,
		MaxBodyBytes:     512 << 20, // 512 MiB
		SpoolMemory:      8 << 20,   // 8 MiB
		KeyCooldown:      60 * time.Second,
		KeyShortCooldown: 10 * time.Second,
		UpstreamTimeout:  10 * time.Minute,
		ShutdownTimeout:  30 * time.Second,
		RateLimitRPM:     0,
		AuditBuffer:      4096,
		ProviderCacheTTL: 10 * time.Second,
	}

	rawKey := os.Getenv("RANDAMU_ENCRYPTION_KEY")
	if rawKey != "" {
		key, err := parseKey(rawKey)
		if err != nil {
			return Config{}, err
		}
		cfg.EncryptionKey = key
	}

	level, err := parseLevel(env("RANDAMU_LOG_LEVEL", "info"))
	if err != nil {
		return Config{}, err
	}
	cfg.LogLevel = level
	cfg.TelegramBotToken = strings.TrimSpace(os.Getenv("RANDAMU_TELEGRAM_BOT_TOKEN"))
	cfg.TelegramAdminBotToken = strings.TrimSpace(os.Getenv("RANDAMU_TELEGRAM_ADMIN_BOT_TOKEN"))
	if cfg.TelegramAdminBotToken == "" {
		// Single-bot setups: the same bot serves both Mini Apps.
		cfg.TelegramAdminBotToken = cfg.TelegramBotToken
	}
	if cfg.TelegramAdminIDs, err = envInt64List("RANDAMU_TELEGRAM_ADMINS"); err != nil {
		return Config{}, err
	}
	cfg.AgentURL = strings.TrimRight(strings.TrimSpace(os.Getenv("RANDAMU_AGENT_URL")), "/")
	cfg.AgentKey = strings.TrimSpace(os.Getenv("RANDAMU_AGENT_KEY"))
	cfg.BotToken = strings.TrimSpace(os.Getenv("RANDAMU_BOT_TOKEN"))

	var errs []error
	if cfg.MaxAttempts, err = envInt("RANDAMU_MAX_ATTEMPTS", cfg.MaxAttempts); err != nil {
		errs = append(errs, err)
	}
	if cfg.MaxBodyBytes, err = envBytes("RANDAMU_MAX_BODY_BYTES", cfg.MaxBodyBytes); err != nil {
		errs = append(errs, err)
	}
	if cfg.SpoolMemory, err = envBytes("RANDAMU_SPOOL_MEMORY_BYTES", cfg.SpoolMemory); err != nil {
		errs = append(errs, err)
	}
	if cfg.KeyCooldown, err = envDuration("RANDAMU_KEY_COOLDOWN", cfg.KeyCooldown); err != nil {
		errs = append(errs, err)
	}
	if cfg.KeyShortCooldown, err = envDuration("RANDAMU_KEY_SHORT_COOLDOWN", cfg.KeyShortCooldown); err != nil {
		errs = append(errs, err)
	}
	if cfg.UpstreamTimeout, err = envDuration("RANDAMU_UPSTREAM_TIMEOUT", cfg.UpstreamTimeout); err != nil {
		errs = append(errs, err)
	}
	if cfg.ShutdownTimeout, err = envDuration("RANDAMU_SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout); err != nil {
		errs = append(errs, err)
	}
	if cfg.RateLimitRPM, err = envInt("RANDAMU_RATE_LIMIT_RPM", cfg.RateLimitRPM); err != nil {
		errs = append(errs, err)
	}
	if cfg.AuditBuffer, err = envInt("RANDAMU_AUDIT_BUFFER", cfg.AuditBuffer); err != nil {
		errs = append(errs, err)
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	if cfg.MaxAttempts < 1 {
		return Config{}, errors.New("RANDAMU_MAX_ATTEMPTS must be >= 1")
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
		errs = append(errs, errors.New("RANDAMU_DATABASE_URL is required"))
	}
	if c.AdminToken == "" {
		errs = append(errs, errors.New("RANDAMU_ADMIN_TOKEN is required"))
	}
	if len(c.EncryptionKey) != secrets.KeySize {
		errs = append(errs, fmt.Errorf("RANDAMU_ENCRYPTION_KEY is required and must decode to %d bytes", secrets.KeySize))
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

// envInt64List parses a comma-separated list of positive integers, e.g.
// Telegram user IDs.
func envInt64List(name string) ([]int64, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil, nil
	}
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		v, err := strconv.ParseInt(part, 10, 64)
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("%s: invalid value %q", name, part)
		}
		out = append(out, v)
	}
	return out, nil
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
	return nil, fmt.Errorf("RANDAMU_ENCRYPTION_KEY must be %d bytes encoded as hex or base64", secrets.KeySize)
}
