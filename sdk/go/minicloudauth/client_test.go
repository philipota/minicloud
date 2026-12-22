package minicloudauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestClientDiscoveryAuthorizeExchangeRefreshAndUserInfo(t *testing.T) {
	var base string
	mux := http.NewServeMux()
	mux.HandleFunc("/identity/acme/v1/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token",
			"userinfo_endpoint": base + "/userinfo", "jwks_uri": base + "/jwks",
			"revocation_endpoint": base + "/revoke", "introspection_endpoint": base + "/introspect",
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.FormValue("grant_type") {
		case "authorization_code":
			if r.FormValue("code") != "code-1" || r.FormValue("code_verifier") == "" {
				http.Error(w, `{"error":{"message":"bad code"}}`, 400)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-1", "refresh_token": "refresh-1", "token_type": "Bearer", "expires_in": 3600})
		case "refresh_token":
			if r.FormValue("refresh_token") != "refresh-1" {
				http.Error(w, `{"error":{"message":"bad refresh"}}`, 400)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-2", "refresh_token": "refresh-2", "token_type": "Bearer", "expires_in": 3600})
		}
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			http.Error(w, "unauthorized", 401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"sub": "alice", "email": "alice@example.test"})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	base = ts.URL
	ctx := context.Background()
	client, err := New(ctx, Config{Issuer: base + "/identity/acme/v1/", ClientID: "app", ClientSecret: "secret", RedirectURI: "https://app.example.test/callback", Scopes: []string{"openid", "offline_access"}})
	if err != nil {
		t.Fatal(err)
	}
	verifier, challenge, err := PKCE()
	if err != nil || len(verifier) < 40 || len(challenge) < 40 {
		t.Fatalf("pkce=%q %q err=%v", verifier, challenge, err)
	}
	authURL := client.AuthCodeURL("state-1", "nonce-1", verifier)
	u, _ := url.Parse(authURL)
	q := u.Query()
	if q.Get("client_id") != "app" || q.Get("code_challenge_method") != "S256" || q.Get("state") != "state-1" || !strings.Contains(q.Get("scope"), "offline_access") {
		t.Fatalf("auth url=%s", authURL)
	}
	tokens, err := client.Exchange(ctx, "code-1", verifier)
	if err != nil || tokens.AccessToken != "access-1" || tokens.RefreshToken != "refresh-1" {
		t.Fatalf("exchange=%+v err=%v", tokens, err)
	}
	refreshed, err := client.Refresh(ctx, tokens.RefreshToken)
	if err != nil || refreshed.AccessToken != "access-2" {
		t.Fatalf("refresh=%+v err=%v", refreshed, err)
	}
	info, err := client.UserInfo(ctx, tokens.AccessToken)
	if err != nil || info["sub"] != "alice" {
		t.Fatalf("userinfo=%+v err=%v", info, err)
	}
}
