package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/log/global"

	"github.com/anderfernandes/golang-observability/internal/config"
	"github.com/anderfernandes/golang-observability/internal/handler"
	"github.com/anderfernandes/golang-observability/internal/middleware"
	"github.com/anderfernandes/golang-observability/internal/repository"
	"github.com/anderfernandes/golang-observability/internal/service"
	"github.com/anderfernandes/golang-observability/internal/telemetry"
)

func main() {
	ctx := context.Background()

	// 1. Config
	cfg := config.Load()

	// 2. Telemetry (must be first — everything else depends on it)
	otelShutdown, err := telemetry.Setup(ctx, cfg)
	if err != nil {
		slog.Error("failed to setup telemetry", slog.String("error", err.Error()))
		os.Exit(1)
	}

	// 3. Structured logger: OTEL bridge + stderr (multi-handler)
	otelHandler := otelslog.NewHandler(cfg.ServiceName,
		otelslog.WithLoggerProvider(global.GetLoggerProvider()),
	)
	stderrHandler := slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})
	logger := slog.New(newMultiHandler(otelHandler, stderrHandler)).With(
		slog.String("service", cfg.ServiceName),
		slog.String("env", cfg.DeploymentEnv),
		slog.String("version", cfg.ServiceVersion),
	)
	slog.SetDefault(logger)

	logger.InfoContext(ctx, "starting application",
		slog.String("port", cfg.Port),
		slog.String("otlp_endpoint", cfg.OTLPEndpoint),
	)

	// 4. Database
	db, err := repository.NewDB(cfg.DatabaseURL)
	if err != nil {
		logger.ErrorContext(ctx, "failed to connect to database", slog.String("error", err.Error()))
		os.Exit(1)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		logger.ErrorContext(ctx, "database ping failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	logger.InfoContext(ctx, "database connected")

	// 5. Redis
	rdb, err := repository.NewRedisClient(cfg.RedisAddr)
	if err != nil {
		logger.ErrorContext(ctx, "failed to connect to redis", slog.String("error", err.Error()))
		os.Exit(1)
	}
	if err := rdb.Ping(ctx).Err(); err != nil {
		logger.ErrorContext(ctx, "redis ping failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	logger.InfoContext(ctx, "redis connected")

	// 6. Repository, Service, Handler
	repo, err := repository.NewMessageRepository(db, rdb)
	if err != nil {
		logger.ErrorContext(ctx, "failed to create repository", slog.String("error", err.Error()))
		os.Exit(1)
	}

	svc, err := service.NewMessageService(repo, logger)
	if err != nil {
		logger.ErrorContext(ctx, "failed to create service", slog.String("error", err.Error()))
		os.Exit(1)
	}

	h := handler.NewMessageHandler(svc)

	// 7. Router
	r := chi.NewRouter()
	r.Use(chimiddleware.RealIP)
	r.Use(chimiddleware.Recoverer)
	r.Use(middleware.RequestLogger)
	r.Use(middleware.Auth(cfg.JWTSecret))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	h.RegisterRoutes(r)

	// Wrap entire router with otelhttp for automatic span creation
	httpHandler := otelhttp.NewHandler(r, cfg.ServiceName,
		otelhttp.WithMessageEvents(otelhttp.ReadEvents, otelhttp.WriteEvents),
	)

	// 8. HTTP Server
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      httpHandler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// 9. Start server in background
	serverErr := make(chan error, 1)
	go func() {
		logger.InfoContext(ctx, "http server listening", slog.String("addr", srv.Addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	// 10. Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serverErr:
		logger.ErrorContext(ctx, "server error", slog.String("error", err.Error()))
	case sig := <-quit:
		logger.InfoContext(ctx, "shutdown signal received", slog.String("signal", sig.String()))
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Shutdown order: HTTP server → DB → Redis → OTEL (last, to capture shutdown logs)
	logger.InfoContext(shutdownCtx, "shutting down http server")
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.ErrorContext(shutdownCtx, "server shutdown error", slog.String("error", err.Error()))
	}

	logger.InfoContext(shutdownCtx, "closing database connections")
	db.Close()
	rdb.Close()

	logger.InfoContext(shutdownCtx, "flushing telemetry")
	if err := otelShutdown(shutdownCtx); err != nil {
		slog.Error("telemetry shutdown error", slog.String("error", err.Error()))
	}
}

// multiHandler fans out slog records to multiple handlers.
type multiHandler struct {
	handlers []slog.Handler
}

func newMultiHandler(handlers ...slog.Handler) *multiHandler {
	return &multiHandler{handlers: handlers}
}

func (h *multiHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, handler := range h.handlers {
		if handler.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (h *multiHandler) Handle(ctx context.Context, r slog.Record) error {
	for _, handler := range h.handlers {
		if handler.Enabled(ctx, r.Level) {
			if err := handler.Handle(ctx, r.Clone()); err != nil {
				return err
			}
		}
	}
	return nil
}

func (h *multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	handlers := make([]slog.Handler, len(h.handlers))
	for i, handler := range h.handlers {
		handlers[i] = handler.WithAttrs(attrs)
	}
	return &multiHandler{handlers: handlers}
}

func (h *multiHandler) WithGroup(name string) slog.Handler {
	handlers := make([]slog.Handler, len(h.handlers))
	for i, handler := range h.handlers {
		handlers[i] = handler.WithGroup(name)
	}
	return &multiHandler{handlers: handlers}
}
