package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	tests := []struct {
		body string
		want bool
	}{
		{`{"amount":1}`, true},
		{`{"amount":1.5}`, false},
		{`{"amount":9223372036854775808}`, false},
		{`{"amount":1,"extra":2}`, false},
		{`{"amount":1,"amount":2}`, false},
		{`{"amount":1} {}`, false},
		{"", false},
		{strings.Repeat(" ", 65537), false},
	}
	for _, tc := range tests {
		request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
		response := httptest.NewRecorder()
		var value struct {
			Amount int64 `json:"amount"`
		}
		if got := Decode(response, request, &value); got != tc.want {
			t.Fatalf("Decode(%q) = %v, want %v", tc.body[:min(len(tc.body), 100)], got, tc.want)
		}
	}
}

func TestUser(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if _, ok := User(httptest.NewRecorder(), req); ok {
		t.Fatal("accepted missing user")
	}
	req.Header.Set("X-User-Id", "student")
	if user, ok := User(httptest.NewRecorder(), req); !ok || user != "student" {
		t.Fatalf("user = %q, valid = %v", user, ok)
	}
}
