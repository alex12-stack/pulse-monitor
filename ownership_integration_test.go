package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestRepositoryOwnershipAndHistory(t *testing.T) {
	ctx, pool := integrationDB(t)
	repo := NewPostgresMonitorRepository(pool)
	var a, b int64
	for i, p := range []*int64{&a, &b} {
		email := fmt.Sprintf("owner-%d-%d@example.com", time.Now().UnixNano(), i)
		if err := pool.QueryRow(ctx, "INSERT INTO users(email,password_hash) VALUES($1,'test-only') RETURNING id", email).Scan(p); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(c, "DELETE FROM users WHERE id=ANY($1::bigint[])", []int64{a, b}); err != nil {
			t.Error(err)
		}
	})
	ac, bc := withOwner(ctx, a), withOwner(ctx, b)
	m, err := repo.Create(ac, "https://example.com", 60)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetByID(bc, m.ID); !errors.Is(err, ErrMonitorNotFound) {
		t.Fatalf("other owner read monitor: %v", err)
	}
	if _, err := repo.UpdateInterval(bc, m.ID, 120); !errors.Is(err, ErrMonitorNotFound) {
		t.Fatalf("other owner updated monitor: %v", err)
	}
	if deleted, err := repo.Delete(bc, m.ID); err != nil || deleted {
		t.Fatal("other owner deleted monitor", err)
	}
	status := 200
	record, err := repo.SaveCheck(ac, CheckRecord{MonitorID: m.ID, StatusCode: &status, DurationMS: 25})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveCheck(bc, CheckRecord{MonitorID: m.ID}); err == nil {
		t.Fatal("other owner appended result")
	}
	history, err := repo.ListChecks(ac, m.ID)
	if err != nil || len(history) != 1 || history[0].ID != record.ID {
		t.Fatalf("history round trip: %+v %v", history, err)
	}
	history, err = repo.ListChecks(bc, m.ID)
	if err != nil || len(history) != 0 {
		t.Fatal("other owner read history", err)
	}
	items, err := repo.List(bc)
	if err != nil || len(items) != 0 {
		t.Fatal("other owner list contains data", err)
	}
	record, err = repo.SaveCheck(ac, CheckRecord{MonitorID: m.ID, Error: "timeout"})
	if err != nil || record.StatusCode != nil {
		t.Fatal("nullable status roundtrip failed", err)
	}
	if deleted, err := repo.Delete(ac, m.ID); err != nil || !deleted {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM check_results WHERE monitor_id=$1", m.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("cascade failed", err)
	}
}
func TestCacheOwnerKeys(t *testing.T) {
	a := monitorListKey(withOwner(context.Background(), 42))
	b := monitorListKey(withOwner(context.Background(), 43))
	if a == b {
		t.Fatal("user caches share key")
	}
}
