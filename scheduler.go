package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Scheduler bounds both outstanding jobs and memory by its fixed worker count.
// Active IDs prevent a slow check from being dispatched twice in this process.
// next_check_at is a persisted lease; crashes postpone a check by one interval.
type Scheduler struct {
	pool    *pgxpool.Pool
	service *MonitorService
	workers int
	mu      sync.Mutex
	running map[int64]bool
	checks  atomic.Uint64
	errors  atomic.Uint64
	active  atomic.Int64
}

func NewScheduler(pool *pgxpool.Pool, service *MonitorService, workers int) *Scheduler {
	if workers < 1 {
		workers = 1
	}
	if workers > 32 {
		workers = 32
	}
	return &Scheduler{pool: pool, service: service, workers: workers, running: make(map[int64]bool)}
}

func (s *Scheduler) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for i := 0; i < s.workers; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.worker(ctx) }()
	}
	wg.Wait()
}

// claim serializes the small in-process active set with the atomic SQL claim.
// SKIP LOCKED permits independent scheduler processes to claim distinct due rows.
func (s *Scheduler) claim(ctx context.Context) (id, owner int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	excluded := make([]int64, 0, len(s.running))
	for id := range s.running {
		excluded = append(excluded, id)
	}
	err = s.pool.QueryRow(ctx, `UPDATE monitors AS m
 SET next_check_at=NOW()+m.interval_seconds * INTERVAL '1 second'
 FROM (SELECT id FROM monitors WHERE owner_id IS NOT NULL AND next_check_at <= NOW()
 AND NOT(id=ANY($2::bigint[])) ORDER BY next_check_at,id
 LIMIT $1 FOR UPDATE SKIP LOCKED) AS due
 WHERE m.id=due.id RETURNING m.id,m.owner_id`, 1, excluded).Scan(&id, &owner)
	if err == nil {
		s.running[id] = true
		s.active.Add(1)
	}
	return
}
func (s *Scheduler) release(id int64) {
	s.mu.Lock()
	delete(s.running, id)
	s.active.Add(-1)
	s.mu.Unlock()
}
func schedulerWait(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
func transientSchedulerError(err error) bool {
	if pgconn.SafeToRetry(err) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01")
}
func (s *Scheduler) worker(ctx context.Context) {
	for ctx.Err() == nil {
		claimCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		id, owner, err := s.claim(claimCtx)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				s.errors.Add(1)
				slog.Warn("scheduler claim failed", "error", err)
			}
			if !schedulerWait(ctx, time.Second) {
				return
			}
			continue
		}
		s.execute(ctx, id, owner)
		s.release(id)
	}
}
func (s *Scheduler) execute(ctx context.Context, id, owner int64) {
	// One bounded budget includes retries. Network check failures are persisted by
	// MonitorService.Check as results and therefore are never retried here.
	jobCtx, cancel := context.WithTimeout(withOwner(ctx, owner), 15*time.Second)
	defer cancel()
	var record CheckRecord
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		record, err = s.service.Check(jobCtx, id)
		if err == nil || !transientSchedulerError(err) || attempt == 2 {
			break
		}
		if !schedulerWait(jobCtx, time.Duration(attempt+1)*100*time.Millisecond) {
			break
		}
	}
	if err != nil {
		s.errors.Add(1)
		if ctx.Err() == nil {
			slog.Warn("scheduled check failed", "monitor_id", id, "error", err)
		}
		return
	}
	s.checks.Add(1)
	if record.Error != "" {
		s.errors.Add(1)
	}
}

// Metrics reports process-local counters, including recorded network failures.
func (s *Scheduler) Metrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintf(w, "# HELP pulse_scheduler_checks_total Persisted scheduled checks.\n# TYPE pulse_scheduler_checks_total counter\npulse_scheduler_checks_total %d\n# HELP pulse_scheduler_errors_total Claim, persistence and recorded check errors.\n# TYPE pulse_scheduler_errors_total counter\npulse_scheduler_errors_total %d\n# HELP pulse_scheduler_active_jobs Currently claimed checks.\n# TYPE pulse_scheduler_active_jobs gauge\npulse_scheduler_active_jobs %d\n", s.checks.Load(), s.errors.Load(), s.active.Load())
}
