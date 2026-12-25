package server

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

func TestPortalOIDCLoginSessionCSRFAndAPI(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	alice, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, "sub-alice", "alice@example.test", "Alice", []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	ra, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ra, PrincipalUID: alice.UID, Role: "owner", ScopeType: "tenant", ScopeUID: e.ten.UID, TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	codes := map[string]string{}
	var oidc *httptest.Server
	oidc = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": oidc.URL, "authorization_endpoint": oidc.URL + "/authorize", "token_endpoint": oidc.URL + "/token", "jwks_uri": oidc.URL + "/jwks",
				"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
				"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
			})
		case "/jwks":
			eBytes := big.NewInt(int64(key.PublicKey.E)).Bytes()
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256", "n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(eBytes)}}})
		case "/authorize":
			q := r.URL.Query()
			code := "code-" + time.Now().Format("150405.000000000")
			mu.Lock()
			codes[code] = q.Get("nonce")
			mu.Unlock()
			loc := q.Get("redirect_uri") + "?code=" + code + "&state=" + q.Get("state")
			http.Redirect(w, r, loc, http.StatusFound)
		case "/token":
			_ = r.ParseForm()
			code := r.FormValue("code")
			mu.Lock()
			nonce := codes[code]
			delete(codes, code)
			mu.Unlock()
			now := time.Now().Unix()
			header, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": "k1"})
			payload, _ := json.Marshal(map[string]any{"iss": oidc.URL, "aud": "portal", "sub": "sub-alice", "email": "alice@example.test", "email_verified": true, "name": "Alice", "groups": []string{"admins"}, "nonce": nonce, "iat": now, "exp": now + 600})
			enc := base64.RawURLEncoding.EncodeToString
			signing := enc(header) + "." + enc(payload)
			sum := sha256.Sum256([]byte(signing))
			sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "opaque", "token_type": "Bearer", "expires_in": 600, "id_token": signing + "." + enc(sig)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer oidc.Close()

	// Configure OIDC through the API/settings, as required by the product contract.
	status, body, _ := e.do("PUT", "/api/v1/settings/identity", e.ownerToken, map[string]string{"issuer": oidc.URL, "clientId": "portal", "clientSecret": "top-secret"}, nil)
	if status != 200 {
		t.Fatalf("settings identity=%d %v", status, body)
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res, err := client.Get(e.ts.URL + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	finalBody, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("login final=%d %s", res.StatusCode, finalBody)
	}

	meRes, err := client.Get(e.ts.URL + "/api/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	meRaw, _ := io.ReadAll(meRes.Body)
	_ = meRes.Body.Close()
	var me map[string]any
	_ = json.Unmarshal(meRaw, &me)
	if meRes.StatusCode != 200 || me["uid"] != alice.UID || me["csrfToken"] == "" {
		t.Fatalf("me=%d %s", meRes.StatusCode, meRaw)
	}
	csrf := me["csrfToken"].(string)

	// Cookie-authenticated mutations require CSRF.
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/v1/tenants/acme/projects", bytes.NewBufferString(`{"name":"prod"}`))
	req.Header.Set("Content-Type", "application/json")
	res2, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res2.Body.Close()
	if res2.StatusCode != 403 {
		t.Fatalf("cookie mutation without CSRF=%d", res2.StatusCode)
	}
	req, _ = http.NewRequest("POST", e.ts.URL+"/api/v1/tenants/acme/projects", bytes.NewBufferString(`{"name":"prod"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrf)
	res3, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body3, _ := io.ReadAll(res3.Body)
	_ = res3.Body.Close()
	if res3.StatusCode != 201 {
		t.Fatalf("cookie mutation with CSRF=%d %s", res3.StatusCode, body3)
	}

	// Logout clears the session and requires CSRF.
	req, _ = http.NewRequest("POST", e.ts.URL+"/auth/logout", nil)
	req.Header.Set("X-CSRF-Token", csrf)
	res4, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res4.Body.Close()
	if res4.StatusCode != 303 && res4.StatusCode != 200 {
		t.Fatalf("logout=%d", res4.StatusCode)
	}
	meRes2, _ := client.Get(e.ts.URL + "/api/v1/me")
	_ = meRes2.Body.Close()
	if meRes2.StatusCode != 401 {
		t.Fatalf("me after logout=%d", meRes2.StatusCode)
	}
}
