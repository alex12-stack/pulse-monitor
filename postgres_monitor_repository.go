package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresMonitorRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresMonitorRepository(pool *pgxpool.Pool) *PostgresMonitorRepository {
	return &PostgresMonitorRepository{pool: pool}
}

func (r *PostgresMonitorRepository) Create(
	ctx context.Context,
	url string,
	intervalSeconds int,
) (MonitorRecord, error) {
	var monitor MonitorRecord
	err := r.pool.QueryRow(ctx, `
        INSERT INTO monitors (url, interval_seconds)
        VALUES ($1, $2)
        RETURNING id, url, interval_seconds
    `, url, intervalSeconds).Scan(
		&monitor.ID,
		&monitor.URL,
		&monitor.IntervalSeconds,
	)
	if err != nil {
		return MonitorRecord{}, fmt.Errorf("create monitor: %w", err)
	}
	return monitor, nil
}

func (r *PostgresMonitorRepository) List(ctx context.Context) ([]MonitorRecord, error) {
	rows, err := r.pool.Query(ctx, `
        SELECT id, url, interval_seconds
        FROM monitors
        ORDER BY id
    `)
	if err != nil {
		return nil, fmt.Errorf("query monitors: %w", err)
	}
	defer rows.Close()

	monitors := make([]MonitorRecord, 0)
	for rows.Next() {
		var monitor MonitorRecord
		if err := rows.Scan(&monitor.ID, &monitor.URL, &monitor.IntervalSeconds); err != nil {
			return nil, fmt.Errorf("scan monitor: %w", err)
		}
		monitors = append(monitors, monitor)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate monitors: %w", err)
	}
	return monitors, nil
}

func (r *PostgresMonitorRepository) UpdateInterval(
	ctx context.Context,
	id int64,
	intervalSeconds int,
) (MonitorRecord, error) {
	var monitor MonitorRecord
	err := r.pool.QueryRow(ctx, `
        UPDATE monitors
        SET interval_seconds = $1
        WHERE id = $2
        RETURNING id, url, interval_seconds
    `, intervalSeconds, id).Scan(
		&monitor.ID,
		&monitor.URL,
		&monitor.IntervalSeconds,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorRecord{}, ErrMonitorNotFound
	}
	if err != nil {
		return MonitorRecord{}, fmt.Errorf("update monitor %d: %w", id, err)
	}
	return monitor, nil
}

func (r *PostgresMonitorRepository) Delete(ctx context.Context, id int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, "DELETE FROM monitors WHERE id = $1", id)
	if err != nil {
		return false, fmt.Errorf("delete monitor %d: %w", id, err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *PostgresMonitorRepository) GetByID(ctx context.Context, id int64) (MonitorRecord, error) {
	var monitor MonitorRecord
	err := r.pool.QueryRow(ctx, `
		SELECT id, url, interval_seconds
		FROM monitors
		WHERE id = $1
	`, id).Scan(
		&monitor.ID,
		&monitor.URL,
		&monitor.IntervalSeconds,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorRecord{}, ErrMonitorNotFound
	}
	if err != nil {
		return MonitorRecord{}, fmt.Errorf("get monitor: %w", err)
	}

	return monitor, nil
}

func (r *PostgresMonitorRepository) SaveCheck(ctx context.Context, result CheckRecord) (CheckRecord, error) {
	var record CheckRecord
	err := r.pool.QueryRow(ctx, `
		INSERT INTO check_results (monitor_id, status_code, duration_ms, error)
		VALUES ($1, $2, $3, $4)
		RETURNING id, monitor_id, status_code, duration_ms, error, checked_at
	`, result.MonitorID, result.StatusCode, result.DurationMS, result.Error).Scan(
		&record.ID,
		&record.MonitorID,
		&record.StatusCode,
		&record.DurationMS,
		&record.Error,
		&record.CheckedAt,
	)

	if err != nil {
		return CheckRecord{}, fmt.Errorf("save check result: %w", err)
	}

	return record, nil
}

func (r *PostgresMonitorRepository) ListChecks(ctx context.Context, monitorID int64) ([]CheckRecord, error) {
	rows, err := r.pool.Query(ctx, `
        SELECT id, url, interval_seconds
        FROM monitors
        ORDER BY id
    `)
	if err != nil {
		return nil, fmt.Errorf("query checks: %w", err)
	}
	defer rows.Close()

	checks := make([]CheckRecord, 0)
	for rows.Next() {
		var check CheckRecord
		if err := rows.Scan(&check.ID, &check.MonitorID, &check.StatusCode, &check.DurationMS, &check.Error, &check.CheckedAt); err != nil {
			return nil, fmt.Errorf("scan monitor: %w", err)
		}
		checks = append(checks, check)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate checks: %w", err)
	}
	return checks, nil

}
