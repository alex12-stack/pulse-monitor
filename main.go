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
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg := LoadConfig()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		slog.Error("DATABASE_URL is not set")
		return
	}

	dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Second)
	pool, err := openDB(dbCtx, databaseURL)
	dbCancel()
	if err != nil {
		slog.Error("connect to PostgreSQL", "error", err)
		return
	}
	defer pool.Close()

	repo := NewPostgresMonitorRepository(pool)
	checker := NewHTTPChecker(NewCheckerClient())
	redisAddr := os.Getenv("REDIS_ADDR")
 if redisAddr == "" { redisAddr = "localhost:6379" }
 redisCtx, redisCancel := context.WithTimeout(context.Background(), time.Second)
 redisClient, redisErr := openRedis(redisCtx, redisAddr)
 redisCancel()
 var cache MonitorCache
 if redisErr != nil { slog.Warn("Redis unavailable, starting without cache", "error", redisErr) } else { defer redisClient.Close(); cache = NewRedisMonitorCache(redisClient, 30*time.Second) }
 service := NewMonitorService(repo, checker, cache)
	monitorHandler := NewMonitorHTTPHandler(service)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /monitors", monitorHandler.List)
	mux.HandleFunc("GET /monitors/{id}/checks", monitorHandler.ListChecks)
	mux.HandleFunc("POST /monitors", monitorHandler.Create)
	mux.HandleFunc("POST /monitors/{id}/check", monitorHandler.Check)
	mux.HandleFunc("PATCH /monitors/{id}", monitorHandler.UpdateInterval)
	mux.HandleFunc("DELETE /monitors/{id}", monitorHandler.Delete)
	
	
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			slog.Error("health check: PostgreSQL unavailable", "error", err)
			writeJSONError(w, http.StatusServiceUnavailable, "database_unavailable", "Database unavailable")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	handler := requestIDMiddleware(loggingMiddleware(recoveryMiddleware(mux)))
	server := &http.Server{Addr: cfg.Addr, Handler: handler}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErrors := make(chan error, 1)
	slog.Info("starting HTTP server", "addr", cfg.Addr)
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received")
	case err := <-serverErrors:
		slog.Error("HTTP server stopped unexpectedly", "error", err)
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		slog.Error("HTTP server shutdown failed", "error", err)
	} else {
		slog.Info("HTTP server stopped")
	}
}
