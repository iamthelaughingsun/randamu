// Command randomu runs the Gemini API reverse proxy and its admin API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"randomu/internal/admin"
	"randomu/internal/audit"
	"randomu/internal/config"
	"randomu/internal/db"
	"randomu/internal/httpapi"
	"randomu/internal/pool"
	"randomu/internal/proxy"
	"randomu/internal/secrets"
	"randomu/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("randomu failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	connectCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	dbPool, err := db.Open(connectCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer dbPool.Close()

	if err := db.Migrate(ctx, dbPool); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	box, err := secrets.New(cfg.EncryptionKey)
	if err != nil {
		return err
	}

	upstream, err := url.Parse(cfg.UpstreamBase)
	if err != nil {
		return fmt.Errorf("parse upstream URL: %w", err)
	}
	if upstream.Host == "" || (upstream.Scheme != "http" && upstream.Scheme != "https") {
		return fmt.Errorf("upstream URL must be http(s) with a host, got %q", cfg.UpstreamBase)
	}

	st := store.New(dbPool)

	auditWriter := audit.NewWriter(st, logger, cfg.AuditBuffer)
	go auditWriter.Run()
	defer auditWriter.Close()

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 100
	transport.ResponseHeaderTimeout = cfg.UpstreamTimeout
	httpClient := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			// Never leak an API key to a different host on redirect.
			if len(via) > 0 && req.URL.Host != via[0].URL.Host {
				req.Header.Del("x-goog-api-key")
				req.Header.Del("Authorization")
			}
			return nil
		},
	}

	keyPool := pool.New(st, box, logger, cfg.KeyCooldown, cfg.KeyShortCooldown)

	proxyHandler, err := proxy.New(proxy.Deps{
		Upstream:         upstream,
		HTTPClient:       httpClient,
		Auth:             st,
		Keys:             keyPool,
		Audit:            auditWriter,
		Log:              logger,
		Limiter:          httpapi.NewLimiter(cfg.RateLimitRPM),
		MaxAttempts:      cfg.MaxAttempts,
		MaxBodyBytes:     cfg.MaxBodyBytes,
		SpoolMemoryBytes: cfg.SpoolMemory,
	})
	if err != nil {
		return err
	}

	adminHandler := admin.New(st, box, cfg.AdminToken, logger)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := dbPool.Ping(pingCtx); err != nil {
			httpapi.WriteError(w, http.StatusServiceUnavailable, "database unavailable")
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("/admin/", adminHandler)
	mux.Handle("/", proxyHandler)

	handler := httpapi.RequestID(httpapi.AccessLog(logger, httpapi.Recover(logger, mux)))

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    1 << 20,
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ListenAndServe() }()
	logger.Info("randomu started", "addr", cfg.Addr, "upstream", cfg.UpstreamBase)

	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	logger.Info("randomu stopped")
	return nil
}
