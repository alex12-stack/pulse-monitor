package main

import (
	"context"
	"strconv"
	"time"

	historyv1 "github.com/alex12-stack/pulse-monitor/gen/history/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func historyViaGRPC(client historyv1.HistoryServiceClient) func(
	context.Context, int64,
) ([]CheckRecord, error) {
	return func(ctx context.Context, monitorID int64) ([]CheckRecord, error) {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()

		ctx = metadata.AppendToOutgoingContext(
			ctx, historyOwnerKey, strconv.FormatInt(ownerID(ctx), 10),
		)

		response, err := client.GetHistory(ctx, &historyv1.GetHistoryRequest{
			MonitorId: monitorID,
		})
		switch status.Code(err) {
		case codes.InvalidArgument:
			return nil, ErrInvalidMonitor
		case codes.NotFound:
			return nil, ErrMonitorNotFound
		}
		if err != nil {
			return nil, err
		}

		records := make([]CheckRecord, 0, len(response.GetChecks()))
		for _, check := range response.GetChecks() {
			record := CheckRecord{
				ID:         check.GetId(),
				MonitorID:  check.GetMonitorId(),
				DurationMS: check.GetDurationMs(),
				Error:      check.GetError(),
				CheckedAt:  check.GetCheckedAt().AsTime(),
			}
			if check.StatusCode != nil {
				code := int(*check.StatusCode)
				record.StatusCode = &code
			}
			records = append(records, record)
		}
		return records, nil
	}
}
