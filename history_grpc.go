package main

import (
	"context"
	"errors"

	historyv1 "github.com/alex12-stack/pulse-monitor/gen/history/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type historyGRPCServer struct {
	historyv1.UnimplementedHistoryServiceServer
	service *MonitorService
}

func (s *historyGRPCServer) GetHistory(
	ctx context.Context,
	req *historyv1.GetHistoryRequest,
) (*historyv1.GetHistoryResponse, error) {
	if ownerID(ctx) <= 0 {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	records, err := s.service.ListChecks(ctx, req.GetMonitorId())
	switch {
	case errors.Is(err, ErrInvalidMonitor):
		return nil, status.Error(codes.InvalidArgument, "invalid monitor ID")
	case errors.Is(err, ErrMonitorNotFound):
		return nil, status.Error(codes.NotFound, "monitor not found")
	case err != nil:
		return nil, status.Error(codes.Internal, "could not read history")
	}

	checks := make([]*historyv1.CheckResult, 0, len(records))
	for _, record := range records {
		check := &historyv1.CheckResult{
			Id:         record.ID,
			MonitorId:  record.MonitorID,
			DurationMs: record.DurationMS,
			Error:      record.Error,
			CheckedAt:  timestamppb.New(record.CheckedAt),
		}

		if record.StatusCode != nil {
			code := int32(*record.StatusCode)
			check.StatusCode = &code
		}

		checks = append(checks, check)
	}

	return &historyv1.GetHistoryResponse{Checks: checks}, nil
}