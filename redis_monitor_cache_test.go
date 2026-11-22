package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// This test uses only a disposable Redis specified explicitly by the caller.
// It verifies our JSON/TTL/miss/invalidation contract, not Redis commands themselves.
func TestRedisMonitorCacheContract(t *testing.T) {
	addr := os.Getenv("REDIS_CACHE_TEST_ADDR")
	if addr == "" {
		t.Skip("requires disposable Redis via REDIS_CACHE_TEST_ADDR")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := openRedis(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	exists, err := client.Exists(ctx, monitorListCacheKey).Result()
	if err != nil {
		t.Fatal(err)
	}
	if exists != 0 {
		t.Fatal("test key already exists; use a disposable Redis")
	}
	t.Cleanup(func() {
		c, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		if err := client.Del(c, monitorListCacheKey).Err(); err != nil {
			t.Error(err)
		}
	})
	cache := NewRedisMonitorCache(client, 30*time.Second)
	_, found, err := cache.GetList(ctx)
	if err != nil || found {
		t.Fatalf("expected miss, found=%v err=%v", found, err)
	}
	if err := cache.SetList(ctx, nil); err != nil {
		t.Fatal(err)
	}
	value, err := client.Get(ctx, monitorListCacheKey).Result()
	if err != nil || value != "[]" {
		t.Fatalf("expected JSON [], got %q err=%v", value, err)
	}
	items, found, err := cache.GetList(ctx)
	if err != nil || !found || len(items) != 0 {
		t.Fatalf("empty list was not a hit: %v %v %v", items, found, err)
	}
	ttl, err := client.PTTL(ctx, monitorListCacheKey).Result()
	if err != nil || ttl <= 0 || ttl > 30*time.Second {
		t.Fatalf("wrong cache TTL: %v err=%v", ttl, err)
	}
	if err := cache.SetList(ctx, []MonitorRecord{{ID: 42, URL: "https://example.com", IntervalSeconds: 60}}); err != nil {
		t.Fatal(err)
	}
	items, found, err = cache.GetList(ctx)
	if err != nil || !found || len(items) != 1 || items[0].ID != 42 || items[0].URL != "https://example.com" || items[0].IntervalSeconds != 60 {
		t.Fatalf("JSON round trip failed: %v %v %v", items, found, err)
	}
	if err := client.Set(ctx, monitorListCacheKey, "broken-json", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	_, found, err = cache.GetList(ctx)
	if err == nil || found {
		t.Fatal("invalid JSON was accepted as a cache hit")
	}
	if err := cache.InvalidateList(ctx); err != nil {
		t.Fatal(err)
	}
	_, found, err = cache.GetList(ctx)
	if err != nil || found {
		t.Fatalf("invalidation did not remove data: %v %v", found, err)
	}
	if err := cache.InvalidateList(ctx); err != nil {
		t.Fatal("missing key invalidation should succeed", err)
	}
}
