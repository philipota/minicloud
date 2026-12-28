package ingress

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestIngressServerTimeoutsAndLimitsDefaultsAndOverrides(t *testing.T) {
	srv := newHTTPServer("127.0.0.1:18080", http.NotFoundHandler(), nil, Config{})
	if srv.ReadHeaderTimeout < 5*time.Second || srv.IdleTimeout <= 0 || srv.ReadTimeout != 0 || srv.WriteTimeout != 0 {
		t.Fatalf("default server timeouts unexpected (read/write disabled for uploads/streaming): %+v", srv)
	}
	if srv.MaxHeaderBytes < 1<<20 {
		t.Fatalf("default MaxHeaderBytes=%d", srv.MaxHeaderBytes)
	}
	custom := Config{
		ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 3 * time.Second,
		WriteTimeout: 4 * time.Second, IdleTimeout: 5 * time.Second,
		MaxHeaderBytes: 2 << 20,
	}
	srv = newHTTPServer("127.0.0.1:18080", http.NotFoundHandler(), nil, custom)
	if srv.ReadHeaderTimeout != 2*time.Second || srv.ReadTimeout != 3*time.Second || srv.WriteTimeout != 4*time.Second || srv.IdleTimeout != 5*time.Second || srv.MaxHeaderBytes != 2<<20 {
		t.Fatalf("custom timeouts not applied: %+v", srv)
	}
}

func TestIngressRejectsBodiesOverLimitAndKeepsSmallRequestsWorking(t *testing.T) {
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprintf(w, "len=%d", r.ContentLength)
	}))
	defer upstream.Close()
	s := New()
	s.SetMaxBodyBytes(1024)
	if err := s.AddRoute("app.example.test", strings.TrimPrefix(upstream.URL, "http://")); err != nil {
		t.Fatal(err)
	}

	big := httptest.NewRequest(http.MethodPost, "http://app.example.test/upload", strings.NewReader(strings.Repeat("x", 2048)))
	big.Host = "app.example.test"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, big)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status=%d want 413", rec.Code)
	}
	if calls.Load() != 0 {
		t.Fatalf("oversized request reached upstream %d times", calls.Load())
	}

	ok := httptest.NewRequest(http.MethodPost, "http://app.example.test/upload", strings.NewReader(strings.Repeat("x", 512)))
	ok.Host = "app.example.test"
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, ok)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "len=512") {
		t.Fatalf("small body status=%d body=%q", rec.Code, rec.Body.String())
	}
	if calls.Load() != 1 {
		t.Fatalf("small request upstream calls=%d", calls.Load())
	}
}

func TestIngressChunkedBodyOverLimitReturns413(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "read")
	}))
	defer upstream.Close()
	s := New()
	s.SetMaxBodyBytes(256)
	if err := s.AddRoute("app.example.test", strings.TrimPrefix(upstream.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://app.example.test/upload", strings.NewReader(strings.Repeat("y", 1024)))
	req.Host = "app.example.test"
	req.ContentLength = -1 // force chunked/unknown length
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked oversized body status=%d want 413 body=%q", rec.Code, rec.Body.String())
	}
}
