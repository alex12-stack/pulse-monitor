package main

import (
	"context"
	"encoding/json"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

type CheckJob struct {
	JobID         string `json:"job_id"`
	MonitorID     int64  `json:"monitor_id"`
	OwnerID       int64  `json:"owner_id"`
	Attempt       int    `json:"attempt,omitempty"`
	FailureReason string `json:"failure_reason,omitempty"`
}

type checkPublisher func(context.Context, CheckJob) error

func publishCheckJob(ctx context.Context, conn *amqp.Connection, job CheckJob) error {
	return publishCheckJobTo(ctx, conn, "checks", job)
}

func publishCheckJobTo(ctx context.Context, conn *amqp.Connection, queue string, job CheckJob) error {
	body, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("encode check job: %w", err)
	}

	return publishPersistentMessage(ctx, conn, queue, job.JobID, body)
}

func publishPersistentMessage(ctx context.Context, conn *amqp.Connection, queue, messageID string, body []byte) error {
	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open RabbitMQ channel: %w", err)
	}
	defer ch.Close()

	if err := ch.Confirm(false); err != nil {
		return fmt.Errorf("enable publisher confirms: %w", err)
	}
	returns := ch.NotifyReturn(make(chan amqp.Return, 1))

	confirmation, err := ch.PublishWithDeferredConfirmWithContext(
		ctx,
		"",    // default exchange
		queue, // routing key
		true,  // mandatory: вернуть сообщение, если очередь не найдена
		false, // immediate
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			MessageId:    messageID,
			Body:         body,
		},
	)
	if err != nil {
		return fmt.Errorf("publish RabbitMQ message: %w", err)
	}

	acked, err := confirmation.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("wait for publisher confirm: %w", err)
	}

	select {
	case returned, ok := <-returns:
		if ok {
			return fmt.Errorf("message did not reach a queue: %s", returned.ReplyText)
		}
	default:
	}

	if !acked {
		return fmt.Errorf("RabbitMQ did not confirm the message")
	}
	return nil
}
