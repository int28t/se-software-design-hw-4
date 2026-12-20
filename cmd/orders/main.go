package main

import (
	"context"
	"encoding/json/v2"
	"log"
	"os"

	"se-software-design-hw-4/internal/app"
	"se-software-design-hw-4/internal/events"
	"se-software-design-hw-4/internal/orders"
	"se-software-design-hw-4/internal/outbox"
	"se-software-design-hw-4/internal/rabbitmq"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, cancel := app.Context()
	defer cancel()
	db, err := app.Database(ctx, orders.Schema)
	if err != nil {
		return err
	}
	defer db.Close()
	service := orders.NewService(db)
	broker := rabbitmq.Broker{URL: os.Getenv("BROKER_URL")}
	return app.Serve(ctx, service.Handler(),
		func(ctx context.Context) {
			app.RunWorker(ctx, "orders outbox", func(ctx context.Context) (bool, error) {
				return outbox.Dispatch(ctx, db, broker, events.Requests)
			})
		},
		func(ctx context.Context) {
			broker.Consume(ctx, events.Results, func(ctx context.Context, data []byte) error {
				var event events.PaymentResult
				if err := json.Unmarshal(data, &event, json.RejectUnknownMembers(true)); err != nil {
					return events.ErrInvalid
				}
				return service.ApplyResult(ctx, event)
			})
		},
	)
}
