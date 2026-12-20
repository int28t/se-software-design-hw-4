package payments

import (
	"context"
	_ "embed"
	"errors"
	"math"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"se-software-design-hw-4/internal/events"
	"se-software-design-hw-4/internal/outbox"
)

//go:embed schema.sql
var Schema string

var (
	ErrExists   = errors.New("account already exists")
	ErrOverflow = errors.New("balance limit exceeded")
	ErrAmount   = errors.New("positive amount required")
)

type Account struct {
	UserID  string `json:"user_id"`
	Balance int64  `json:"balance"`
}

type Service struct{ db *pgxpool.Pool }

func NewService(db *pgxpool.Pool) *Service { return &Service{db: db} }

func (s *Service) Create(ctx context.Context, user string) (Account, error) {
	a := Account{UserID: user}
	_, err := s.db.Exec(ctx, "INSERT INTO accounts (user_id) VALUES ($1)", user)
	if pgerr, ok := errors.AsType[*pgconn.PgError](err); ok && pgerr.Code == "23505" {
		return a, ErrExists
	}
	return a, err
}

func (s *Service) Balance(ctx context.Context, user string) (Account, error) {
	a := Account{UserID: user}
	err := s.db.QueryRow(ctx, "SELECT balance FROM accounts WHERE user_id = $1", user).Scan(&a.Balance)
	return a, err
}

func (s *Service) TopUp(ctx context.Context, user string, amount int64) (Account, error) {
	a := Account{UserID: user}
	if amount <= 0 {
		return a, ErrAmount
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT balance FROM accounts WHERE user_id = $1 FOR UPDATE", user).Scan(&a.Balance); err != nil {
			return err
		}
		if amount > math.MaxInt64-a.Balance {
			return ErrOverflow
		}
		return tx.QueryRow(ctx, "UPDATE accounts SET balance = balance + $1 WHERE user_id = $2 RETURNING balance", amount, user).Scan(&a.Balance)
	})
	return a, err
}

func (s *Service) SaveRequest(ctx context.Context, e events.PaymentRequested) error {
	if !e.Valid() {
		return events.ErrInvalid
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO inbox (event_id, order_id, user_id, amount) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING", e.EventID, e.OrderID, e.UserID, e.Amount)
		if err != nil {
			return err
		}
		var user string
		var amount int64
		err = tx.QueryRow(ctx, "SELECT user_id, amount FROM inbox WHERE order_id = $1", e.OrderID).Scan(&user, &amount)
		if errors.Is(err, pgx.ErrNoRows) {
			return events.ErrInvalid
		}
		if err != nil {
			return err
		}
		if user != e.UserID || amount != e.Amount {
			return events.ErrInvalid
		}
		// Record every accepted message ID, including an alternate ID for the same order.
		_, err = tx.Exec(ctx, "INSERT INTO inbox_deliveries (event_id, order_id) VALUES ($1,$2) ON CONFLICT DO NOTHING", e.EventID, e.OrderID)
		if err != nil {
			return err
		}
		var order string
		err = tx.QueryRow(ctx, "SELECT order_id FROM inbox_deliveries WHERE event_id = $1", e.EventID).Scan(&order)
		if err != nil {
			return err
		}
		if order != e.OrderID {
			return events.ErrInvalid
		}
		return nil
	})
}

func (s *Service) ProcessRequest(ctx context.Context) (bool, error) {
	var worked bool
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var e events.PaymentRequested
		err := tx.QueryRow(ctx, `SELECT event_id, order_id, user_id, amount FROM inbox WHERE processed_at IS NULL
			ORDER BY received_at, event_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&e.EventID, &e.OrderID, &e.UserID, &e.Amount)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		result := events.PaymentResult{EventID: uuid.New().String(), OrderID: e.OrderID, UserID: e.UserID, Amount: e.Amount}
		var balance int64
		err = tx.QueryRow(ctx, "SELECT balance FROM accounts WHERE user_id = $1 FOR UPDATE", e.UserID).Scan(&balance)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			result.Reason = "account_not_found"
		case err != nil:
			return err
		case balance < e.Amount:
			result.Reason = "insufficient_funds"
		default:
			_, err = tx.Exec(ctx, "UPDATE accounts SET balance = balance - $1 WHERE user_id = $2", e.Amount, e.UserID)
			if err != nil {
				return err
			}
			result.Success = true
		}
		if err := outbox.Insert(ctx, tx, result.EventID, e.OrderID, result); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE inbox SET processed_at = now() WHERE event_id = $1", e.EventID)
		worked = err == nil
		return err
	})
	return worked, err
}
