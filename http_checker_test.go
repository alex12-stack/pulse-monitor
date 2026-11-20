package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPChecker_OK(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		},
	))
	t.Cleanup(server.Close)
	checker := NewHTTPChecker(server.Client())
	result, err := checker.Check(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("expected no errors got %v", err)
	}
	if result.StatusCode != 200 {
		t.Errorf("expected StatusCode 200 got %d", result.StatusCode)
	}
	if result.Duration <= 0 {
		t.Errorf("expected duration > 0, got %v", result.Duration)
	}
}

func TestHTTPChecker_ServiceUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		},
	))
	t.Cleanup(server.Close)
	checker := NewHTTPChecker(server.Client())
	result, err := checker.Check(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("expected no errors got %v", err)
	}
	if result.StatusCode != 503 {
		t.Errorf("expected StatusCode 503 got %d", result.StatusCode)
	}
}

func TestHTTPChecker_Timeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		},
	))
	t.Cleanup(server.Close)
	checker := NewHTTPChecker(server.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	result, err := checker.Check(ctx, server.URL)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected errors.Is(err,context.DeadlineExceeded) = true")
	}
	if result.StatusCode != 0 {
		t.Errorf("expected StatusCode = 0 got %d", result.StatusCode)
	}

}
