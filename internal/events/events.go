package events

import (
	"errors"
	"strings"
	"uuid"
)

const (
	Requests = "payment.requests"
	Results  = "payment.results"
)

var ErrInvalid = errors.New("invalid or conflicting payment event")

type PaymentRequested struct {
	EventID string `json:"event_id"`
	OrderID string `json:"order_id"`
	UserID  string `json:"user_id"`
	Amount  int64  `json:"amount"`
}

func (e PaymentRequested) Valid() bool {
	return validID(e.EventID) && validID(e.OrderID) && strings.TrimSpace(e.UserID) != "" && e.Amount > 0
}

type PaymentResult struct {
	EventID string `json:"event_id"`
	OrderID string `json:"order_id"`
	UserID  string `json:"user_id"`
	Amount  int64  `json:"amount"`
	Success bool   `json:"success"`
	Reason  string `json:"reason,omitempty"`
}

func (e PaymentResult) Valid() bool {
	return validID(e.EventID) && validID(e.OrderID) && strings.TrimSpace(e.UserID) != "" && e.Amount > 0 &&
		((e.Success && e.Reason == "") || (!e.Success && (e.Reason == "account_not_found" || e.Reason == "insufficient_funds")))
}

func validID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil() && id.String() == s
}
