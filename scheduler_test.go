package main

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSchedulerCanceledRunAndWorkerBounds(t *testing.T) {
	for _, tc := range []struct{ input, want int }{{-1, 1}, {0, 1}, {3, 3}, {999999, 32}} {
		s := NewScheduler(nil, nil, tc.input)
		if s.workers != tc.want {
			t.Fatalf("workers=%d, want %d", s.workers, tc.want)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		done := make(chan struct{})
		go func() { s.Run(ctx); close(done) }()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("canceled scheduler blocked")
		}
	}
}
func TestSchedulerMetrics(t *testing.T) {
	s := NewScheduler(nil, nil, 1)
	s.checks.Add(5)
	s.errors.Add(2)
	s.active.Add(1)
	w := httptest.NewRecorder()
	s.Metrics(w, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{"pulse_scheduler_checks_total 5\n", "pulse_scheduler_errors_total 2\n", "pulse_scheduler_active_jobs 1\n"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %q in metrics", want)
		}
	}
}
func TestSchedulerWaitCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if schedulerWait(ctx, time.Hour) {
		t.Fatal("canceled wait continued")
	}
}

func TestSchedulerAtomicClaims(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("requires DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("pulse_scheduler_test_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// A dedicated schema guarantees this test never claims application monitors.
	_, err = pool.Exec(ctx, `CREATE TABLE users(id bigint PRIMARY KEY);
 CREATE TABLE monitors(id bigint PRIMARY KEY,owner_id bigint REFERENCES users(id),interval_seconds int NOT NULL,next_check_at timestamptz NOT NULL);
 INSERT INTO users VALUES(1);
 INSERT INTO monitors SELECT n,1,60,NOW()-INTERVAL '1 hour' FROM generate_series(1,8) n;
 INSERT INTO monitors VALUES(9,NULL,60,NOW()-INTERVAL '1 hour')`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewScheduler(pool, nil, 12)
	var wg sync.WaitGroup
	ids := make(chan int64, 12)
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, owner, err := s.claim(ctx)
			if errors.Is(err, pgx.ErrNoRows) {
				return
			}
			if err != nil {
				errs <- err
				return
			}
			if owner != 1 {
				errs <- fmt.Errorf("wrong owner %d", owner)
			}
			ids <- id
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	seen := map[int64]bool{}
	for id := range ids {
		if seen[id] {
			t.Errorf("duplicate claim %d", id)
		}
		seen[id] = true
		s.release(id)
	}
	if len(seen) != 8 {
		t.Fatalf("claimed %d, want 8", len(seen))
	}
	if s.active.Load() != 0 {
		t.Fatal("active jobs not released")
	}
	if _, _, err := s.claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected no due owned monitor, got %v", err)
	}
}
