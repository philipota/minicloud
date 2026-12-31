package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecurityMiddlewareNoStoreDynamicPaths(t *testing.T) {
	s := &Server{cfg: Config{}}
	h := s.security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	dynamic := []struct {
		method string
		path   string
	}{
		{"GET", "/api"},
		{"GET", "/api/"},
		{"GET", "/api/v1/me"},
		{"POST", "/auth/login"},
		{"POST", "/identity/acme/v1/token"},
		{"POST", "/identity/acme/v1/revoke"},
	}
	for _, tc := range dynamic {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
			t.Errorf("%s %s Cache-Control=%q, want no-store", tc.method, tc.path, got)
		}
		if got := rec.Header().Get("Pragma"); got != "no-cache" {
			t.Errorf("%s %s Pragma=%q, want no-cache", tc.method, tc.path, got)
		}
		if got := rec.Header().Get("Expires"); got != "0" {
			t.Errorf("%s %s Expires=%q, want 0", tc.method, tc.path, got)
		}
	}

	cacheable := []struct {
		method string
		path   string
	}{
		{"GET", "/api/docs/assets/swagger-ui.css"},
		{"GET", "/identity/assets/identity-auth.js"},
		{"GET", "/identity/acme/v1/.well-known/openid-configuration"},
		{"GET", "/identity/acme/v2.0/.well-known/openid-configuration"},
		{"GET", "/identity/acme/v1/jwks"},
		{"GET", "/identity/acme/v2.0/jwks"},
		{"GET", "/healthz"},
		{"GET", "/"},
	}
	for _, tc := range cacheable {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Cache-Control"); strings.Contains(got, "no-store") {
			t.Errorf("%s %s Cache-Control=%q, must not be no-store", tc.method, tc.path, got)
		}
		if got := rec.Header().Get("Pragma"); got != "" {
			t.Errorf("%s %s Pragma=%q, must not be set", tc.method, tc.path, got)
		}
		if got := rec.Header().Get("Expires"); got != "" {
			t.Errorf("%s %s Expires=%q, must not be set", tc.method, tc.path, got)
		}
	}
}

func TestVaultRevealDoesNotSetETag(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/tenants/acme/vault/sets"
	st, created, _ := e.do("POST", base, e.ownerToken, map[string]any{
		"name": "Reveal", "entries": map[string]string{"password": "synthetic-reveal-secret"},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("create=%d %v", st, created)
	}
	uid, _ := created["uid"].(string)
	if uid == "" {
		t.Fatalf("create returned no uid: %v", created)
	}
	st, revealed, hdr := e.do("POST", base+"/"+uid+"/reveal", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("reveal=%d %v", st, revealed)
	}
	if got := hdr.Get("ETag"); got != "" {
		t.Errorf("reveal ETag=%q, want empty", got)
	}
	if got := hdr.Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Errorf("reveal Cache-Control=%q, want no-store", got)
	}
	if got := hdr.Get("Pragma"); got != "no-cache" {
		t.Errorf("reveal Pragma=%q, want no-cache", got)
	}
	if got := hdr.Get("Expires"); got != "0" {
		t.Errorf("reveal Expires=%q, want 0", got)
	}
}
