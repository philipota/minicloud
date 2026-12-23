package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"testing"
)

func TestDBStudioOIDCTokenIncludesDefaultUserRole(t *testing.T) {
	e := newEnv(t)
	st, saved, _ := e.do("PUT", "/api/v1/tenants/acme/dbstudio/config", e.ownerToken, map[string]any{
		"enabled": true, "studioUrl": "https://db.acme.home.lab",
		"sealerKid": "0123456789abcdef", "sealerPublicKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}, nil)
	if st != 200 {
		t.Fatalf("save config status=%d body=%v", st, saved)
	}
	st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Studio User", "email": "studio@local.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create local user status=%d body=%v", st, user)
	}
	st, rotated, _ := e.do("POST", "/api/v1/tenants/acme/dbstudio/client-secret", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("rotate client secret status=%d body=%v", st, rotated)
	}
	clientSecret, _ := rotated["clientSecret"].(string)
	if clientSecret == "" {
		t.Fatalf("missing rotated client secret: %v", rotated)
	}

	const clientID = "minicloud-dbstudio"
	const redirectURI = "https://db.acme.home.lab/api/auth/oidc/callback"
	baseForm := url.Values{
		"client_id": {clientID}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"openid profile email"}, "state": {"studio-state"}, "nonce": {"studio-nonce"},
	}
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	authorizeURL := e.ts.URL + "/identity/acme/v1/authorize"
	res, err := browser.Get(authorizeURL + "?" + baseForm.Encode())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("authorize page status=%d", res.StatusCode)
	}
	loginForm := cloneValues(baseForm)
	loginForm.Set("identifier", "studio@local.test")
	loginForm.Set("password", "password123")
	res, err = browser.PostForm(authorizeURL, loginForm)
	if err != nil {
		t.Fatal(err)
	}
	consentBody, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("consent page status=%d body=%s", res.StatusCode, consentBody)
	}
	consentForm := cloneValues(baseForm)
	consentForm.Set("consent_action", "allow")
	res, err = browser.PostForm(authorizeURL, consentForm)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("consent allow status=%d", res.StatusCode)
	}
	loc, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "studio-state" {
		t.Fatalf("authorize redirect=%s", res.Header.Get("Location"))
	}
	tokenForm := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI},
		"client_id": {clientID}, "client_secret": {clientSecret},
	}
	res, err = http.PostForm(e.ts.URL+"/identity/acme/v1/token", tokenForm)
	if err != nil {
		t.Fatal(err)
	}
	var tokens map[string]any
	_ = json.NewDecoder(res.Body).Decode(&tokens)
	_ = res.Body.Close()
	if res.StatusCode != 200 || tokens["id_token"] == nil {
		t.Fatalf("token status=%d body=%v", res.StatusCode, tokens)
	}
	claims := jwtClaimsForTest(t, tokens["id_token"].(string))
	if !hasStringClaim(claims, "roles", "user") {
		t.Fatalf("dbstudio id_token claims=%v", claims)
	}
}
