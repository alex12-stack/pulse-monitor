package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMonitorHTTPHandlerCreate_Postgres(t *testing.T) {
	ctx, pool := integrationDB(t)

	repo := NewPostgresMonitorRepository(pool)
	service := NewMonitorService(repo, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	testURL := testMonitorURL(t)

	body := `{"url":" ` + testURL + ` ","interval_seconds":60}`

	req := httptest.NewRequest(
		http.MethodPost,
		"/monitors",
		strings.NewReader(body),
	)
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()

	handler.Create(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf(
			"expected HTTP 201, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	var created MonitorRecord

	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created monitor: %v", err)
	}

	if created.ID <= 0 {
		t.Fatalf("expected positive monitor ID, got %d", created.ID)
	}

	cleanupMonitor(t, pool, created.ID)

	if created.URL != testURL {
		t.Errorf("expected URL %q, got %q", testURL, created.URL)
	}

	if created.IntervalSeconds != 60 {
		t.Errorf("expected interval seconds 60 got %d", created.IntervalSeconds)
	}

	var saved MonitorRecord

	query := `SELECT id,url,interval_seconds
	FROM monitors
	WHERE id = $1`

	row := pool.QueryRow(ctx, query, created.ID)

	err := row.Scan(&saved.ID, &saved.URL, &saved.IntervalSeconds)

	if err != nil {
		t.Fatalf("filling saved %v", err)
	}

	if saved.URL != testURL {
		t.Errorf("expected stored URL %q, got %q", testURL, saved.URL)
	}
	if saved.IntervalSeconds != 60 {
		t.Errorf("expected interval seconds 60 got %d", saved.IntervalSeconds)
	}
}

func TestMonitorHTTPHandlerCreate_Postgres_InvalidInterval(t *testing.T) {
	ctx, pool := integrationDB(t)

	repo := NewPostgresMonitorRepository(pool)
	service := NewMonitorService(repo, nil, nil)
	handler := NewMonitorHTTPHandler(service)

	testURL := testMonitorURL(t)

	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()

		_, err := pool.Exec(
			cleanupCtx,
			"DELETE FROM monitors WHERE url = $1",
			testURL,
		)
		if err != nil {
			t.Errorf("cleanup invalid monitor: %v", err)
		}
	})

	body := `{"url":" ` + testURL + ` ","interval_seconds":5}`

	req := httptest.NewRequest(
		http.MethodPost,
		"/monitors",
		strings.NewReader(body),
	)

	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()

	handler.Create(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf(
			"expected HTTP 400, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	var count int

	err := pool.QueryRow(
		ctx,
		"SELECT COUNT(*) FROM monitors WHERE url = $1",
		testURL,
	).Scan(&count)

	if err != nil {
		t.Fatalf("count monitors: %v", err)
	}

	if count != 0 {
		t.Errorf("expected 0 saved monitors, got %d", count)
	}
}
