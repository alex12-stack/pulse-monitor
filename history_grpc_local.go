package main

import (
	"context"
	"net"
	"strconv"

	historyv1 "github.com/alex12-stack/pulse-monitor/gen/history/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

const historyOwnerKey = "pulse-owner-id"

func newLocalHistoryClient(service *MonitorService) (
	historyv1.HistoryServiceClient, func(), error,
) {
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer(grpc.UnaryInterceptor(historyOwnerInterceptor))
	historyv1.RegisterHistoryServiceServer(server, &historyGRPCServer{service: service})

	conn, err := grpc.NewClient(
		"passthrough:///pulse-history",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		_ = listener.Close()
		return nil, nil, err
	}

	go func() { _ = server.Serve(listener) }()

	closeHistory := func() {
		_ = conn.Close()
		server.Stop()
		_ = listener.Close()
	}
	return historyv1.NewHistoryServiceClient(conn), closeHistory, nil
}

func historyOwnerInterceptor(
	ctx context.Context,
	req any,
	_ *grpc.UnaryServerInfo,
	next grpc.UnaryHandler,
) (any, error) {
	values := metadata.ValueFromIncomingContext(ctx, historyOwnerKey)
	if len(values) != 1 {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	id, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || id <= 0 {
		return nil, status.Error(codes.Unauthenticated, "invalid owner")
	}

	return next(withOwner(ctx, id), req)
}
