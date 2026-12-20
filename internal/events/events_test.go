package events

import (
	"testing"
	"uuid"
)

func TestPaymentEvents(t *testing.T) {
	request := PaymentRequested{EventID: uuid.New().String(), OrderID: uuid.New().String(), UserID: "u", Amount: 1}
	if !request.Valid() {
		t.Fatal("valid request rejected")
	}
	request.Amount = -1
	if request.Valid() {
		t.Fatal("negative amount accepted")
	}
	for _, tc := range []struct {
		success bool
		reason  string
		valid   bool
	}{
		{true, "", true},
		{false, "insufficient_funds", true},
		{false, "account_not_found", true},
		{false, "", false},
		{true, "insufficient_funds", false},
		{false, "unknown", false},
	} {
		result := PaymentResult{EventID: uuid.New().String(), OrderID: request.OrderID, UserID: "u", Amount: 1, Success: tc.success, Reason: tc.reason}
		if result.Valid() != tc.valid {
			t.Fatalf("unexpected validity: %+v", result)
		}
	}
}
