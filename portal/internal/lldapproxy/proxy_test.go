package lldapproxy

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/philipota/arp-homelab/portal/internal/proxyguard"
)

func fakeJWT(exp int64) string {
	payload, _ := json.Marshal(map[string]any{"exp": exp})
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"HS512","typ":"JWT"}`)) + "." + enc(payload) + ".sig"
}

func newTestServer(t *testing.T, requiredGroup string) (*Server, *httptest.Server, *int32, *string) {
	t.Helper()
	var logins int32
	var lastCookie string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/simple/login":
			atomic.AddInt32(&logins, 1)
			var body struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Username != "admin" || body.Password != "lldap-secret" {
				http.Error(w, "bad credentials", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"token":        fakeJWT(4102444800),
				"refreshToken": "refresh-token+admin",
			})
		case "/api/graphql":
			lastCookie = r.Header.Get("Cookie")
			_, _ = w.Write([]byte("graphql-ok"))
		default:
			_, _ = w.Write([]byte("upstream:" + r.URL.Path))
		}
	}))
	t.Cleanup(upstream.Close)
	dir := t.TempDir()
	secret := filepath.Join(dir, "lldap_admin_password")
	if err := os.WriteFile(secret, []byte("lldap-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Config{
		ListenAddr:        "127.0.0.1:0",
		Upstream:          upstream.URL,
		AdminUser:         "admin",
		AdminPasswordFile: secret,
		RequiredGroup:     requiredGroup,
		CookieSecure:      true,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return srv, upstream, &logins, &lastCookie
}

func TestProxyRequiresAutheliaHeadersAndAdminGroup(t *testing.T) {
	srv, _, logins, _ := newTestServer(t, "admins")
	h := srv.Handler()

	req := httptest.NewRequest("GET", "http://lldap-ui.ar-philipot.fr/api/graphql", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("without headers = %d", rec.Code)
	}
	if atomic.LoadInt32(logins) != 0 {
		t.Fatal("upstream login should not happen without SSO")
	}

	req = httptest.NewRequest("GET", "http://lldap-ui.ar-philipot.fr/api/graphql", nil)
	req.Header.Set("Remote-User", "alice")
	req.Header.Set("Remote-Groups", "users,admins")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "graphql-ok" {
		t.Fatalf("authenticated request = %d body=%q", rec.Code, rec.Body.String())
	}
	if atomic.LoadInt32(logins) != 1 {
		t.Fatalf("logins = %d", atomic.LoadInt32(logins))
	}
	setCookies := rec.Header().Values("Set-Cookie")
	if len(setCookies) < 1 || !strings.Contains(strings.Join(setCookies, "\n"), "token=") {
		t.Fatalf("missing LLDAP token cookie: %v", setCookies)
	}
}

func TestProxyRestrictsSourceToInternalTLSGateway(t *testing.T) {
	srv, _, logins, _ := newTestServer(t, "admins")
	srv.sources = proxyguard.New("127.0.0.1")
	h := srv.Handler()

	req := httptest.NewRequest("GET", "http://lldap-ui.ar-philipot.fr/api/graphql", nil)
	req.RemoteAddr = "192.0.2.10:4242"
	req.Header.Set("Remote-User", "alice")
	req.Header.Set("Remote-Groups", "admins")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("untrusted source = %d body=%q", rec.Code, rec.Body.String())
	}
	if atomic.LoadInt32(logins) != 0 {
		t.Fatal("untrusted source must not trigger admin login")
	}

	req = httptest.NewRequest("GET", "http://lldap-ui.ar-philipot.fr/api/graphql", nil)
	req.RemoteAddr = "127.0.0.1:4242"
	req.Header.Set("Remote-User", "alice")
	req.Header.Set("Remote-Groups", "admins")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("trusted source = %d body=%q", rec.Code, rec.Body.String())
	}
}

func TestProxyInjectsAdminSessionAndCachesLogin(t *testing.T) {
	srv, _, logins, lastCookie := newTestServer(t, "admins")
	handler := srv.Handler()
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("POST", "http://lldap-ui.ar-philipot.fr/api/graphql", strings.NewReader(`{}`))
		req.Header.Set("Remote-User", "alice")
		req.Header.Set("Remote-Groups", "admins")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d = %d", i, rec.Code)
		}
		if !strings.Contains(*lastCookie, "token=") || !strings.Contains(*lastCookie, "refresh_token=") {
			t.Fatalf("admin cookies not injected: %q", *lastCookie)
		}
		if !strings.HasPrefix(*lastCookie, "token=") || !strings.Contains(*lastCookie, fakeJWT(4102444800)) {
			t.Fatalf("unexpected admin token cookie: %q", *lastCookie)
		}
	}
	if atomic.LoadInt32(logins) != 1 {
		t.Fatalf("login should be cached, got %d", atomic.LoadInt32(logins))
	}
}

func TestProxyHealthAndLogoutInterception(t *testing.T) {
	srv, _, logins, _ := newTestServer(t, "admins")
	h := srv.Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1/healthz", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("POST", "http://lldap-ui.ar-philipot.fr/auth/logout", nil)
	req.Header.Set("Remote-User", "alice")
	req.Header.Set("Remote-Groups", "admins")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", rec.Code)
	}
	if atomic.LoadInt32(logins) != 0 {
		t.Fatal("logout must not login/logout admin upstream")
	}
}

func TestLoadConfigDefaultsAndValidation(t *testing.T) {
	cfg, err := LoadConfig(map[string]string{"PORTAL_LLDAP_PROXY_LISTEN_ADDR": "0.0.0.0:17171"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Upstream != "http://lldap:17170" || cfg.AdminUser != "admin" || cfg.RequiredGroup != "admins" || !cfg.CookieSecure {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.HealthcheckURL != "http://127.0.0.1:17171/healthz" {
		t.Fatalf("healthcheck = %q", cfg.HealthcheckURL)
	}
	cfg, err = LoadConfig(map[string]string{
		"PORTAL_LLDAP_PROXY_LISTEN_ADDR":    "0.0.0.0:17171",
		"PORTAL_LLDAP_PROXY_ALLOWED_SOURCE": "internal-tls.home.lab",
	})
	if err != nil || cfg.AllowedSource != "internal-tls.home.lab" {
		t.Fatalf("allowed source config = %+v err=%v", cfg, err)
	}
	if _, err := LoadConfig(map[string]string{}); err == nil {
		t.Fatal("listen addr should be required")
	}
	if _, err := LoadConfig(map[string]string{
		"PORTAL_LLDAP_PROXY_LISTEN_ADDR": "0.0.0.0:17171",
		"PORTAL_LLDAP_UPSTREAM_URL":      "ftp://bad",
	}); err == nil {
		t.Fatal("bad upstream should fail")
	}
}
