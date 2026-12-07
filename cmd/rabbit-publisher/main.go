package main

import (
	"context"
	"fmt"
	"log"

	amqp "github.com/rabbitmq/amqp091-go"
)

func main() {
	if err := publishCheck(); err != nil {
		log.Fatal(err)
	}
}

func publishCheck() error {
	conn, err := amqp.Dial("amqp://pulse:pulse_local@127.0.0.1:5672/")
	if err != nil {
		return fmt.Errorf("connect to RabbitMQ: %w", err)
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open AMQP channel: %w", err)
	}
	defer ch.Close()

	body := []byte(`{"monitor_id":42}`)
	err = ch.PublishWithContext(
		context.Background(),
		"",       // default exchange
		"checks", // routing key
		false,    // mandatory
		false,    // immediate
		amqp.Publishing{
			ContentType: "application/json",
			Body:        body,
		},
	)
	if err != nil {
		return fmt.Errorf("publish check: %w", err)
	}

	log.Printf("publish call succeeded: %s", body)
	return nil
}