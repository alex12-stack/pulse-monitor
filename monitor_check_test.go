package main

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

type FakeMonitorChecker struct {
	result CheckResult
	err    error
	calls  int
}

func (f *FakeMonitorChecker) Check(
	ctx context.Context,
	targetURL string,
) (CheckResult, error) {
	f.calls++
	return f.result, f.err
}

func TestMonitorServiceCheck_OK(t *testing.T) {
	repo := &FakeMonitorCreator{}
	checker := &FakeMonitorChecker{
		result: CheckResult{
			StatusCode: http.StatusOK,
			Duration:   25 * time.Millisecond,
		},
	}
	service := NewMonitorService(repo, checker, nil)

	saved, err := service.Check(context.Background(), 42)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if checker.calls != 1 {
		t.Errorf("expected 1 checker call, got %d", checker.calls)
	}

	if repo.saveCalls != 1 {
		t.Fatalf("expected 1 save call, got %d", repo.saveCalls)
	}

	record := repo.savedCheck

	if record.MonitorID != 42 {
		t.Errorf("expected monitor ID 42, got %d", record.MonitorID)
	}

	if record.StatusCode == nil {
		t.Fatal("expected HTTP status, got nil")
	}

	if *record.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", *record.StatusCode)
	}

	if record.DurationMS != 25 {
		t.Errorf("expected duration 25 ms, got %d", record.DurationMS)
	}

	if record.Error != "" {
		t.Errorf("expected empty error, got %q", record.Error)
	}

	if saved.ID != 1 {
		t.Errorf("expected saved check ID 1, got %d", saved.ID)
	}
}

func TestMonitorServiceCheck_NetworkError(t *testing.T) {
	networkErr := errors.New("connection refused")
	repo := &FakeMonitorCreator{}
	checker := &FakeMonitorChecker{
		result: CheckResult{
			Duration: 15 * time.Millisecond,
		},
		err: networkErr,
	}
	service := NewMonitorService(repo, checker, nil)

	saved, err := service.Check(context.Background(), 42)
	if err != nil {
		t.Fatalf("expected network failure to be saved, got error: %v", err)
	}

	if checker.calls != 1 {
		t.Errorf("expected 1 checker call, got %d", checker.calls)
	}

	if repo.saveCalls != 1 {
		t.Fatalf("expected 1 save call, got %d", repo.saveCalls)
	}

	record := repo.savedCheck

	if record.MonitorID != 42 {
		t.Errorf("expected monitor ID 42, got %d", record.MonitorID)
	}

	if record.StatusCode != nil {
		t.Errorf("expected nil status, got %d", *record.StatusCode)
	}

	if record.DurationMS != 15 {
		t.Errorf("expected duration 15 ms, got %d", record.DurationMS)
	}

	if record.Error != networkErr.Error() {
		t.Errorf(
			"expected error %q, got %q",
			networkErr.Error(),
			record.Error,
		)
	}

	if saved.ID != 1 {
		t.Errorf("expected saved check ID 1, got %d", saved.ID)
	}
}

func TestMonitorServiceCheck_NotFound(t *testing.T) {
	repo := &FakeMonitorCreator{
		notFound: true,
	}
	checker := &FakeMonitorChecker{}
	service := NewMonitorService(repo, checker, nil)

	_, err := service.Check(context.Background(), 42)

	if !errors.Is(err, ErrMonitorNotFound) {
		t.Errorf("expected ErrMonitorNotFound, got %v", err)
	}

	if checker.calls != 0 {
		t.Errorf("expected 0 checker calls, got %d", checker.calls)
	}

	if repo.saveCalls != 0 {
		t.Errorf("expected 0 save calls, got %d", repo.saveCalls)
	}
}
