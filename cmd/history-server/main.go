package main

import (
	"context"
	"log"
	"net"

	historyv1 "github.com/alex12-stack/pulse-monitor/gen/history/v1"
	"google.golang.org/grpc"
)

type historyServer struct {
	historyv1.UnimplementedHistoryServiceServer
}

func (s *historyServer) GetHistory(
	_ context.Context,
	req *historyv1.GetHistoryRequest,
) (*historyv1.GetHistoryResponse, error) {
	monitorID := req.GetMonitorId()
	log.Printf("GetHistory: monitor_id=%d", monitorID)

	statusCode := int32(200)

	return &historyv1.GetHistoryResponse{
		Checks: []*historyv1.CheckResult{
			{
				Id:         1,
				MonitorId:  monitorID,
				StatusCode: &statusCode,
				DurationMs: 120,
			},
		},
	}, nil
}

func main() {
	listener, err := net.Listen("tcp", "127.0.0.1:50052")
	if err != nil {
		log.Fatal(err)
	}

	server := grpc.NewServer()
	historyv1.RegisterHistoryServiceServer(server, &historyServer{})

	log.Printf("gRPC server listening on %s", listener.Addr())
	if err := server.Serve(listener); err != nil {
		log.Fatal(err)
	}
}
