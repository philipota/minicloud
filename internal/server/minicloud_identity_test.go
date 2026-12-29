package server

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/auth"
)

func TestMiniCloudIdentityOIDCFlowDirectoryUsersAndSSO(t *testing.T) {
	e := newEnv(t)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Alice Local", "email": "alice@local.test", "password": "password123", "groups": []string{"admins"},
	}, nil)
	if st != 201 || created["hasPassword"] != true || created["secretHash"] != nil {
		t.Fatalf("create local user=%d %v", st, created)
	}
	// Rotate the security stamp so the store-backed authorization code path
	// must reload it before creating the portal web session.
	if _, err := e.st.RotateSecurityStamp(t.Context(), created["uid"].(string)); err != nil {
		t.Fatalf("rotate security stamp: %v", err)
	}
	if st, _, _ = e.do("POST", "/api/v1/tenants/acme/directory/users", e.readerToken, map[string]any{"name": "Nope", "email": "nope@local.test", "password": "password123"}, nil); st != 403 {
		t.Fatalf("reader create local user=%d", st)
	}
	st, users, _ := e.do("GET", "/api/v1/tenants/acme/directory/users", e.ownerToken, nil, nil)
	if st != 200 || len(users["items"].([]any)) < 1 || !strings.Contains(mustJSON(users), "alice@local.test") || strings.Contains(mustJSON(users), "secret") {
		t.Fatalf("list local users=%d %v", st, users)
	}

	// Discovery and JWKS.
	res, err := http.Get(e.ts.URL + "/identity/acme/v1/.well-known/openid-configuration")
	if err != nil {
		t.Fatal(err)
	}
	rawDisc, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(rawDisc), "/identity/"+e.ten.UID+"/v1/authorize") || !strings.Contains(string(rawDisc), `"S256"`) {
		t.Fatalf("discovery=%d %s", res.StatusCode, rawDisc)
	}
	res, err = http.Get(e.ts.URL + "/identity/acme/v1/jwks")
	if err != nil {
		t.Fatal(err)
	}
	var jwks map[string]any
	_ = json.NewDecoder(res.Body).Decode(&jwks)
	_ = res.Body.Close()
	keys := jwks["keys"].([]any)
	if len(keys) != 1 || keys[0].(map[string]any)["kty"] != "RSA" {
		t.Fatalf("jwks=%v", jwks)
	}

	// Authorization code flow with PKCE and a local user.
	verifier, _ := auth.NewRandomToken(32)
	challenge := auth.PKCEChallenge(verifier)
	redirectURI := "http://127.0.0.1:19999/auth/callback"
	q := url.Values{
		"client_id": {"minicloud-portal"}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"openid profile email groups"}, "state": {"state-1"}, "nonce": {"nonce-1"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	res, err = http.Get(e.ts.URL + "/identity/acme/v1/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(page), "MiniCloud Identity") {
		t.Fatalf("authorize page=%d %s", res.StatusCode, page)
	}
	// Wrong password is rejected.
	form := url.Values{}
	for k, vs := range q {
		form[k] = append([]string{}, vs...)
	}
	form.Set("identifier", "alice@local.test")
	form.Set("password", "wrong-password")
	res, err = http.PostForm(e.ts.URL+"/identity/"+e.ten.UID+"/v1/authorize", form)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("wrong password=%d", res.StatusCode)
	}
	// Correct password redirects with code.
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	form.Set("password", "password123")
	res, err = client.PostForm(e.ts.URL+"/identity/"+e.ten.UID+"/v1/authorize", form)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("authorize submit=%d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	if loc.Query().Get("state") != "state-1" || loc.Query().Get("code") == "" {
		t.Fatalf("redirect=%s", res.Header.Get("Location"))
	}
	code := loc.Query().Get("code")

	// Token exchange + ID token JWT signature verification with the JWKS.
	tokenForm := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI},
		"client_id": {"minicloud-portal"}, "code_verifier": {verifier},
	}
	res, err = http.PostForm(e.ts.URL+"/identity/acme/v1/token", tokenForm)
	if err != nil {
		t.Fatal(err)
	}
	var tokens map[string]any
	_ = json.NewDecoder(res.Body).Decode(&tokens)
	_ = res.Body.Close()
	if res.StatusCode != 200 || tokens["access_token"] == nil || tokens["id_token"] == nil {
		t.Fatalf("token=%d %v", res.StatusCode, tokens)
	}
	claims := verifyJWTWithJWKS(t, tokens["id_token"].(string), keys[0].(map[string]any))
	if claims["sub"] != "alice@local.test" || claims["aud"] != "minicloud-portal" || claims["nonce"] != "nonce-1" || claims["email"] != "alice@local.test" || claims["email_verified"] != true {
		t.Fatalf("id_token claims=%v", claims)
	}
	// Replay of the code is rejected.
	res, _ = http.PostForm(e.ts.URL+"/identity/acme/v1/token", tokenForm)
	_ = res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("code replay=%d", res.StatusCode)
	}
	// Userinfo with the issued access token.
	req, _ := http.NewRequest("GET", e.ts.URL+"/identity/acme/v1/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+tokens["access_token"].(string))
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	_ = json.NewDecoder(res.Body).Decode(&info)
	_ = res.Body.Close()
	if res.StatusCode != 200 || info["sub"] != "alice@local.test" || info["tid"] != e.ten.UID {
		t.Fatalf("userinfo=%d %v", res.StatusCode, info)
	}

	// Client credentials for a service principal.
	st, sp, _ := e.do("POST", "/api/v1/tenants/acme/servicePrincipals", e.ownerToken, map[string]string{"name": "identity-client"}, nil)
	if st != 201 {
		t.Fatalf("sp=%d %v", st, sp)
	}
	ccForm := url.Values{"grant_type": {"client_credentials"}, "client_id": {sp["clientId"].(string)}, "client_secret": {sp["clientSecret"].(string)}}
	res, err = http.PostForm(e.ts.URL+"/identity/acme/v1/token", ccForm)
	if err != nil {
		t.Fatal(err)
	}
	var cc map[string]any
	_ = json.NewDecoder(res.Body).Decode(&cc)
	_ = res.Body.Close()
	if res.StatusCode != 200 || cc["access_token"] == nil {
		t.Fatalf("client_credentials=%d %v", res.StatusCode, cc)
	}

	// Built-in portal SSO: /auth/login uses MiniCloud Identity when no external OIDC is configured.
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	res, err = browser.Get(e.ts.URL + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	loginPage, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(loginPage), "MiniCloud Identity") {
		t.Fatalf("built-in login page=%d %s", res.StatusCode, loginPage)
	}
	idpURL := res.Request.URL.String()
	hiddenRE := regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`)
	loginForm := url.Values{}
	for _, match := range hiddenRE.FindAllStringSubmatch(string(loginPage), -1) {
		loginForm.Set(match[1], match[2])
	}
	loginForm.Set("identifier", "alice@local.test")
	loginForm.Set("password", "password123")
	res, err = browser.PostForm(idpURL, loginForm)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("portal login final=%d %s", res.StatusCode, body)
	}
	res, err = browser.Get(e.ts.URL + "/api/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	var me map[string]any
	_ = json.NewDecoder(res.Body).Decode(&me)
	_ = res.Body.Close()
	if res.StatusCode != 200 || me["email"] != "alice@local.test" || me["csrfToken"] == "" {
		t.Fatalf("portal sso me=%d %v", res.StatusCode, me)
	}
}

func verifyJWTWithJWKS(t *testing.T, raw string, jwk map[string]any) map[string]any {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt malformé: %s", raw)
	}
	enc := base64.RawURLEncoding
	nBytes, _ := enc.DecodeString(jwk["n"].(string))
	eBytes, _ := enc.DecodeString(jwk["e"].(string))
	pub := &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: int(new(big.Int).SetBytes(eBytes).Int64())}
	signing := parts[0] + "." + parts[1]
	sum := sha256.Sum256([]byte(signing))
	sig, err := enc.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("signature id_token invalide: %v", err)
	}
	payload, err := enc.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(payload), &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}
