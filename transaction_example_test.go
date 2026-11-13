package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func createMonitorWithFirstResult(
	ctx context.Context,
	pool *pgxpool.Pool,
	url string,
	intervalSeconds int,
	statusCode int,
) (MonitorRecord, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return MonitorRecord{}, fmt.Errorf("begin monitor transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var monitor MonitorRecord
	err = tx.QueryRow(ctx, `
        INSERT INTO monitors (url, interval_seconds)
        VALUES ($1, $2)
        RETURNING id, url, interval_seconds
    `, url, intervalSeconds).Scan(&monitor.ID, &monitor.URL, &monitor.IntervalSeconds)
	if err != nil {
		return MonitorRecord{}, fmt.Errorf("create monitor in transaction: %w", err)
	}

	if _, err := tx.Exec(ctx, `
        INSERT INTO check_results (monitor_id, status_code)
        VALUES ($1, $2)
    `, monitor.ID, statusCode); err != nil {
		return MonitorRecord{}, fmt.Errorf("insert initial check result: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return MonitorRecord{}, fmt.Errorf("commit monitor transaction: %w", err)
	}
	return monitor, nil
}

func TestCreateMonitorWithFirstResultRollback(t *testing.T) {
	ctx, pool := integrationDB(t)
	testURL := testMonitorURL(t)

	_, err := createMonitorWithFirstResult(ctx, pool, testURL, 60, 1<<40)
	if err == nil {
		t.Fatal("expected second INSERT to fail: status code exceeds PostgreSQL INTEGER range")
	}

	var count int
	err = pool.QueryRow(ctx, "SELECT COUNT(*) FROM monitors WHERE url = $1", testURL).Scan(&count)
	if err != nil {
		t.Fatalf("query monitors after failed transaction: %v", err)
	}
	if count != 0 {
		t.Fatalf("transaction rollback failed: found %d monitors, expected 0", count)
	}
	t.Log("transaction rollback verified: monitor was not saved")
}

func TestCreateMonitorWithFirstResultCommit(t *testing.T) {
	ctx, pool := integrationDB(t)
	testURL := testMonitorURL(t)

	monitor, err := createMonitorWithFirstResult(ctx, pool, testURL, 60, 200)
	if err != nil {
		t.Fatalf("create monitor and initial result in one transaction: %v", err)
	}
	cleanupMonitor(t, pool, monitor.ID)

	var count int
	err = pool.QueryRow(ctx, `
        SELECT COUNT(*) FROM check_results
        WHERE monitor_id = $1 AND status_code = 200
    `, monitor.ID).Scan(&count)
	if err != nil {
		t.Fatalf("query committed check result for monitor %d: %v", monitor.ID, err)
	}
	if count != 1 {
		t.Fatalf("expected 1 committed check result for monitor %d, got %d", monitor.ID, count)
	}
}
