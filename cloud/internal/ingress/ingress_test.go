package ingress

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/caddyserver/certmagic"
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

type fakeCertManager struct {
	manageCalls [][]string
	removed     []string
	failNext    int
}

func (f *fakeCertManager) ManageAsync(ctx context.Context, domains []string) error {
	call := append([]string{}, domains...)
	f.manageCalls = append(f.manageCalls, call)
	if f.failNext > 0 {
		f.failNext--
		return fmt.Errorf("transient failure")
	}
	return nil
}

func (f *fakeCertManager) RemoveManaged(subjects []certmagic.SubjectIssuer) {
	for _, s := range subjects {
		f.removed = append(f.removed, s.Subject)
	}
}

func TestUpdateRoutesCertRetryAndRemoval(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer upstream.Close()
	target := strings.TrimPrefix(upstream.URL, "http://")
	s := New()
	fake := &fakeCertManager{failNext: 1}
	s.certs = fake
	routes := map[string]string{"a.cloud.example": target}
	if err := s.UpdateRoutes(context.Background(), routes); err == nil {
		t.Fatal("expected transient cert failure")
	}
	if len(fake.manageCalls) != 1 || len(fake.manageCalls[0]) != 1 || fake.manageCalls[0][0] != "a.cloud.example" {
		t.Fatalf("first manage calls=%v", fake.manageCalls)
	}
	// Same route map must retry the host that was not successfully managed.
	if err := s.UpdateRoutes(context.Background(), routes); err != nil {
		t.Fatal(err)
	}
	if len(fake.manageCalls) != 2 {
		t.Fatalf("expected retry, calls=%v", fake.manageCalls)
	}
	// Once managed, another unchanged sync does not re-manage.
	if err := s.UpdateRoutes(context.Background(), routes); err != nil {
		t.Fatal(err)
	}
	if len(fake.manageCalls) != 2 {
		t.Fatalf("unchanged route re-managed: %v", fake.manageCalls)
	}
	// Removing the route unmanages its certificate; re-adding manages it again.
	if err := s.UpdateRoutes(context.Background(), map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if len(fake.removed) != 1 || fake.removed[0] != "a.cloud.example" {
		t.Fatalf("removed=%v", fake.removed)
	}
	if err := s.UpdateRoutes(context.Background(), routes); err != nil {
		t.Fatal(err)
	}
	if len(fake.manageCalls) != 3 {
		t.Fatalf("re-added host not managed again: %v", fake.manageCalls)
	}
}

func TestACMESetupInitializesIssuer(t *testing.T) {
	cfg := Config{StateDir: t.TempDir(), ACMEEmail: "admin@example.test", ACMEEnabled: true}
	cm, cache, issuer, err := newACMEConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Stop()
	if cm == nil || issuer == nil || len(cm.Issuers) != 1 {
		t.Fatalf("cm=%v issuer=%v issuers=%d", cm, issuer, len(cm.Issuers))
	}
	handler := issuer.HTTPChallengeHandler(http.NotFoundHandler())
	req := httptest.NewRequest("GET", "http://example.test/.well-known/acme-challenge/token", nil)
	rec := httptest.NewRecorder()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("ACME challenge handler panicked: %v", r)
		}
	}()
	handler.ServeHTTP(rec, req)
}
