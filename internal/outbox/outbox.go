package outbox

import (
	"context"
	"encoding/json/v2"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Publisher interface {
	Publish(context.Context, string, string, []byte) error
}

func Insert(ctx context.Context, tx pgx.Tx, eventID, orderID string, event any) error {
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO outbox (event_id, order_id, payload) VALUES ($1, $2, $3)", eventID, orderID, body)
	return err
}

func Dispatch(ctx context.Context, db *pgxpool.Pool, publisher Publisher, queue string) (bool, error) {
	var worked bool
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var eventID string
		var body []byte
		err := tx.QueryRow(ctx, `SELECT event_id, payload FROM outbox WHERE sent_at IS NULL
			ORDER BY created_at, event_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&eventID, &body)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = publisher.Publish(ctx, queue, eventID, body); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE outbox SET sent_at = now() WHERE event_id = $1", eventID)
		worked = err == nil
		return err
	})
	return worked, err
}
