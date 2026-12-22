package lifecycle

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

func HealthURL(listen string) string {
	listen = strings.TrimSpace(listen)
	if listen == "" {
		listen = "127.0.0.1:8443"
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen + "/healthz"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz"
}

func CheckHealth(ctx context.Context, client *http.Client, listen string, attempts int, delay time.Duration) error {
	if attempts <= 0 {
		attempts = 20
	}
	if delay <= 0 {
		delay = 250 * time.Millisecond
	}
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Second}
	}
	target := HealthURL(listen)
	var lastErr error
	for i := 0; i < attempts; i++ {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		res, err := client.Do(req)
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("healthz HTTP %d", res.StatusCode)
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	return fmt.Errorf("healthcheck %s échoué: %w", target, lastErr)
}
