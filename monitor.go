package main

type MonitorRecord struct {
	ID              int64  `json:"id"`
	URL             string `json:"url"`
	IntervalSeconds int    `json:"interval_seconds"`
}
