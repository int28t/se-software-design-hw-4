package gateway

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	"se-software-design-hw-4/internal/httpapi"
)

func Handler(orders, payments *url.URL) http.Handler {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 10 * time.Second
	proxy := func(target *url.URL) *httputil.ReverseProxy {
		return &httputil.ReverseProxy{
			Rewrite: func(r *httputil.ProxyRequest) {
				r.SetURL(target)
				r.SetXForwarded()
			},
			Transport: transport,
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
				httpapi.Error(w, http.StatusBadGateway, "service unavailable")
			},
		}
	}
	mux := http.NewServeMux()
	orderProxy := proxy(orders)
	mux.Handle("/orders", orderProxy)
	mux.Handle("/orders/", orderProxy)
	mux.Handle("/payments/", proxy(payments))
	return mux
}
