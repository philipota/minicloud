package lifecycle

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestDefaultHealthCheckToleratesSlowStartup(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 25 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	host, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{HealthDelay: time.Millisecond}
	if err := m.checkHealthStartup(context.Background(), net.JoinHostPort(host, port)); err != nil {
		t.Fatalf("default health check did not wait for slow startup: %v", err)
	}
}
