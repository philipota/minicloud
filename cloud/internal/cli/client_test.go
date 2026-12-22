package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestServicePrincipalLoginRefreshAndAPIError(t *testing.T) {
	var mu sync.Mutex
	tokenCalls := []string{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/identity/acme/v1/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": tsURL(r), "authorization_endpoint": tsURL(r) + "/identity/acme/v1/authorize",
				"token_endpoint": tsURL(r) + "/identity/acme/v1/token", "userinfo_endpoint": tsURL(r) + "/identity/acme/v1/userinfo",
				"jwks_uri": tsURL(r) + "/identity/acme/v1/jwks",
			})
		case "/identity/acme/v1/token":
			_ = r.ParseForm()
			grant := r.FormValue("grant_type")
			mu.Lock()
			tokenCalls = append(tokenCalls, grant)
			mu.Unlock()
			switch grant {
			case "client_credentials":
				if r.FormValue("client_id") != "cid" || r.FormValue("client_secret") != "csecret" {
					http.Error(w, `{"error":{"message":"bad client"}}`, 401)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-sp-1", "refresh_token": "refresh-sp-1", "token_type": "Bearer", "expires_in": 3600})
			case "refresh_token":
				if r.FormValue("refresh_token") != "refresh-sp-1" {
					http.Error(w, `{"error":{"message":"bad refresh"}}`, 400)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-sp-2", "refresh_token": "refresh-sp-2", "token_type": "Bearer", "expires_in": 3600})
			default:
				http.Error(w, "bad grant", 400)
			}
		case "/api/v1/me":
			if r.Header.Get("Authorization") != "Bearer access-sp-1" && r.Header.Get("Authorization") != "Bearer access-sp-2" {
				http.Error(w, "unauthorized", 401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "u1", "name": "Service", "tenantUid": "t1"})
		case "/api/v1/forbidden":
			http.Error(w, `{"error":{"code":"forbidden","message":"permission refusée"}}`, 403)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	env, out, errBuf := testEnv()
	env.ConfigPath = configPath
	env.HTTPClient = ts.Client()
	env.Getenv = func(k string) string {
		if k == "MINICLOUD_CONFIG" {
			return configPath
		}
		return ""
	}
	code := Run([]string{"login", "--service-principal", "--server", ts.URL, "--tenant", "acme", "--client-id", "cid", "--client-secret", "csecret", "--profile", "p1"}, env)
	if code != 0 {
		t.Fatalf("login code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	combined := out.String() + errBuf.String()
	if strings.Contains(combined, "csecret") || strings.Contains(combined, "access-sp-1") || strings.Contains(combined, "refresh-sp-1") {
		t.Fatalf("secret leaked in output: %q", combined)
	}
	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	profile := cfg.Profiles["p1"]
	if profile.AuthMethod != "service_principal" || profile.ClientID != "cid" || profile.AccessToken != "access-sp-1" {
		t.Fatalf("profile=%+v", profile)
	}
	fi, _ := os.Stat(configPath)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("config mode=%o", fi.Mode().Perm())
	}
	profile.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	cfg.Profiles["p1"] = profile
	if err := SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	apiEnv, _, _ := testEnv()
	apiEnv.ConfigPath = configPath
	apiEnv.HTTPClient = ts.Client()
	apiEnv.Getenv = env.Getenv
	apiEnv.Now = time.Now
	client, err := NewAPIClient(&apiEnv, Globals{Profile: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	var me map[string]any
	if err := client.Do(context.Background(), "GET", "/api/v1/me", nil, &me); err != nil {
		t.Fatal(err)
	}
	if me["uid"] != "u1" {
		t.Fatalf("me=%v", me)
	}
	cfg, _ = LoadConfig(configPath)
	if cfg.Profiles["p1"].AccessToken != "access-sp-2" || cfg.Profiles["p1"].RefreshToken != "refresh-sp-2" {
		t.Fatalf("profile not refreshed: %+v", cfg.Profiles["p1"])
	}
	mu.Lock()
	calls := strings.Join(tokenCalls, ",")
	mu.Unlock()
	if calls != "client_credentials,refresh_token" {
		t.Fatalf("token calls=%s", calls)
	}
	err = client.Do(context.Background(), "GET", "/api/v1/forbidden", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected APIError, got %v", err)
	}
	if apiErr.Status != 403 || !strings.Contains(err.Error(), "permission refusée") || strings.Contains(err.Error(), "access-sp-2") {
		t.Fatalf("api error=%v status=%d", err, apiErr.Status)
	}
}

func netListen(addr string) (net.Listener, error) { return net.Listen("tcp", addr) }

func tsURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func TestLoopbackLoginFlowAndLogout(t *testing.T) {
	var tokenForm url.Values
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/identity/acme/v1/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": tsURL(r), "authorization_endpoint": tsURL(r) + "/identity/acme/v1/authorize",
				"token_endpoint": tsURL(r) + "/identity/acme/v1/token", "userinfo_endpoint": tsURL(r) + "/identity/acme/v1/userinfo",
				"jwks_uri": tsURL(r) + "/identity/acme/v1/jwks",
			})
		case "/identity/acme/v1/token":
			_ = r.ParseForm()
			tokenForm = r.Form
			if r.FormValue("grant_type") != "authorization_code" || r.FormValue("code") != "code-1" || r.FormValue("code_verifier") == "" {
				http.Error(w, `{"error":{"message":"bad code"}}`, 400)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-pkce-1", "refresh_token": "refresh-pkce-1", "token_type": "Bearer", "expires_in": 3600})
		case "/api/v1/me":
			if r.Header.Get("Authorization") != "Bearer access-pkce-1" {
				http.Error(w, "unauthorized", 401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "u2", "name": "User", "tenantUid": "t1"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	env, out, errBuf := testEnv()
	env.ConfigPath = configPath
	env.HTTPClient = ts.Client()
	env.Getenv = func(k string) string {
		if k == "MINICLOUD_CONFIG" {
			return configPath
		}
		return ""
	}
	var listenAddr string
	var redirectURI string
	var browserCalled bool
	env.OpenBrowser = func(authURL string) error {
		browserCalled = true
		u, err := url.Parse(authURL)
		if err != nil {
			return err
		}
		state := u.Query().Get("state")
		if state == "" || u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("client_id") != "minicloud-cli" {
			return errors.New("authorize url invalide: " + authURL)
		}
		res, err := http.Get(redirectURI + "?code=code-1&state=" + url.QueryEscape(state))
		if err != nil {
			return err
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(body), "Connexion terminée") {
			return errors.New("callback invalide")
		}
		return nil
	}
	// Reserve a free loopback port for the callback listener.
	ln, err := netListen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listenAddr = ln.Addr().String()
	_ = ln.Close()
	redirectURI = "http://" + listenAddr + "/callback"
	env.ListenAddr = listenAddr
	env.RedirectURI = redirectURI
	code := Run([]string{"login", "--server", ts.URL, "--tenant", "acme", "--profile", "pkce"}, env)
	if code != 0 {
		t.Fatalf("login code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	if !browserCalled {
		t.Fatal("browser opener not called")
	}
	if strings.Contains(out.String()+errBuf.String(), "access-pkce-1") || strings.Contains(out.String()+errBuf.String(), "refresh-pkce-1") {
		t.Fatalf("token leaked: %q", out.String()+errBuf.String())
	}
	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Profiles["pkce"]
	if p.AuthMethod != "pkce" || p.RefreshToken != "refresh-pkce-1" || p.Server != ts.URL || p.Tenant != "acme" {
		t.Fatalf("profile=%+v tokenForm=%v", p, tokenForm)
	}
	env2, _, err2 := testEnv()
	env2.ConfigPath = configPath
	env2.Getenv = env.Getenv
	if code := Run([]string{"logout", "--profile", "pkce"}, env2); code != 0 {
		t.Fatalf("logout code=%d err=%s", code, err2.String())
	}
	cfg, _ = LoadConfig(configPath)
	if _, exists := cfg.Profiles["pkce"]; exists {
		t.Fatalf("profile still exists: %+v", cfg)
	}
}

var _ = bytes.MinRead
