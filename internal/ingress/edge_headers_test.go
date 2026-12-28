package ingress

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func TestTrustedProxyPropagatesClientIPAndRequestID(t *testing.T) {
	var got http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	s := New()
	if err := s.ConfigureTrustedProxies([]string{"127.0.0.1/32", "::1/128"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRoute("app.example.test", strings.TrimPrefix(upstream.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://app.example.test/x", nil)
	req.Host = "app.example.test"
	req.RemoteAddr = "127.0.0.1:45678"
	req.Header.Set("X-Forwarded-For", "203.0.113.50")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "app.example.test")
	req.Header.Set("X-Request-ID", "0123456789abcdef0123456789abcdef")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d", rec.Code)
	}
	if got.Get("X-Forwarded-For") != "203.0.113.50" {
		t.Fatalf("XFF=%q want trusted client chain only", got.Get("X-Forwarded-For"))
	}
	if got.Get("X-Real-IP") != "203.0.113.50" {
		t.Fatalf("X-Real-IP=%q", got.Get("X-Real-IP"))
	}
	if got.Get("X-Forwarded-Proto") != "https" || got.Get("X-Forwarded-Host") != "app.example.test" {
		t.Fatalf("forwarded proto/host=%q/%q", got.Get("X-Forwarded-Proto"), got.Get("X-Forwarded-Host"))
	}
	if got.Get("X-Request-ID") != "0123456789abcdef0123456789abcdef" || rec.Header().Get("X-Request-ID") != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("request id upstream=%q response=%q", got.Get("X-Request-ID"), rec.Header().Get("X-Request-ID"))
	}
}

func TestUntrustedClientCannotSpoofForwardedHeadersOrRequestID(t *testing.T) {
	var got http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	s := New()
	if err := s.ConfigureTrustedProxies([]string{"127.0.0.1/32"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRoute("app.example.test", strings.TrimPrefix(upstream.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://app.example.test/x", nil)
	req.Host = "app.example.test"
	req.RemoteAddr = "198.51.100.7:45678"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 127.0.0.1")
	req.Header.Set("X-Real-IP", "1.2.3.4")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "evil.example.test")
	req.Header.Set("X-Request-ID", "attacker-controlled")
	req.Header.Set("Forwarded", "for=1.2.3.4;proto=https")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d", rec.Code)
	}
	if got.Get("X-Forwarded-For") != "198.51.100.7" || got.Get("X-Real-IP") != "198.51.100.7" {
		t.Fatalf("spoofed client headers forwarded: XFF=%q XReal=%q", got.Get("X-Forwarded-For"), got.Get("X-Real-IP"))
	}
	if got.Get("X-Forwarded-Proto") != "http" || got.Get("X-Forwarded-Host") != "app.example.test" {
		t.Fatalf("spoofed proto/host forwarded: %q/%q", got.Get("X-Forwarded-Proto"), got.Get("X-Forwarded-Host"))
	}
	if got.Get("Forwarded") != "" {
		t.Fatalf("Forwarded header not stripped: %q", got.Get("Forwarded"))
	}
	id := got.Get("X-Request-ID")
	if id == "attacker-controlled" || len(id) != 32 || !isValidRequestID(id) {
		t.Fatalf("generated request id=%q", id)
	}
	if rec.Header().Get("X-Request-ID") != id {
		t.Fatalf("response request id=%q want %q", rec.Header().Get("X-Request-ID"), id)
	}
}

func TestTrustedProxyMalformedRequestIDAndXFFAreRejected(t *testing.T) {
	var got http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	s := New()
	if err := s.ConfigureTrustedProxies([]string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRoute("app.example.test", strings.TrimPrefix(upstream.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://app.example.test/x", nil)
	req.Host = "app.example.test"
	req.RemoteAddr = "127.0.0.1:45678"
	req.Header.Set("X-Forwarded-For", "not-an-ip, 203.0.113.9")
	req.Header.Set("X-Request-ID", "bad id")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d", rec.Code)
	}
	if got.Get("X-Forwarded-For") != "127.0.0.1" || got.Get("X-Real-IP") != "127.0.0.1" {
		t.Fatalf("malformed XFF accepted: %q / %q", got.Get("X-Forwarded-For"), got.Get("X-Real-IP"))
	}
	if id := got.Get("X-Request-ID"); !isValidRequestID(id) || id == "bad id" {
		t.Fatalf("malformed request id accepted: %q", id)
	}
	if err := s.ConfigureTrustedProxies([]string{"not-a-cidr"}); err == nil {
		t.Fatal("invalid trusted proxy accepted")
	}
}

func TestStaticPlatformRouteSurvivesStoreSync(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "ok:%s", r.URL.Path) }))
	defer upstream.Close()
	target := strings.TrimPrefix(upstream.URL, "http://")
	_, portText, err := net.SplitHostPort(target)
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	if err := s.SetStaticRoutes(map[string]string{"minicloud.example.test": target}); err != nil {
		t.Fatal(err)
	}
	if err := SyncOnce(ctx, st, s); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://minicloud.example.test/api/v1/me", nil)
	req.Host = "minicloud.example.test"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ok:/api/v1/me") {
		t.Fatalf("static route=%d %q", rec.Code, rec.Body.String())
	}
	// Simulate store state changing with no platform route in the store.
	ten, proj, grp := "t1", "p1", "g1"
	_ = st.CreateTenant(ctx, domain.Tenant{UID: ten, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: proj, TenantUID: ten, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: grp, ProjectUID: proj, Name: "apps"})
	res := domain.Resource{
		UID: "u1", ID: "acme/prod/apps/compute/container-app/portal", Name: "portal",
		Provider: "compute", Type: "container-app", APIVersion: "v1", Tenant: "acme", TenantUID: ten,
		Project: "prod", ProjectUID: proj, ResourceGroup: "apps", GroupUID: grp, Location: "local", Plan: "small",
		Spec:    json.RawMessage(`{"image":"nginx","exposure":"public","host":"portal.example.test"}`),
		Outputs: map[string]any{"host": "127.0.0.1", "port": json.Number(portText)},
	}
	if err := st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	if err := SyncOnce(ctx, st, s); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]int{"minicloud.example.test": 200, "portal.example.test": 200} {
		req := httptest.NewRequest("GET", "http://"+host+"/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s status=%d want %d", host, rec.Code, want)
		}
	}
	if err := s.SetStaticRoutes(map[string]string{"bad host": target}); err == nil {
		t.Fatal("invalid static host accepted")
	}
}

func TestStaticPlatformRouteWinsOverLegacyConflictingResource(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	staticUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("platform")) }))
	defer staticUp.Close()
	tenantUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("tenant")) }))
	defer tenantUp.Close()
	ten, proj, grp := "t1", "p1", "g1"
	_ = st.CreateTenant(ctx, domain.Tenant{UID: ten, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: proj, TenantUID: ten, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: grp, ProjectUID: proj, Name: "apps"})
	res := domain.Resource{UID: "u-conflict", ID: "acme/prod/apps/compute/container-app/x", Name: "x", Provider: "compute", Type: "container-app", APIVersion: "v1", Tenant: "acme", TenantUID: ten, Project: "prod", ProjectUID: proj, ResourceGroup: "apps", GroupUID: grp, Location: "local", Plan: "small", Spec: json.RawMessage(`{"image":"x","exposure":"public","host":"minicloud.example.test"}`), Outputs: map[string]any{"host": "127.0.0.1", "port": float64(20001)}}
	if err := st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	s := New()
	if err := s.SetStaticRoutes(map[string]string{"minicloud.example.test": strings.TrimPrefix(staticUp.URL, "http://")}); err != nil {
		t.Fatal(err)
	}
	if err := SyncOnce(ctx, st, s); err != nil {
		t.Fatalf("legacy conflict stalled ingress sync: %v", err)
	}
	req := httptest.NewRequest("GET", "http://minicloud.example.test/", nil)
	req.Host = "minicloud.example.test"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != "platform" {
		t.Fatalf("static platform route lost conflict: %d %q", rec.Code, rec.Body.String())
	}
}
