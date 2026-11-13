package main

import (
	"context"
	"errors"
	"testing"
)

type FakeMonitorCreator struct {
	calls   int
	lastURL string
}

func (f *FakeMonitorCreator) Create(
	ctx context.Context,
	url string,
	intervalSeconds int,
) (MonitorRecord, error) {
	f.calls++
	f.lastURL = url

	return MonitorRecord{
		ID:              42,
		URL:             url,
		IntervalSeconds: intervalSeconds,
	}, nil
}

func TestMonitorServiceCreateValidation(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake)
	_, err := service.Create(context.Background(), "hello", 60)
	if !errors.Is(err, ErrInvalidMonitor) {
		t.Fatalf("expected ErrInvalidMonitor for URL without scheme and hostname, got %v", err)
	}
	if fake.calls != 0 {
		t.Fatalf(
			"repository must not be called for invalid URL: got %d calls",
			fake.calls,
		)
	}
}
