package main

import "context"

type MonitorCache interface {
	GetList(ctx context.Context) ([]MonitorRecord, bool, error)
	SetList(ctx context.Context, monitors []MonitorRecord) error
	InvalidateList(ctx context.Context) error
}
