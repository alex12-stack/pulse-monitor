package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
)

const alertQueue = "notifications"

func openAlertQueue(rabbitURL string) (*amqp.Connection, *amqp.Channel, error) {
	if rabbitURL == "" {
		return nil, nil, errors.New("RABBITMQ_URL required")
	}
	conn, err := amqp.Dial(rabbitURL)
	if err != nil {
		return nil, nil, fmt.Errorf("connect to RabbitMQ: %w", err)
	}
	ch, err := conn.Channel()
	if err == nil {
		_, err = ch.QueueDeclare(alertQueue, true, false, false, false, nil)
	}
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("declare alert queue: %w", err)
	}
	return conn, ch, nil
}

func runAlertPublisher(ctx context.Context, pool *pgxpool.Pool, rabbitURL string) error {
	if _, err := amqp.ParseURI(rabbitURL); rabbitURL == "" || err != nil {
		return errors.New("valid RABBITMQ_URL required")
	}
	for ctx.Err() == nil {
		if err := publishAlerts(ctx, pool, rabbitURL); err != nil && ctx.Err() == nil {
			slog.Warn("alert publisher disconnected; retrying", "error", err)
			_ = waitForAlertRetry(ctx, time.Second)
		}
	}
	return nil
}

func publishAlerts(ctx context.Context, pool *pgxpool.Pool, rabbitURL string) error {
	conn, ch, err := openAlertQueue(rabbitURL)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = ch.Close()

	for ctx.Err() == nil {
		publishCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		published, err := publishNextAlert(publishCtx, pool, conn)
		cancel()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			if conn.IsClosed() {
				return err
			}
			slog.Warn("alert remains in outbox", "error", err)
		}
		if !published {
			_ = waitForAlertRetry(ctx, time.Second)
		}
	}
	return nil
}

func publishNextAlert(ctx context.Context, pool *pgxpool.Pool, conn *amqp.Connection) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(context.Background())

	var id int64
	var body []byte
	err = tx.QueryRow(ctx, `
		SELECT check_id, payload FROM alert_outbox ORDER BY check_id LIMIT 1 FOR UPDATE SKIP LOCKED
	`).Scan(&id, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := publishPersistentMessage(ctx, conn, alertQueue, strconv.FormatInt(id, 10), body); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM alert_outbox WHERE check_id = $1", id); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func runAlertWorker(ctx context.Context, rabbitURL string, sender telegramSender) error {
	conn, ch, err := openAlertQueue(rabbitURL)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer ch.Close()

	if err := ch.Qos(1, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.ConsumeWithContext(ctx, alertQueue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	for delivery := range deliveries {
		var notification alertNotification
		err := json.Unmarshal(delivery.Body, &notification)
		if err == nil {
			err = sender.sendWithRetry(ctx, notification)
		}
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			slog.Error("alert delivery failed", "message_id", delivery.MessageId, "error", err)
			if err := delivery.Nack(false, false); err != nil {
				return err
			}
			continue
		}
		if err := delivery.Ack(false); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return errors.New("RabbitMQ closed the alert consumer")
}
