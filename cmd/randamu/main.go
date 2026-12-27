// Command randamu runs the upstream API reverse proxy and its admin API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"randamu/internal/admin"
	"randamu/internal/agentproxy"
	"randamu/internal/audit"
	"randamu/internal/config"
	"randamu/internal/db"
	"randamu/internal/httpapi"
	"randamu/internal/pool"
	"randamu/internal/proxy"
	"randamu/internal/registry"
	"randamu/internal/secrets"
	"randamu/internal/store"
	"randamu/internal/userapi"
	"randamu/internal/webui"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("randamu failed", "error", err)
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
	providerRegistry := registry.New(st, cfg.ProviderCacheTTL)

	proxyHandler, err := proxy.New(proxy.Deps{
		HTTPClient:       httpClient,
		Auth:             st,
		Keys:             keyPool,
		Router:           providerRegistry,
		Audit:            auditWriter,
		Log:              logger,
		Limiter:          httpapi.NewLimiter(cfg.RateLimitRPM),
		Quotas:           st,
		MaxAttempts:      cfg.MaxAttempts,
		MaxBodyBytes:     cfg.MaxBodyBytes,
		SpoolMemoryBytes: cfg.SpoolMemory,
	})
	if err != nil {
		return err
	}

	adminHandler := admin.New(st, box, cfg.AdminToken, logger)
	adminHandler.SetAgent(cfg.AgentURL, cfg.AgentKey)
	go adminHandler.RunAlerts(ctx, cfg.TelegramAdminBotToken, cfg.TelegramAdminIDs)
	adminHandler.SetTelegram(admin.TelegramConfig{
		BotToken: cfg.TelegramAdminBotToken,
		AdminIDs: cfg.TelegramAdminIDs,
	})
	userHandler := userapi.New(st, box, cfg.AdminToken, cfg.TelegramBotToken, logger)
	userHandler.SetBotAPIToken(cfg.BotToken)
	for _, adminID := range cfg.TelegramAdminIDs {
		if _, err := st.EnsureTelegramAdmin(ctx, adminID); err != nil {
			logger.Warn("ensure telegram admin user", "telegram_id", adminID, "error", err)
		}
	}
	if cfg.AgentKey != "" {
		if err := st.EnsureAgentClientKey(ctx, cfg.AgentKey); err != nil {
			return fmt.Errorf("ensure agent client key: %w", err)
		}
	}
	var agentHandler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpapi.WriteError(w, http.StatusServiceUnavailable, "agent is not configured")
	})
	if cfg.AgentURL != "" {
		agentHandler, err = agentproxy.New(cfg.AgentURL, userHandler.Authenticate, st.UserEntitlement, logger)
		if err != nil {
			return fmt.Errorf("agent proxy: %w", err)
		}
	}

	// Host-based routing:
	//   randamu.crssr.ru          — сайт (и /admin/v1 для совместимости)
	//   api.randamu.crssr.ru      — стандартное API (прокси)
	//   api.admin.randamu.crssr.ru — админское API (/admin/v1)
	//   admin.randamu.crssr.ru    — миниапп админки (+ /admin/v1 same-origin)
	//   app.randamu.crssr.ru      — миниапп пользователя (+ /app/v1 same-origin)
	// Неизвестный Host (localhost, тесты) обслуживает всё на одном адресе.
	health := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok\n"))
		case "/readyz":
			pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := dbPool.Ping(pingCtx); err != nil {
				httpapi.WriteError(w, http.StatusServiceUnavailable, "database unavailable")
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok\n"))
		default:
			http.NotFound(w, r)
		}
	})
	siteUI := webui.Page("index.html")
	adminUI := webui.Page("admin.html")
	appUI := webui.Page("app.html")
	isHealth := func(path string) bool { return path == "/healthz" || path == "/readyz" }

	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(host)
		path := r.URL.Path

		if isHealth(path) {
			health.ServeHTTP(w, r)
			return
		}
		switch host {
		case "api.randamu.crssr.ru":
			proxyHandler.ServeHTTP(w, r)
		case "api.admin.randamu.crssr.ru":
			if strings.HasPrefix(path, "/admin/v1/") {
				adminHandler.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
		case "admin.randamu.crssr.ru":
			if strings.HasPrefix(path, "/admin/v1/") {
				adminHandler.ServeHTTP(w, r)
				return
			}
			adminUI.ServeHTTP(w, r)
		case "app.randamu.crssr.ru":
			if strings.HasPrefix(path, "/app/v1/") {
				userHandler.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(path, "/agent/v1/") {
				agentHandler.ServeHTTP(w, r)
				return
			}
			appUI.ServeHTTP(w, r)
		default:
			switch {
			case strings.HasPrefix(path, "/admin/v1/"):
				adminHandler.ServeHTTP(w, r)
			case path == "/admin" || path == "/admin/" || strings.HasPrefix(path, "/admin/"):
				if host == "randamu.crssr.ru" {
					http.Redirect(w, r, "https://admin.randamu.crssr.ru/", http.StatusFound)
					return
				}
				// Локальная разработка: отдаём админку по старому пути.
				clone := r.Clone(r.Context())
				clone.URL.Path = "/"
				adminUI.ServeHTTP(w, clone)
			case strings.HasPrefix(path, "/app/v1/"):
				userHandler.ServeHTTP(w, r)
			case strings.HasPrefix(path, "/agent/v1/"):
				agentHandler.ServeHTTP(w, r)
			case path == "/" || path == "/index.html" || strings.HasPrefix(path, "/assets/"):
				siteUI.ServeHTTP(w, r)
			default:
				proxyHandler.ServeHTTP(w, r)
			}
		}
	})
	mux := http.NewServeMux()
	mux.Handle("/", root)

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
	logger.Info("randamu started", "addr", cfg.Addr)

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
	logger.Info("randamu stopped")
	return nil
}
