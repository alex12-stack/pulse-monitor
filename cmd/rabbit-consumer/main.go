package main

import (
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func main() {
	conn, err := amqp.Dial("amqp://pulse:pulse_local@127.0.0.1:5672/")
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		log.Print(err)
		return
	}
	defer ch.Close()

	const prefetch = 1

	if err := ch.Qos(prefetch, 0, false); err != nil {
		log.Printf("set prefetch: %v", err)
		return
	}

	deliveries, err := ch.Consume(
		"checks",
		"pulse",
		false, // autoAck — подтверждаем вручную
		false, // exclusive — очередь доступна и другим consumer
		false, // noLocal
		false, // noWait
		nil,   // дополнительные настройки
	)
	if err != nil {
		log.Print(err)
		return
	}

	log.Print("waiting for messages from checks")

	for delivery := range deliveries {
		log.Printf("received: %s redelivered=%t", delivery.Body, delivery.Redelivered)
		time.Sleep(20 * time.Second)

		if err := delivery.Ack(false); err != nil {
			log.Printf("ack failed: %v", err)
			return
		}
		log.Print("acked")
	}
}
