package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteJSONError(t *testing.T) {
	recorder := httptest.NewRecorder()
	writeJSONError(recorder, http.StatusBadRequest, "bad_request", "Invalid data")

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400, got %d", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); contentType != "application/json" {
		t.Fatalf("expected application/json, got %q", contentType)
	}

	var response APIErrorResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode JSON error response: %v", err)
	}
	if response.Error.Code != "bad_request" || response.Error.Message != "Invalid data" {
		t.Fatalf("unexpected error response: %+v", response.Error)
	}
}
