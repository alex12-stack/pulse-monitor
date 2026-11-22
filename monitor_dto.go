package main

type CreateMonitorRequest struct {
	URL             string `json:"url"`
	IntervalSeconds int    `json:"interval_seconds"`
}

type UpdateMonitorIntervalRequest struct {
	IntervalSeconds int `json:"interval_seconds"`
}
