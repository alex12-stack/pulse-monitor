package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	historyv1 "github.com/alex12-stack/pulse-monitor/gen/history/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestGetHistory_Postgres(t *testing.T) {
	ctx, pool := integrationDB(t)
	repo := NewPostgresMonitorRepository(pool)
	service := NewMonitorService(repo, nil, nil)

	// 1. Создаём владельца, монитор и результат проверки.
	var owner int64
	email := fmt.Sprintf("grpc-test-%d@example.com", time.Now().UnixNano())
	err := pool.QueryRow(ctx,
		"INSERT INTO users (email, password_hash) VALUES ($1, 'test-only') RETURNING id",
		email,
	).Scan(&owner)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM users WHERE id = $1", owner); err != nil {
			t.Error(err)
		}
	})

	ownerCtx := withOwner(ctx, owner)
	monitor, err := repo.Create(ownerCtx, "https://example.com", 60)
	if err != nil {
		t.Fatal(err)
	}

	code := 200
	saved, err := repo.SaveCheck(ownerCtx, CheckRecord{
		MonitorID:  monitor.ID,
		StatusCode: &code,
		DurationMS: 137,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Запускаем gRPC-сервер на свободном локальном порту.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	server := grpc.NewServer(grpc.UnaryInterceptor(
		func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			return next(withOwner(ctx, owner), req)
		},
	))
	historyv1.RegisterHistoryServiceServer(server, &historyGRPCServer{service: service})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	// 3. Вызываем GetHistory и сравниваем ответ с записью из базы.
	conn, err := grpc.NewClient(
		listener.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	client := historyv1.NewHistoryServiceClient(conn)
	response, err := client.GetHistory(ctx, &historyv1.GetHistoryRequest{
		MonitorId: monitor.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	checks := response.GetChecks()
	if len(checks) != 1 {
		t.Fatalf("want 1 check, got %d", len(checks))
	}
	got := checks[0]
	if got.GetId() != saved.ID || got.GetDurationMs() != 137 {
		t.Fatalf("unexpected check: %v", got)
	}
	t.Logf("PostgreSQL check %d returned over gRPC: %d ms", got.GetId(), got.GetDurationMs())

	t.Run("HTTP through gRPC", func(t *testing.T) {
		client, closeHistory, err := newLocalHistoryClient(service)
		if err != nil {
			t.Fatal(err)
		}
		defer closeHistory()

		handler := NewMonitorHTTPHandler(service)
		handler.listChecks = historyViaGRPC(client)

		mux := http.NewServeMux()
		mux.HandleFunc("GET /monitors/{id}/checks", handler.ListChecks)

		path := fmt.Sprintf("/monitors/%d/checks", monitor.ID)
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req.WithContext(ownerCtx))

		if rec.Code != http.StatusOK {
			t.Fatalf("want HTTP 200, got %d: %s", rec.Code, rec.Body.String())
		}

		var records []CheckRecord
		if err := json.Unmarshal(rec.Body.Bytes(), &records); err != nil {
			t.Fatal(err)
		}
		if len(records) != 1 || records[0].ID != saved.ID || records[0].DurationMS != 137 {
			t.Fatalf("unexpected HTTP history: %s", rec.Body.String())
		}
		t.Logf("HTTP returned saved check %d: %d ms", records[0].ID, records[0].DurationMS)
	})
}
