package main

import (
	"context"
	"errors"
	"testing"
)

type FakeMonitorCreator struct {
	calls       int
	lastURL     string
	updateCalls int
	deleteCalls int
	notFound    bool
	savedCheck  CheckRecord
	saveCalls   int
	checks      []CheckRecord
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

func (f *FakeMonitorCreator) List(ctx context.Context) ([]MonitorRecord, error) {
	return []MonitorRecord{}, nil
}

func (f *FakeMonitorCreator) UpdateInterval(
	ctx context.Context,
	id int64,
	intervalSeconds int,
) (MonitorRecord, error) {
	f.updateCalls++

	if f.notFound {
		return MonitorRecord{}, ErrMonitorNotFound
	}

	return MonitorRecord{
		ID:              id,
		URL:             "https://example.com",
		IntervalSeconds: intervalSeconds,
	}, nil
}

func (f *FakeMonitorCreator) Delete(
	ctx context.Context,
	id int64,
) (bool, error) {
	f.deleteCalls++
	return !f.notFound, nil
}

func TestMonitorServiceCreateValidation(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake, nil, nil)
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

func (f *FakeMonitorCreator) GetByID(
	ctx context.Context,
	id int64,
) (MonitorRecord, error) {
	if f.notFound {
		return MonitorRecord{}, ErrMonitorNotFound
	}

	return MonitorRecord{
		ID:              id,
		URL:             "https://example.com",
		IntervalSeconds: 60,
	}, nil
}

func (f *FakeMonitorCreator) SaveCheck(
	ctx context.Context,
	result CheckRecord,
) (CheckRecord, error) {
	f.saveCalls++
	result.ID = 1
	f.savedCheck = result
	return result, nil
}

func (f *FakeMonitorCreator) ListChecks(
	ctx context.Context,
	monitorID int64,
) ([]CheckRecord, error) {
	if f.checks == nil {
		return []CheckRecord{}, nil
	}

	return f.checks, nil
}
