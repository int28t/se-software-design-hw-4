package main

import (
	"fmt"
	"log"
	"net/url"
	"os"

	"se-software-design-hw-4/internal/app"
	"se-software-design-hw-4/internal/gateway"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	orders, err := target("ORDERS_URL")
	if err != nil {
		return err
	}
	payments, err := target("PAYMENTS_URL")
	if err != nil {
		return err
	}
	ctx, cancel := app.Context()
	defer cancel()
	return app.Serve(ctx, gateway.Handler(orders, payments))
}

func target(key string) (*url.URL, error) {
	u, err := url.Parse(os.Getenv(key))
	if err != nil || u.Host == "" || u.Scheme != "http" {
		return nil, fmt.Errorf("invalid %s", key)
	}
	return u, nil
}
