package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMonitorHTTPHandlerCreate(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(
		http.MethodPost,
		"/monitors",
		strings.NewReader(`{"url":" https://example.com ","interval_seconds":60}`),
	)

	rec := httptest.NewRecorder()
	handler.Create(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected HTTP 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}

	if fake.calls != 1 {
		t.Fatalf("expected repository to be called once, got %d calls", fake.calls)
	}

	if fake.lastURL != "https://example.com" {
		t.Fatalf("expected trimmed URL, got %q", fake.lastURL)
	}
}
