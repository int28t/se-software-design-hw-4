package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"se-software-design-hw-4/internal/events"
)

type Broker struct{ URL string }

const deadLetters = "payment.rejected"

func (b Broker) connect(ctx context.Context) (*amqp.Connection, error) {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	return amqp.DialConfig(b.URL, amqp.Config{
		Heartbeat: 10 * time.Second,
		Dial: func(network, address string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				conn.Close()
				return nil, err
			}
			return conn, nil
		},
	})
}

func declare(ch *amqp.Channel) error {
	if _, err := ch.QueueDeclare(deadLetters, true, false, false, false, nil); err != nil {
		return err
	}
	for _, name := range []string{events.Requests, events.Results} {
		_, err := ch.QueueDeclare(name, true, false, false, false, amqp.Table{
			"x-dead-letter-exchange":    "",
			"x-dead-letter-routing-key": deadLetters,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Publish waits for both broker confirmation and the absence of a mandatory return.
// A fresh connection per dispatch keeps failures isolated and guarantees a single in-flight message.
func (b Broker) Publish(ctx context.Context, queue, eventID string, body []byte) error {
	conn, err := b.connect(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.CloseDeadline(time.Now()) })
	defer stop()
	defer conn.CloseDeadline(time.Now().Add(time.Second))
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	if err = declare(ch); err != nil {
		return err
	}
	if err = ch.Confirm(false); err != nil {
		return err
	}
	confirms := ch.NotifyPublish(make(chan amqp.Confirmation, 1))
	returns := ch.NotifyReturn(make(chan amqp.Return, 1))
	err = ch.PublishWithContext(ctx, "", queue, true, false, amqp.Publishing{
		ContentType: "application/json", DeliveryMode: amqp.Persistent, MessageId: eventID, Body: body,
	})
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case returned, ok := <-returns:
		if !ok {
			return errors.New("publisher channel closed")
		}
		return fmt.Errorf("unroutable message: %s", returned.ReplyText)
	case confirmation, ok := <-confirms:
		if !ok || !confirmation.Ack {
			return errors.New("publication not confirmed")
		}
		// RabbitMQ sends basic.return before the publisher confirmation.
		select {
		case returned, ok := <-returns:
			if ok {
				return fmt.Errorf("unroutable message: %s", returned.ReplyText)
			}
		default:
		}
		return nil
	}
}

func (b Broker) Consume(ctx context.Context, queue string, handle func(context.Context, []byte) error) {
	for ctx.Err() == nil {
		err := b.consume(ctx, queue, handle)
		if ctx.Err() != nil {
			return
		}
		slog.Error("consumer disconnected", "queue", queue, "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (b Broker) consume(ctx context.Context, queue string, handle func(context.Context, []byte) error) error {
	conn, err := b.connect(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.CloseDeadline(time.Now()) })
	defer stop()
	defer conn.CloseDeadline(time.Now().Add(time.Second))
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	if err = declare(ch); err != nil {
		return err
	}
	if err = ch.Qos(1, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.Consume(queue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg, ok := <-deliveries:
			if !ok {
				return errors.New("delivery channel closed")
			}
			attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := handle(attempt, msg.Body)
			cancel()
			switch {
			case errors.Is(err, events.ErrInvalid):
				slog.Warn("reject invalid event", "queue", queue, "message_id", msg.MessageId)
				if err = msg.Reject(false); err != nil {
					return err
				}
			case err != nil:
				// Closing the connection requeues the unacknowledged message.
				return err
			default:
				if err = msg.Ack(false); err != nil {
					return err
				}
			}
		}
	}
}
