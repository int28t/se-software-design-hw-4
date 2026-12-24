package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRouting(t *testing.T) {
	upstream := func(service string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, service+" "+r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("X-User-Id")+" "+string(body))
		}))
	}
	orders := upstream("orders")
	defer orders.Close()
	payments := upstream("payments")
	defer payments.Close()
	o, _ := url.Parse(orders.URL)
	p, _ := url.Parse(payments.URL)
	handler := Handler(o, p)
	for _, tc := range []struct{ path, service string }{
		{"/orders?limit=1", "orders"},
		{"/orders/123", "orders"},
		{"/payments/account/top-ups", "payments"},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader("body"))
		req.Header.Set("X-User-Id", "user")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		want := tc.service + " POST " + tc.path + " user body"
		if rec.Code != http.StatusCreated || rec.Body.String() != want {
			t.Fatalf("%s: %d %q", tc.path, rec.Code, rec.Body.String())
		}
	}
	orders.Close()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/orders", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("failed upstream status = %d", rec.Code)
	}
}
