package hawtioproxy

import (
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

func newTestServer(t *testing.T, requiredGroup string) (*Server, *int32, *string) {
	t.Helper()
	var logins int32
	var lastCookie string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/console/auth/login":
			atomic.AddInt32(&logins, 1)
			var body struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Username != "admin" || body.Password != "artemis-secret" {
				http.Error(w, "bad credentials", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID_0_8161", Value: "session-value", Path: "/console", HttpOnly: true})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"principals":[{"name":"admin"}]}`))
		case "/console/user":
			lastCookie = r.Header.Get("Cookie")
			if !strings.Contains(lastCookie, "JSESSIONID_0_8161=session-value") {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`"admin"`))
		default:
			_, _ = w.Write([]byte("console-ok"))
		}
	}))
	t.Cleanup(upstream.Close)
	dir := t.TempDir()
	secret := filepath.Join(dir, "artemis_admin_password")
	if err := os.WriteFile(secret, []byte("artemis-secret\n"), 0o600); err != nil {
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
	return srv, &logins, &lastCookie
}

func TestProxyRequiresAutheliaHeadersAndAdminGroup(t *testing.T) {
	srv, logins, _ := newTestServer(t, "admins")
	h := srv.Handler()
	req := httptest.NewRequest("GET", "http://artemis.ar-philipot.fr/console/user", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("without headers = %d", rec.Code)
	}
	if atomic.LoadInt32(logins) != 0 {
		t.Fatal("upstream login should not happen without SSO")
	}
	req = httptest.NewRequest("GET", "http://artemis.ar-philipot.fr/console/user", nil)
	req.Header.Set("Remote-User", "alice")
	req.Header.Set("Remote-Groups", "users,admins")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != `"admin"` {
		t.Fatalf("authenticated request = %d body=%q", rec.Code, rec.Body.String())
	}
	if atomic.LoadInt32(logins) != 1 {
		t.Fatalf("logins = %d", atomic.LoadInt32(logins))
	}
	setCookies := strings.Join(rec.Header().Values("Set-Cookie"), "\n")
	if !strings.Contains(setCookies, "JSESSIONID_0_8161=session-value") {
		t.Fatalf("missing JSESSIONID cookie: %q", setCookies)
	}
}

func TestProxyRestrictsSourceToInternalTLSGateway(t *testing.T) {
	srv, logins, _ := newTestServer(t, "admins")
	srv.sources = proxyguard.New("127.0.0.1")
	h := srv.Handler()

	req := httptest.NewRequest("GET", "http://artemis.ar-philipot.fr/console/user", nil)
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

	req = httptest.NewRequest("GET", "http://artemis.ar-philipot.fr/console/user", nil)
	req.RemoteAddr = "127.0.0.1:4242"
	req.Header.Set("Remote-User", "alice")
	req.Header.Set("Remote-Groups", "admins")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("trusted source = %d body=%q", rec.Code, rec.Body.String())
	}
}

func TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(t *testing.T) {
	srv, logins, lastCookie := newTestServer(t, "admins")
	h := srv.Handler()
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("GET", "http://artemis.ar-philipot.fr/console/user", nil)
		req.Header.Set("Remote-User", "alice")
		req.Header.Set("Remote-Groups", "admins")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d = %d", i, rec.Code)
		}
		if !strings.Contains(*lastCookie, "JSESSIONID_0_8161=session-value") {
			t.Fatalf("admin session cookie not injected: %q", *lastCookie)
		}
	}
	if atomic.LoadInt32(logins) != 1 {
		t.Fatalf("login should be cached, got %d", atomic.LoadInt32(logins))
	}
	for _, path := range []string{"/console/auth/login", "/console/auth/logout"} {
		req := httptest.NewRequest("POST", "http://artemis.ar-philipot.fr"+path, nil)
		req.Header.Set("Remote-User", "alice")
		req.Header.Set("Remote-Groups", "admins")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("%s = %d", path, rec.Code)
		}
	}
	if atomic.LoadInt32(logins) != 1 {
		t.Fatal("auth route interception must not trigger a new upstream login")
	}
}

func TestProxyHealthAndConfig(t *testing.T) {
	srv, _, _ := newTestServer(t, "admins")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1/healthz", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
	}
	cfg, err := LoadConfig(map[string]string{"PORTAL_ARTEMIS_PROXY_LISTEN_ADDR": "0.0.0.0:17172"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Upstream != "http://artemis:8161" || cfg.AdminUser != "admin" || cfg.RequiredGroup != "admins" || !cfg.CookieSecure {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.HealthcheckURL != "http://127.0.0.1:17172/healthz" {
		t.Fatalf("healthcheck = %q", cfg.HealthcheckURL)
	}
	cfg, err = LoadConfig(map[string]string{
		"PORTAL_ARTEMIS_PROXY_LISTEN_ADDR":    "0.0.0.0:17172",
		"PORTAL_ARTEMIS_PROXY_ALLOWED_SOURCE": "internal-tls.home.lab",
	})
	if err != nil || cfg.AllowedSource != "internal-tls.home.lab" {
		t.Fatalf("allowed source config = %+v err=%v", cfg, err)
	}
	if _, err := LoadConfig(map[string]string{}); err == nil {
		t.Fatal("listen addr should be required")
	}
}
