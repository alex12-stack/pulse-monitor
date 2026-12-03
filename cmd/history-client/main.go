package main

import (
	"context"
	"fmt"
	"log"
	"time"

	historyv1 "github.com/alex12-stack/pulse-monitor/gen/history/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	conn, err := grpc.NewClient(
		"127.0.0.1:50052",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	client := historyv1.NewHistoryServiceClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	request := &historyv1.GetHistoryRequest{MonitorId: 7}
	response, err := client.GetHistory(ctx, request)
	if err != nil {
		log.Fatal(err)
	}

	for _, check := range response.GetChecks() {
		fmt.Printf(
			"monitor_id=%d status=%d duration=%dms\n",
			check.GetMonitorId(),
			check.GetStatusCode(),
			check.GetDurationMs(),
		)
	}
}
