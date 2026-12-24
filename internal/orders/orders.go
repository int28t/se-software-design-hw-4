package orders

import (
	"context"
	_ "embed"
	"errors"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"se-software-design-hw-4/internal/events"
	"se-software-design-hw-4/internal/outbox"
)

//go:embed schema.sql
var Schema string

const (
	New       = "NEW"
	Finished  = "FINISHED"
	Cancelled = "CANCELLED"
)

var ErrInvalidOrder = errors.New("positive amount and description required")

type Order struct {
	ID          string `json:"id"`
	UserID      string `json:"user_id"`
	Amount      int64  `json:"amount"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service { return &Service{db: db} }

func (s *Service) Create(ctx context.Context, user string, amount int64, description string) (Order, error) {
	description = strings.TrimSpace(description)
	if amount <= 0 || description == "" {
		return Order{}, ErrInvalidOrder
	}
	order := Order{ID: uuid.New().String(), UserID: user, Amount: amount, Description: description, Status: New}
	event := events.PaymentRequested{EventID: uuid.New().String(), OrderID: order.ID, UserID: user, Amount: amount}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO orders (id, user_id, amount, description, status) VALUES ($1,$2,$3,$4,$5)", order.ID, user, amount, description, New)
		if err != nil {
			return err
		}
		return outbox.Insert(ctx, tx, event.EventID, order.ID, event)
	})
	return order, err
}

func (s *Service) Get(ctx context.Context, user, id string) (Order, error) {
	var o Order
	err := s.db.QueryRow(ctx, "SELECT id, user_id, amount, description, status FROM orders WHERE user_id = $1 AND id = $2", user, id).
		Scan(&o.ID, &o.UserID, &o.Amount, &o.Description, &o.Status)
	return o, err
}

func (s *Service) List(ctx context.Context, user string) ([]Order, error) {
	rows, err := s.db.Query(ctx, "SELECT id, user_id, amount, description, status FROM orders WHERE user_id = $1 ORDER BY created_at, id", user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Order, 0)
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.UserID, &o.Amount, &o.Description, &o.Status); err != nil {
			return nil, err
		}
		result = append(result, o)
	}
	return result, rows.Err()
}

func (s *Service) ApplyResult(ctx context.Context, e events.PaymentResult) error {
	if !e.Valid() {
		return events.ErrInvalid
	}
	target := Cancelled
	if e.Success {
		target = Finished
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var user, status string
		var amount int64
		err := tx.QueryRow(ctx, "SELECT user_id, amount, status FROM orders WHERE id = $1 FOR UPDATE", e.OrderID).Scan(&user, &amount, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return events.ErrInvalid
		}
		if err != nil {
			return err
		}
		if user != e.UserID || amount != e.Amount {
			return events.ErrInvalid
		}
		if status == target {
			return nil
		}
		if status != New {
			return events.ErrInvalid
		}
		_, err = tx.Exec(ctx, "UPDATE orders SET status = $1 WHERE id = $2", target, e.OrderID)
		return err
	})
}
