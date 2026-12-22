package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/darklongnightt/semantic-llm-gateway/internal/handler"
	"github.com/darklongnightt/semantic-llm-gateway/internal/provider"
	"github.com/darklongnightt/semantic-llm-gateway/internal/repo"
	"github.com/darklongnightt/semantic-llm-gateway/internal/service"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	cfg := loadConfig()
	logger := initLogger(cfg.LogLevel)

	if err := run(cfg, logger); err != nil {
		logger.Error("gateway terminated with error", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(cfg config, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := initDBPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	healthRepo := repo.NewHealthRepo(pool)
	healthSvc := service.NewHealthService(healthRepo)
	healthHandler := handler.NewHealthHandler(healthSvc, logger)

	llmProvider, defaultModel, err := initProvider(cfg)
	if err != nil {
		return err
	}
	chatSvc := service.NewChatService(llmProvider, defaultModel)
	chatHandler := handler.NewChatHandler(chatSvc, logger)

	mux := http.NewServeMux()
	healthHandler.RegisterRoutes(mux)
	chatHandler.RegisterRoutes(mux)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("gateway listening", slog.String("addr", srv.Addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down gateway")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		return <-errCh
	}
}

func initLogger(level string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: parseLogLevel(level),
	}))
}

func initDBPool(ctx context.Context, cfg config) (*pgxpool.Pool, error) {
	dsn := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.PostgresUser, cfg.PostgresPassword),
		Host:     net.JoinHostPort(cfg.PostgresHost, cfg.PostgresPort),
		Path:     "/" + strings.TrimPrefix(cfg.PostgresDB, "/"),
		RawQuery: "sslmode=" + url.QueryEscape(cfg.PostgresSSLMode),
	}

	poolCfg, err := pgxpool.ParseConfig(dsn.String())
	if err != nil {
		return nil, fmt.Errorf("parse postgres config: %w", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return pool, nil
}

func initProvider(cfg config) (service.ILLMProvider, string, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.LLMProvider)) {
	case "", "ollama":
		return provider.NewOllamaProvider(cfg.Ollama), cfg.Ollama.DefaultModel, nil
	case "gemini":
		return provider.NewOpenAIProvider(cfg.Gemini), cfg.Gemini.DefaultModel, nil
	case "groq":
		return provider.NewOpenAIProvider(cfg.Groq), cfg.Groq.DefaultModel, nil
	default:
		return nil, "", fmt.Errorf("unsupported LLM_PROVIDER %q", cfg.LLMProvider)
	}
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
