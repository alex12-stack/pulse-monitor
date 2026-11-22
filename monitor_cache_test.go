package main

import (
	"context"
	"errors"
	"testing"
)

// These doubles replace external storage; assertions exercise MonitorService decisions.
type cacheRepository struct {
	FakeMonitorCreator
	items     []MonitorRecord
	listCalls int
	failure   error
}

func (r *cacheRepository) List(ctx context.Context) ([]MonitorRecord, error) {
	r.listCalls++
	return r.items, r.failure
}
func (r *cacheRepository) Create(ctx context.Context, u string, i int) (MonitorRecord, error) {
	if r.failure != nil {
		return MonitorRecord{}, r.failure
	}
	m := MonitorRecord{ID: 42, URL: u, IntervalSeconds: i}
	r.items = append(r.items, m)
	return m, nil
}
func (r *cacheRepository) UpdateInterval(ctx context.Context, id int64, i int) (MonitorRecord, error) {
	if r.failure != nil {
		return MonitorRecord{}, r.failure
	}
	for n := range r.items {
		if r.items[n].ID == id {
			r.items[n].IntervalSeconds = i
			return r.items[n], nil
		}
	}
	return MonitorRecord{}, ErrMonitorNotFound
}
func (r *cacheRepository) Delete(ctx context.Context, id int64) (bool, error) {
	if r.failure != nil {
		return false, r.failure
	}
	for n := range r.items {
		if r.items[n].ID == id {
			r.items = append(r.items[:n], r.items[n+1:]...)
			return true, nil
		}
	}
	return false, nil
}

type memoryMonitorCache struct {
	items                        []MonitorRecord
	found                        bool
	readErr, writeErr, deleteErr error
	writes, deletes              int
}

func (c *memoryMonitorCache) GetList(ctx context.Context) ([]MonitorRecord, bool, error) {
	return append([]MonitorRecord{}, c.items...), c.found, c.readErr
}
func (c *memoryMonitorCache) SetList(ctx context.Context, v []MonitorRecord) error {
	c.writes++
	if c.writeErr != nil {
		return c.writeErr
	}
	c.items = append([]MonitorRecord{}, v...)
	c.found = true
	return nil
}
func (c *memoryMonitorCache) InvalidateList(ctx context.Context) error {
	c.deletes++
	if c.deleteErr != nil {
		return c.deleteErr
	}
	c.found = false
	return nil
}

func TestMonitorServiceListCache(t *testing.T) {
	for _, tc := range []struct {
		name              string
		found, empty      bool
		readErr, writeErr error
		wantRepo          int
	}{
		{name: "hit", found: true, wantRepo: 0},
		{name: "empty hit", found: true, empty: true, wantRepo: 0},
		{name: "miss", wantRepo: 1},
		{name: "Redis read failure", readErr: errors.New("offline"), wantRepo: 1},
		{name: "Redis write failure", writeErr: errors.New("offline"), wantRepo: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := []MonitorRecord{{ID: 42, URL: "https://example.com", IntervalSeconds: 60}}
			if tc.empty {
				items = []MonitorRecord{}
			}
			repo := &cacheRepository{items: items}
			cache := &memoryMonitorCache{items: items, found: tc.found, readErr: tc.readErr, writeErr: tc.writeErr}
			service := NewMonitorService(repo, nil, cache)
			got, err := service.List(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(items) {
				t.Fatalf("expected %d items, got %v", len(items), got)
			}
			if len(got) > 0 && got[0].ID != 42 {
				t.Fatalf("wrong monitor: %+v", got)
			}
			if repo.listCalls != tc.wantRepo {
				t.Errorf("expected %d database reads, got %d", tc.wantRepo, repo.listCalls)
			}
			if tc.wantRepo == 1 && cache.writes != 1 {
				t.Error("database result was not offered to cache")
			}
			if !tc.found && tc.writeErr == nil && tc.readErr == nil {
				_, err = service.List(context.Background())
				if err != nil || repo.listCalls != 1 {
					t.Fatal("second read did not use populated cache")
				}
			}
		})
	}
}
func TestMonitorServiceListDatabaseFailure(t *testing.T) {
	failure := errors.New("database offline")
	repo := &cacheRepository{failure: failure}
	cache := &memoryMonitorCache{}
	_, err := NewMonitorService(repo, nil, cache).List(context.Background())
	if !errors.Is(err, failure) {
		t.Fatalf("expected database error, got %v", err)
	}
	if cache.writes != 0 {
		t.Fatal("cached failed database read")
	}
}
func TestMonitorServiceListCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repo := &cacheRepository{}
	cache := &memoryMonitorCache{}
	_, err := NewMonitorService(repo, nil, cache).List(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if repo.listCalls != 0 {
		t.Fatal("queried database with cancelled request")
	}
}
func TestMonitorServiceInvalidatesList(t *testing.T) {
	for _, op := range []string{"create", "update", "delete"} {
		t.Run(op, func(t *testing.T) {
			repo := &cacheRepository{items: []MonitorRecord{{ID: 42, URL: "https://example.com", IntervalSeconds: 60}}}
			cache := &memoryMonitorCache{}
			s := NewMonitorService(repo, nil, cache)
			ctx := context.Background()
			if _, err := s.List(ctx); err != nil {
				t.Fatal(err)
			}
			switch op {
			case "create":
				if _, err := s.Create(ctx, "https://new.example.com", 120); err != nil {
					t.Fatal(err)
				}
			case "update":
				if _, err := s.UpdateInterval(ctx, 42, 120); err != nil {
					t.Fatal(err)
				}
			case "delete":
				if _, err := s.Delete(ctx, 42); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.List(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if cache.deletes != 1 || repo.listCalls != 2 {
				t.Fatalf("cache was not invalidated: deletes=%d reads=%d", cache.deletes, repo.listCalls)
			}
			switch op {
			case "create":
				if len(got) != 2 {
					t.Fatal(got)
				}
			case "update":
				if len(got) != 1 || got[0].IntervalSeconds != 120 {
					t.Fatal(got)
				}
			case "delete":
				if len(got) != 0 {
					t.Fatal(got)
				}
			}
		})
	}
}
func TestMonitorServiceMutationCacheFailure(t *testing.T) {
	for _, op := range []string{"create", "update", "delete"} {
		t.Run(op, func(t *testing.T) {
			repo := &cacheRepository{items: []MonitorRecord{{ID: 42, IntervalSeconds: 60}}}
			cache := &memoryMonitorCache{deleteErr: errors.New("Redis offline")}
			s := NewMonitorService(repo, nil, cache)
			var err error
			switch op {
			case "create":
				_, err = s.Create(context.Background(), "https://example.com", 60)
			case "update":
				_, err = s.UpdateInterval(context.Background(), 42, 120)
			case "delete":
				_, err = s.Delete(context.Background(), 42)
			}
			if err != nil {
				t.Fatalf("cache failure hid database success: %v", err)
			}
			if cache.deletes != 1 {
				t.Fatal("no invalidation attempted")
			}
		})
	}
}
func TestMonitorServiceFailedMutationKeepsCache(t *testing.T) {
	for _, tc := range []struct {
		name      string
		dbFailure bool
		id        int64
		interval  int
	}{
		{"database error", true, 42, 60}, {"invalid ID", false, -1, 60}, {"invalid interval", false, 42, 5}, {"missing monitor", false, 999, 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &cacheRepository{}
			if tc.dbFailure {
				repo.failure = errors.New("database offline")
			}
			cache := &memoryMonitorCache{found: true}
			s := NewMonitorService(repo, nil, cache)
			_, err := s.UpdateInterval(context.Background(), tc.id, tc.interval)
			if err == nil {
				t.Fatal("expected update failure")
			}
			if cache.deletes != 0 {
				t.Fatal("invalidated cache after failed update")
			}
		})
	}
	repo := &cacheRepository{}
	cache := &memoryMonitorCache{found: true}
	deleted, err := NewMonitorService(repo, nil, cache).Delete(context.Background(), 999)
	if err != nil || deleted || cache.deletes != 0 {
		t.Fatal("missing delete invalidated cache")
	}
}
