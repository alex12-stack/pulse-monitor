package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMonitorHTTPHandlerCreate(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(
		http.MethodPost,
		"/monitors",
		strings.NewReader(
			`{"url":" https://example.com ","interval_seconds":60}`,
		),
	)
	rec := httptest.NewRecorder()

	handler.Create(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf(
			"expected HTTP 201, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if fake.calls != 1 {
		t.Errorf("expected 1 create call, got %d", fake.calls)
	}

	if fake.lastURL != "https://example.com" {
		t.Errorf(
			"expected trimmed URL %q, got %q",
			"https://example.com",
			fake.lastURL,
		)
	}

	var created MonitorRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created monitor: %v", err)
	}

	if created.ID != 42 {
		t.Errorf("expected ID 42, got %d", created.ID)
	}

	if created.URL != "https://example.com" {
		t.Errorf("unexpected URL: %q", created.URL)
	}

	if created.IntervalSeconds != 60 {
		t.Errorf("expected interval 60, got %d", created.IntervalSeconds)
	}
}

func TestMonitorHTTPHandlerList_Empty(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(http.MethodGet, "/monitors", nil)
	rec := httptest.NewRecorder()

	handler.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf(
			"expected HTTP 200, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", got)
	}

	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Errorf("expected empty JSON array, got %q", got)
	}
}

func TestMonitorHTTPHandlerUpdateInterval_OK(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(
		http.MethodPatch,
		"/monitors/42",
		strings.NewReader(`{"interval_seconds":120}`),
	)
	req.SetPathValue("id", "42")
	rec := httptest.NewRecorder()

	handler.UpdateInterval(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf(
			"expected HTTP 200, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", got)
	}

	var updated MonitorRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated monitor: %v", err)
	}

	if updated.ID != 42 {
		t.Errorf("expected ID 42, got %d", updated.ID)
	}

	if updated.IntervalSeconds != 120 {
		t.Errorf("expected interval 120, got %d", updated.IntervalSeconds)
	}

	if fake.updateCalls != 1 {
		t.Errorf("expected 1 update call, got %d", fake.updateCalls)
	}
}

func TestMonitorHTTPHandlerUpdateInterval_NotFound(t *testing.T) {
	fake := &FakeMonitorCreator{notFound: true}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(
		http.MethodPatch,
		"/monitors/42",
		strings.NewReader(`{"interval_seconds":120}`),
	)
	req.SetPathValue("id", "42")
	rec := httptest.NewRecorder()

	handler.UpdateInterval(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf(
			"expected HTTP 404, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if fake.updateCalls != 1 {
		t.Errorf("expected 1 update call, got %d", fake.updateCalls)
	}
}

func TestMonitorHTTPHandlerDelete_OK(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(http.MethodDelete, "/monitors/42", nil)
	req.SetPathValue("id", "42")
	rec := httptest.NewRecorder()

	handler.Delete(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf(
			"expected HTTP 204, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if rec.Body.Len() != 0 {
		t.Errorf("expected empty response body, got %q", rec.Body.String())
	}

	if fake.deleteCalls != 1 {
		t.Errorf("expected 1 delete call, got %d", fake.deleteCalls)
	}
}

func TestMonitorHTTPHandlerDelete_NotFound(t *testing.T) {
	fake := &FakeMonitorCreator{notFound: true}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(http.MethodDelete, "/monitors/42", nil)
	req.SetPathValue("id", "42")
	rec := httptest.NewRecorder()

	handler.Delete(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf(
			"expected HTTP 404, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if fake.deleteCalls != 1 {
		t.Errorf("expected 1 delete call, got %d", fake.deleteCalls)
	}
}

func TestMonitorHTTPHandlerUpdateInterval_InvalidInterval(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(
		http.MethodPatch,
		"/monitors/42",
		strings.NewReader(`{"interval_seconds":5}`),
	)
	req.SetPathValue("id", "42")
	rec := httptest.NewRecorder()

	handler.UpdateInterval(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf(
			"expected HTTP 400, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if fake.updateCalls != 0 {
		t.Errorf("expected 0 update calls, got %d", fake.updateCalls)
	}
}

func TestMonitorHTTPHandlerDelete_InvalidID(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(
		http.MethodDelete,
		"/monitors/abc",
		nil,
	)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()

	handler.Delete(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf(
			"expected HTTP 400, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if fake.deleteCalls != 0 {
		t.Errorf("expected 0 delete calls, got %d", fake.deleteCalls)
	}
}

func TestMonitorHTTPHandlerListChecks_OK(t *testing.T) {
	status := http.StatusOK

	fake := &FakeMonitorCreator{
		checks: []CheckRecord{
			{
				ID:         7,
				MonitorID:  42,
				StatusCode: &status,
				DurationMS: 25,
			},
		},
	}

	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(
		http.MethodGet,
		"/monitors/42/checks",
		nil,
	)
	req.SetPathValue("id", "42")
	rec := httptest.NewRecorder()

	handler.ListChecks(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf(
			"expected HTTP 200, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", got)
	}

	var checks []CheckRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &checks); err != nil {
		t.Fatalf("decode check history: %v", err)
	}

	if len(checks) != 1 {
		t.Fatalf("expected 1 check, got %d", len(checks))
	}

	check := checks[0]

	if check.ID != 7 {
		t.Errorf("expected check ID 7, got %d", check.ID)
	}

	if check.MonitorID != 42 {
		t.Errorf("expected monitor ID 42, got %d", check.MonitorID)
	}

	if check.StatusCode == nil {
		t.Fatal("expected HTTP status, got nil")
	}

	if *check.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", *check.StatusCode)
	}

	if check.DurationMS != 25 {
		t.Errorf("expected duration 25 ms, got %d", check.DurationMS)
	}
}

func TestMonitorHTTPHandlerListChecks_Empty(t *testing.T) {
	fake := &FakeMonitorCreator{}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(
		http.MethodGet,
		"/monitors/42/checks",
		nil,
	)
	req.SetPathValue("id", "42")
	rec := httptest.NewRecorder()

	handler.ListChecks(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf(
			"expected HTTP 200, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Errorf("expected empty JSON array, got %q", got)
	}
}

func TestMonitorHTTPHandlerListChecks_NotFound(t *testing.T) {
	fake := &FakeMonitorCreator{
		notFound: true,
	}
	service := NewMonitorService(fake, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	req := httptest.NewRequest(
		http.MethodGet,
		"/monitors/42/checks",
		nil,
	)
	req.SetPathValue("id", "42")
	rec := httptest.NewRecorder()

	handler.ListChecks(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf(
			"expected HTTP 404, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}
}
