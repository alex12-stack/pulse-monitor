package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const monitorListCacheKey = "pulse:monitors:list:v1"
const monitorCacheTimeout = 200 * time.Millisecond

type RedisMonitorCache struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRedisMonitorCache(client *redis.Client, ttl time.Duration) *RedisMonitorCache {
	return &RedisMonitorCache{client: client, ttl: ttl}
}
func (c *RedisMonitorCache) GetList(ctx context.Context) ([]MonitorRecord, bool, error) {
	cacheCtx, cancel := context.WithTimeout(ctx, monitorCacheTimeout)
	defer cancel()
	value, err := c.client.Get(cacheCtx, monitorListKey(ctx)).Result()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get monitor list cache: %w", err)
	}
	var monitors []MonitorRecord
	if err := json.Unmarshal([]byte(value), &monitors); err != nil {
		return nil, false, fmt.Errorf("decode monitor list cache: %w", err)
	}
	// A cached list is always an array, including when it is empty.
	if monitors == nil {
		return nil, false, fmt.Errorf("decode monitor list cache: expected array, got null")
	}
	return monitors, true, nil
}
func (c *RedisMonitorCache) SetList(ctx context.Context, monitors []MonitorRecord) error {
	if monitors == nil {
		monitors = []MonitorRecord{}
	}
	value, err := json.Marshal(monitors)
	if err != nil {
		return fmt.Errorf("encode monitor list cache: %w", err)
	}
	cacheCtx, cancel := context.WithTimeout(ctx, monitorCacheTimeout)
	defer cancel()
	if err := c.client.Set(cacheCtx, monitorListKey(ctx), value, c.ttl).Err(); err != nil {
		return fmt.Errorf("set monitor list cache: %w", err)
	}
	return nil
}
func (c *RedisMonitorCache) InvalidateList(ctx context.Context) error {
	cacheCtx, cancel := context.WithTimeout(ctx, monitorCacheTimeout)
	defer cancel()
	if err := c.client.Del(cacheCtx, monitorListKey(ctx)).Err(); err != nil {
		return fmt.Errorf("invalidate monitor list cache: %w", err)
	}
	return nil
}

func monitorListKey(ctx context.Context) string {
	if id := ownerID(ctx); id > 0 {
		return fmt.Sprintf("pulse:user:%d:monitors:list:v1", id)
	}
	return monitorListCacheKey
}
