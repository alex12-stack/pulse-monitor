package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func runCheckWorker(ctx context.Context, rabbitURL string, service *MonitorService) error {
	if rabbitURL == "" {
		return errors.New("RABBITMQ_URL required in worker mode")
	}

	conn, err := amqp.Dial(rabbitURL)
	if err != nil {
		return fmt.Errorf("connect worker to RabbitMQ: %w", err)
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open worker channel: %w", err)
	}
	defer ch.Close()

	if err := ch.Qos(1, 0, false); err != nil {
		return fmt.Errorf("set worker prefetch: %w", err)
	}

	deliveries, err := ch.Consume("checks", "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("subscribe to checks: %w", err)
	}

	slog.Info("check worker waiting for jobs", "queue", "checks")
	for {
		select {
		case <-ctx.Done():
			return nil
		case delivery, ok := <-deliveries:
			if !ok {
				return errors.New("RabbitMQ closed worker deliveries")
			}
			if err := processCheckDelivery(ctx, service, delivery); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
	}
}

func processCheckDelivery(
	ctx context.Context,
	service *MonitorService,
	delivery amqp.Delivery,
) error {
	var job CheckJob
	if err := json.Unmarshal(delivery.Body, &job); err != nil ||
		job.JobID == "" || job.MonitorID <= 0 || job.OwnerID <= 0 {
		slog.Warn("reject invalid check job")
		return delivery.Reject(false)
	}

	checkCtx, cancel := context.WithTimeout(withOwner(ctx, job.OwnerID), 15*time.Second)
	defer cancel()

	result, err := service.check(checkCtx, job.MonitorID, job.JobID)
	if errors.Is(err, ErrCheckJobAlreadySaved) {
		if err := delivery.Ack(false); err != nil {
			return fmt.Errorf("ack duplicate check job %s: %w", job.JobID, err)
		}
		slog.Info("check job already saved", "job_id", job.JobID)
		return nil
	}
	if errors.Is(err, ErrMonitorNotFound) {
		slog.Warn("reject job for missing monitor", "job_id", job.JobID)
		return delivery.Reject(false)
	}
	if err != nil {
		return fmt.Errorf("process check job %s: %w", job.JobID, err)
	}

	if err := delivery.Ack(false); err != nil {
		return fmt.Errorf("ack check job %s: %w", job.JobID, err)
	}

	slog.Info("check job completed", "job_id", job.JobID,
		"monitor_id", job.MonitorID, "check_id", result.ID)
	return nil
}
