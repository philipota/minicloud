package ingress

import (
	"bytes"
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
	if srv.ReadHeaderTimeout < 5*time.Second || srv.IdleTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 {
		t.Fatalf("default server timeouts unexpected (bounded global defaults required): %+v", srv)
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

func TestIngressProfileTimeoutsBoundSlowPathsAndPreserveStreams(t *testing.T) {
	if DefaultReadTimeout <= 0 || DefaultWriteTimeout <= 0 {
		t.Fatalf("global ingress defaults must be bounded: read=%s write=%s", DefaultReadTimeout, DefaultWriteTimeout)
	}
	upload, ok := defaultProfileTimeouts["upload"]
	if !ok || upload.Read <= DefaultReadTimeout || upload.Write <= 0 {
		t.Fatalf("upload profile timeouts unexpected: %+v", upload)
	}
	streaming, ok := defaultProfileTimeouts["streaming"]
	if !ok || streaming.Read != 0 || streaming.Write != 0 {
		t.Fatalf("streaming profile must be exempt from read/write deadlines: %+v", streaming)
	}
	if browser, ok := defaultProfileTimeouts["browser"]; !ok || browser.Read <= 0 || browser.Write <= 0 {
		t.Fatalf("browser profile must be bounded: %+v", browser)
	}
}

type deadlineRecorder struct {
	header        http.Header
	body          bytes.Buffer
	status        int
	readDeadline  time.Time
	writeDeadline time.Time
}

func (w *deadlineRecorder) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}
	return w.header
}
func (w *deadlineRecorder) WriteHeader(status int) { w.status = status }
func (w *deadlineRecorder) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(p)
}
func (w *deadlineRecorder) SetReadDeadline(t time.Time) error  { w.readDeadline = t; return nil }
func (w *deadlineRecorder) SetWriteDeadline(t time.Time) error { w.writeDeadline = t; return nil }

func TestIngressHandlerAppliesProfileDeadlines(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()
	s := New()
	target := strings.TrimPrefix(upstream.URL, "http://")
	if err := s.AddRouteWithProfile("upload.example.test", target, "upload"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRouteWithProfile("stream.example.test", target, "streaming"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRouteWithProfile("app.example.test", target, "browser"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	uploadReq := httptest.NewRequest(http.MethodGet, "http://upload.example.test/upload", nil)
	uploadReq.Host = "upload.example.test"
	uploadRec := &deadlineRecorder{}
	s.Handler().ServeHTTP(uploadRec, uploadReq)
	if uploadRec.status != http.StatusOK {
		t.Fatalf("upload route status=%d body=%q", uploadRec.status, uploadRec.body.String())
	}
	if uploadRec.readDeadline.Before(now.Add(20*time.Minute)) || uploadRec.writeDeadline.Before(now.Add(5*time.Minute)) {
		t.Fatalf("upload profile deadlines not applied: read=%s write=%s", uploadRec.readDeadline, uploadRec.writeDeadline)
	}
	streamReq := httptest.NewRequest(http.MethodGet, "http://stream.example.test/stream", nil)
	streamReq.Host = "stream.example.test"
	streamRec := &deadlineRecorder{}
	s.Handler().ServeHTTP(streamRec, streamReq)
	if streamRec.status != http.StatusOK || !streamRec.readDeadline.IsZero() || !streamRec.writeDeadline.IsZero() {
		t.Fatalf("streaming profile deadlines must be cleared: status=%d read=%s write=%s", streamRec.status, streamRec.readDeadline, streamRec.writeDeadline)
	}
	browserReq := httptest.NewRequest(http.MethodGet, "http://app.example.test/", nil)
	browserReq.Host = "app.example.test"
	browserRec := &deadlineRecorder{}
	s.Handler().ServeHTTP(browserRec, browserReq)
	if browserRec.readDeadline.IsZero() || browserRec.writeDeadline.IsZero() {
		t.Fatalf("browser profile must be bounded: read=%s write=%s", browserRec.readDeadline, browserRec.writeDeadline)
	}
	upgradeReq := httptest.NewRequest(http.MethodGet, "http://app.example.test/ws", nil)
	upgradeReq.Host = "app.example.test"
	upgradeReq.Header.Set("Connection", "Upgrade")
	upgradeReq.Header.Set("Upgrade", "websocket")
	upgradeRec := &deadlineRecorder{}
	s.Handler().ServeHTTP(upgradeRec, upgradeReq)
	if !upgradeRec.readDeadline.IsZero() || !upgradeRec.writeDeadline.IsZero() {
		t.Fatalf("WebSocket upgrade must clear deadlines: read=%s write=%s", upgradeRec.readDeadline, upgradeRec.writeDeadline)
	}
	configureProfileTimeouts(s, Config{ReadTimeout: time.Minute, WriteTimeout: 2 * time.Minute})
	if _, ok := s.timeoutForProfile("upload"); ok {
		t.Fatal("explicit global timeout config must override profile deadlines")
	}
}
