package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	historyv1 "github.com/alex12-stack/pulse-monitor/gen/history/v1"
	amqp "github.com/rabbitmq/amqp091-go"
)

func main() {
	if err := run(); err != nil {
		slog.Error("application failed", "error", err)
		os.Exit(1)
	}
}
func run() error {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cfg := LoadConfig()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mode := ""
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	rabbitURL := os.Getenv("RABBITMQ_URL")
	switch mode {
	case "alert-worker":
		token, chatID := os.Getenv("TELEGRAM_BOT_TOKEN"), os.Getenv("TELEGRAM_CHAT_ID")
		if token == "" || chatID == "" {
			return errors.New("TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID required")
		}
		return runAlertWorker(ctx, rabbitURL, telegramSender{
			client: &http.Client{
				Timeout: 5 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return http.ErrUseLastResponse
				},
			},
			url:    "https://api.telegram.org/bot" + token + "/sendMessage",
			chatID: chatID,
		})
	case "", "migrate", "worker", "alert-publisher":
	default:
		return errors.New("usage: pulse [migrate|worker|alert-publisher|alert-worker]")
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL required")
	}
	dbCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	pool, err := openDB(dbCtx, databaseURL)
	cancel()
	if err != nil {
		return err
	}
	defer pool.Close()

	if mode == "migrate" {
		migrationCtx, done := context.WithTimeout(ctx, 2*time.Minute)
		defer done()
		return Migrate(migrationCtx, pool)
	}
	var migrated bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='migrations/000007_alerts.up.sql')").Scan(&migrated); err != nil || !migrated {
		return errors.New("database migrations required: run pulse migrate")
	}
	if mode == "alert-publisher" {
		return runAlertPublisher(ctx, pool, rabbitURL)
	}
	if mode == "worker" {
		repo := NewPostgresMonitorRepository(pool)
		checker := NewHTTPChecker(NewCheckerClient())
		service := NewMonitorService(repo, checker, nil)
		return runCheckWorker(ctx, rabbitURL, service)
	}
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	redisCtx, redisCancel := context.WithTimeout(ctx, 3*time.Second)
	redisClient, err := openRedis(redisCtx, redisAddr)
	redisCancel()
	if err != nil {
		return fmt.Errorf("Redis required for sessions: %w", err)
	}
	defer redisClient.Close()
	repo := NewPostgresMonitorRepository(pool)
	checker := NewHTTPChecker(NewCheckerClient())
	cache := NewRedisMonitorCache(redisClient, 30*time.Second)
	service := NewMonitorService(repo, checker, cache)
	auth := NewAuthHandler(pool, redisClient, cfg.CookieSecure)
	historyClient, closeHistory, err := newLocalHistoryClient(service)
	if err != nil {
		return fmt.Errorf("start local history gRPC: %w", err)
	}
	defer closeHistory()

	var publish checkPublisher
	if rabbitURL != "" {
		rabbitConn, err := amqp.Dial(rabbitURL)
		if err != nil {
			return fmt.Errorf("connect to RabbitMQ: %w", err)
		}
		defer rabbitConn.Close()

		publish = func(ctx context.Context, job CheckJob) error {
			return publishCheckJob(ctx, rabbitConn, job)
		}
	}

	mux := NewRouter(service, auth, historyClient, publish)

	scheduler := NewScheduler(pool, service, cfg.WorkerCount)
	mux.Handle("GET /metrics", auth.Require(http.HandlerFunc(scheduler.Metrics)))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		healthCtx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if err := pool.Ping(healthCtx); err != nil {
			http.Error(w, "database unavailable", 503)
			return
		}
		if err := redisClient.Ping(healthCtx).Err(); err != nil {
			http.Error(w, "session storage unavailable", 503)
			return
		}
		respondJSON(w, 200, map[string]string{"status": "ok"})
	})
	server := &http.Server{Addr: cfg.Addr, Handler: requestIDMiddleware(loggingMiddleware(recoveryMiddleware(mux))), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 * 1024}
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	workersDone := make(chan struct{})
	go func() {
		defer close(workersDone)
		if cfg.SchedulerEnabled {
			scheduler.Run(workerCtx)
		}
	}()
	serverErrors := make(chan error, 1)
	go func() { slog.Info("HTTP server starting", "addr", cfg.Addr); serverErrors <- server.ListenAndServe() }()
	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-serverErrors:
	}
	cancelWorkers()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		slog.Warn("forced HTTP shutdown", "error", err)
	}
	<-workersDone
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	return nil
}
func NewRouter(service *MonitorService, auth *AuthHandler, historyClient historyv1.HistoryServiceClient, publish checkPublisher) *http.ServeMux {
	mux := http.NewServeMux()
	handler := NewMonitorHTTPHandler(service)
	handler.listChecks = historyViaGRPC(historyClient)
	mux.HandleFunc("POST /auth/register", auth.Register)
	mux.HandleFunc("POST /auth/login", auth.Login)
	mux.Handle("GET /auth/me", auth.Require(http.HandlerFunc(auth.Me)))
	mux.Handle("POST /auth/logout", auth.Require(http.HandlerFunc(auth.Logout)))

	checkHandler := handler.Check
	if publish != nil {
		checkHandler = handler.EnqueueCheck(publish)
	}

	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /monitors": handler.List, "POST /monitors": handler.Create, "PATCH /monitors/{id}": handler.UpdateInterval, "DELETE /monitors/{id}": handler.Delete, "POST /monitors/{id}/check": checkHandler, "GET /monitors/{id}/checks": handler.ListChecks,
	} {
		mux.Handle(pattern, auth.Require(fn))
	}
	return mux
}
