// Command agent is the multi-tenant AI agent service for randamu.
// Each user gets an isolated workspace under AGENT_DATA_DIR/users/<id>/workspace.
// The Go gateway authenticates users and forwards X-User-ID; this service is
// only reachable on the internal Docker network.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(agentHealthcheck())
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := loadConfig()
	srv := NewServer(cfg, log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()
	log.Info("randamu agent listening", "addr", cfg.Addr)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("agent server failed", "error", err)
		os.Exit(1)
	}
}

// Config holds the service configuration from the environment.
type Config struct {
	Addr           string
	DataDir        string
	SandboxURL     string
	LLMBase        string
	LLMKey         string
	LLMModel       string
	RequestTimeout time.Duration
}

func loadConfig() Config {
	cfg := Config{
		Addr:           envOr("AGENT_ADDR", "0.0.0.0:8000"),
		DataDir:        envOr("AGENT_DATA_DIR", "/data/agent"),
		SandboxURL:     strings.TrimRight(envOr("SANDBOX_URL", "http://sandbox:8000"), "/"),
		LLMBase:        strings.TrimRight(envOr("RANDAMU_LLM_BASE", "http://randamu:8080/v1beta/openai"), "/"),
		LLMKey:         strings.TrimSpace(os.Getenv("RANDAMU_LLM_KEY")),
		LLMModel:       envOr("RANDAMU_LLM_MODEL", "gemini-3.5-flash-lite"),
		RequestTimeout: envDurationOr("AGENT_REQUEST_TIMEOUT", 5*time.Minute),
	}
	// The address is also used for the listen call; keep a bare port valid.
	if strings.HasPrefix(cfg.Addr, ":") {
		cfg.Addr = "0.0.0.0" + cfg.Addr
	}
	if _, _, err := net.SplitHostPort(cfg.Addr); err != nil {
		cfg.Addr = "0.0.0.0:8000"
	}
	return cfg
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envDurationOr(key string, fallback time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}
