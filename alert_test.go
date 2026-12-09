package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestEvaluateAlert(t *testing.T) {
	for _, tc := range []struct {
		name         string
		success      []bool
		events       []alertEvent
		wantFailures int
	}{
		{"down and recovery", []bool{false, false, false, false, true, true}, []alertEvent{"", "", alertDown, "", alertRecovered, ""}, 0},
		{"success breaks failure streak", []bool{false, false, true, false}, []alertEvent{"", "", "", ""}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var state alertState
			now := time.Now()
			for i, success := range tc.success {
				next, event := evaluateAlert(state, success, now.Add(time.Duration(i)*time.Second))
				if event != tc.events[i] {
					t.Fatalf("check %d: event = %q, want %q", i+1, event, tc.events[i])
				}
				state = next
			}
			if state.failures != tc.wantFailures || state.openedAt != nil {
				t.Fatalf("unexpected final state: %+v", state)
			}
		})
	}
}

func TestAlertOutbox_Postgres(t *testing.T) {
	ctx, pool := integrationDB(t)
	repo := NewPostgresMonitorRepository(pool)
	monitor, err := repo.Create(ctx, testMonitorURL(t), 60)
	if err != nil {
		t.Fatal(err)
	}
	cleanupMonitor(t, pool, monitor.ID)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, "DELETE FROM alert_outbox WHERE payload->>'monitor_id' = $1", fmt.Sprint(monitor.ID)); err != nil {
			t.Errorf("clean up alert outbox: %v", err)
		}
	})
	failure := 503
	job := CheckRecord{MonitorID: monitor.ID, StatusCode: &failure, JobID: fmt.Sprintf("alert-test-%d", monitor.ID)}
	if _, err := repo.SaveCheck(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveCheck(ctx, job); !errors.Is(err, ErrCheckJobAlreadySaved) {
		t.Fatalf("duplicate job: %v", err)
	}
	want := []string{"", "DOWN", "", "RECOVERED", ""}
	for i, status := range []int{503, 503, 503, 200, 200} {
		saved, err := repo.SaveCheck(ctx, CheckRecord{MonitorID: monitor.ID, StatusCode: &status})
		if err != nil {
			t.Fatal(err)
		}
		var event string
		err = pool.QueryRow(ctx, `
			SELECT coalesce((SELECT payload->>'event' FROM alert_outbox WHERE check_id = $1), '')
		`, saved.ID).Scan(&event)
		if err != nil || event != want[i] {
			t.Fatalf("check %d: event = %q, want %q, error = %v", i+2, event, want[i], err)
		}
	}
	var count int
	err = pool.QueryRow(ctx, "SELECT count(*) FROM alert_outbox WHERE payload->>'monitor_id' = $1", fmt.Sprint(monitor.ID)).Scan(&count)
	if err != nil || count != 2 {
		t.Fatalf("outbox contains %d events, want 2; err = %v", count, err)
	}
}

func TestTelegramAlertRetry(t *testing.T) {
	requests := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(requests) == 0 {
			requests <- struct{}{}
			w.WriteHeader(429)
			fmt.Fprint(w, `{"ok":false,"error_code":429,"parameters":{"retry_after":1}}`)
			return
		}
		requests <- struct{}{}
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer server.Close()
	sender := telegramSender{client: server.Client(), url: server.URL, chatID: "123"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	err := sender.sendWithRetry(ctx, alertNotification{MonitorID: 42, Event: alertDown})
	if err != nil || len(requests) != 2 || time.Since(start) < time.Second {
		t.Fatalf("expected a delayed retry, got %d attempts in %v, error %v", len(requests), time.Since(start), err)
	}
}

func TestTelegramAlertPermanentFailure(t *testing.T) {
	requests := make(chan struct{}, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- struct{}{}
		w.WriteHeader(401)
		fmt.Fprint(w, `{"ok":false,"error_code":401}`)
	}))
	defer server.Close()
	sender := telegramSender{client: server.Client(), url: server.URL, chatID: "123"}
	if err := sender.sendWithRetry(context.Background(), alertNotification{Event: alertDown}); err == nil || len(requests) != 1 {
		t.Fatalf("expected permanent error on first attempt, got %v after %d attempts", err, len(requests))
	}
}
