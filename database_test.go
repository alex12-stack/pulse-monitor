package main

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func integrationDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("PostgreSQL integration test requires DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)

	pool, err := openDB(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open PostgreSQL for integration test: %v", err)
	}
	t.Cleanup(pool.Close)
	return ctx, pool
}

func testMonitorURL(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("https://pulse-test-%d.example.com", time.Now().UnixNano())
}

func cleanupMonitor(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, "DELETE FROM check_results WHERE monitor_id = $1", id); err != nil {
			t.Errorf("remove test check results for monitor %d: %v", id, err)
		}
		if _, err := pool.Exec(ctx, "DELETE FROM monitors WHERE id = $1", id); err != nil {
			t.Errorf("remove test monitor %d: %v", id, err)
		}
	})
}

func TestOpenDB(t *testing.T) {
	ctx, pool := integrationDB(t)
	var databaseName string
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&databaseName); err != nil {
		t.Fatalf("query connected PostgreSQL database: %v", err)
	}
	if databaseName == "" {
		t.Fatal("current_database() unexpectedly returned an empty name")
	}
	t.Logf("connected to PostgreSQL database %q", databaseName)
}

func TestPostgresMonitorRepository(t *testing.T) {
	ctx, pool := integrationDB(t)
	repo := NewPostgresMonitorRepository(pool)

	testURL := testMonitorURL(t)
	monitor, err := repo.Create(ctx, testURL, 60)
	if err != nil {
		t.Fatalf("create monitor via repository: %v", err)
	}
	cleanupMonitor(t, pool, monitor.ID)
	if monitor.ID <= 0 || monitor.URL != testURL || monitor.IntervalSeconds != 60 {
		t.Fatalf("unexpected created monitor: %+v", monitor)
	}

	monitors, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("list monitors via repository: %v", err)
	}
	found := false
	for _, item := range monitors {
		if item.ID == monitor.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("created monitor %d missing from repository listing", monitor.ID)
	}

	updated, err := repo.UpdateInterval(ctx, monitor.ID, 120)
	if err != nil {
		t.Fatalf("update monitor %d interval: %v", monitor.ID, err)
	}
	if updated.IntervalSeconds != 120 {
		t.Fatalf("expected interval 120, got %d", updated.IntervalSeconds)
	}

	deleted, err := repo.Delete(ctx, monitor.ID)
	if err != nil {
		t.Fatalf("delete monitor %d: %v", monitor.ID, err)
	}
	if !deleted {
		t.Fatalf("expected monitor %d to be deleted", monitor.ID)
	}
	deleted, err = repo.Delete(ctx, monitor.ID)
	if err != nil {
		t.Fatalf("repeat delete of absent monitor %d: %v", monitor.ID, err)
	}
	if deleted {
		t.Fatalf("expected repeat deletion of monitor %d to affect zero rows", monitor.ID)
	}
	t.Logf("repository CRUD passed for monitor %d", monitor.ID)
}
