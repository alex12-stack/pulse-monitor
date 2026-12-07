package main

import "time"

type CheckRecord struct {
	ID         int64     `json:"id"`
	MonitorID  int64     `json:"monitor_id"`
	StatusCode *int      `json:"status_code"`
	DurationMS int64     `json:"duration_ms"`
	Error      string    `json:"error"`
	CheckedAt  time.Time `json:"checked_at"`
	JobID      string    `json:"-"`
}
