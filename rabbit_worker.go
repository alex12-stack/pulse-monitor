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

const checkRetryQueue = "checks.retry"
const checkFailedQueue = "checks.failed"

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

	_, err = ch.QueueDeclare(checkRetryQueue, true, false, false, false, amqp.Table{
		"x-message-ttl":             int32(15_000),
		"x-dead-letter-exchange":    "",
		"x-dead-letter-routing-key": "checks",
	})
	if err != nil {
		return fmt.Errorf("declare %s: %w", checkRetryQueue, err)
	}
	if _, err := ch.QueueDeclare(checkFailedQueue, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare %s: %w", checkFailedQueue, err)
	}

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
			if err := processCheckDelivery(ctx, conn, service, delivery); err != nil {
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
	conn *amqp.Connection,
	service *MonitorService,
	delivery amqp.Delivery,
) error {
	var job CheckJob
	if err := json.Unmarshal(delivery.Body, &job); err != nil ||
		job.JobID == "" || job.MonitorID <= 0 || job.OwnerID <= 0 || job.Attempt < 0 {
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
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if job.Attempt >= 1 {
			job.FailureReason = "retry_exhausted"
			publishCtx, cancelPublish := context.WithTimeout(ctx, 3*time.Second)
			defer cancelPublish()
			if publishErr := publishCheckJobTo(publishCtx, conn, checkFailedQueue, job); publishErr != nil {
				return fmt.Errorf("send check job %s to failed queue: %w", job.JobID, publishErr)
			}
			if ackErr := delivery.Ack(false); ackErr != nil {
				return fmt.Errorf("ack failed check job %s: %w", job.JobID, ackErr)
			}
			slog.Warn("check job moved to failed queue",
				"job_id", job.JobID, "attempt", job.Attempt, "error", err)
			return nil
		}

		job.Attempt++
		publishCtx, cancelPublish := context.WithTimeout(ctx, 3*time.Second)
		defer cancelPublish()
		if err := publishCheckJobTo(publishCtx, conn, checkRetryQueue, job); err != nil {
			return fmt.Errorf("schedule retry for %s: %w", job.JobID, err)
		}
		if err := delivery.Ack(false); err != nil {
			return fmt.Errorf("ack original delivery for %s: %w", job.JobID, err)
		}
		slog.Info("check job scheduled for retry", "job_id", job.JobID, "attempt", job.Attempt)
		return nil
	}

	if err := delivery.Ack(false); err != nil {
		return fmt.Errorf("ack check job %s: %w", job.JobID, err)
	}

	slog.Info("check job completed", "job_id", job.JobID,
		"attempt", job.Attempt, "monitor_id", job.MonitorID, "check_id", result.ID)
	return nil
}
