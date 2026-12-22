package ingress

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRoutesProxyByHostAndRemove(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "upstream:%s:%s", r.Host, r.URL.Path) }))
	defer upstream.Close()
	s := New()
	if err := s.AddRoute("orders.cloud.example", strings.TrimPrefix(upstream.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://orders.cloud.example/db", nil)
	req.Host = "orders.cloud.example"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "upstream:") || !strings.Contains(rec.Body.String(), "/db") {
		t.Fatalf("proxy=%d body=%q", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("GET", "http://unknown.cloud.example/", nil)
	req.Host = "unknown.cloud.example"
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Fatalf("unknown host=%d", rec.Code)
	}
	if err := s.RemoveRoute("orders.cloud.example"); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest("GET", "http://orders.cloud.example/", nil)
	req.Host = "orders.cloud.example"
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Fatalf("removed host=%d", rec.Code)
	}
	if err := s.AddRoute("bad host", "127.0.0.1:1"); err == nil {
		t.Fatal("invalid host accepted")
	}
}

func TestUpdateRoutesDiffAndProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "upstream:%s", r.URL.Path) }))
	defer upstream.Close()
	target := strings.TrimPrefix(upstream.URL, "http://")
	s := New()
	if err := s.UpdateRoutes(context.Background(), map[string]string{"a.cloud.example": target, "b.cloud.example": target}); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"a.cloud.example", "b.cloud.example"} {
		req := httptest.NewRequest("GET", "http://"+host+"/x", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "upstream:/x") {
			t.Fatalf("%s proxy=%d %q", host, rec.Code, rec.Body.String())
		}
	}
	if err := s.UpdateRoutes(context.Background(), map[string]string{"b.cloud.example": target}); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]int{"a.cloud.example": 404, "b.cloud.example": 200} {
		req := httptest.NewRequest("GET", "http://"+host+"/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s after update=%d want %d", host, rec.Code, want)
		}
	}
	if err := s.UpdateRoutes(context.Background(), map[string]string{"a.cloud.example": "bad target://"}); err == nil {
		t.Fatal("invalid target accepted")
	}
}
