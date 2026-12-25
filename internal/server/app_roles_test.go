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
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
)

func jwtClaimsForTest(t *testing.T, raw string) map[string]any {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt invalide: %s", raw)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

func hasStringClaim(claims map[string]any, key, wanted string) bool {
	raw, _ := claims[key].([]any)
	for _, v := range raw {
		if v == wanted {
			return true
		}
	}
	return false
}

func TestAppRolesMappingsClaimsAndBuiltinCLIClient(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	redirectURI := "https://app.example.test/callback"
	st, createdApp, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Orders App", "public": false, "trusted": true, "redirectUris": []string{redirectURI},
		"scopes": []string{"openid", "profile", "email", "groups", "offline_access", "api://minicloud/resources.read"},
	}, nil)
	if st != 201 {
		t.Fatalf("create app=%d %v", st, createdApp)
	}
	app := createdApp["application"].(map[string]any)
	clientID := app["clientId"].(string)
	clientSecret := createdApp["clientSecret"].(string)
	base := "/api/v1/tenants/acme/applications/" + clientID

	if st, body, _ := e.do("POST", base+"/roles", e.ownerToken, map[string]string{"role": "admin", "description": "Admin applicatif"}, nil); st != 201 {
		t.Fatalf("create role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", base+"/roles", e.ownerToken, map[string]string{"role": "reader"}, nil); st != 201 {
		t.Fatalf("create reader role=%d %v", st, body)
	}
	if st, _, _ := e.do("POST", base+"/roles", e.ownerToken, map[string]string{"role": "bad role"}, nil); st != 422 {
		t.Fatalf("invalid role=%d", st)
	}
	if st, _, _ := e.do("POST", base+"/roles", e.ownerToken, map[string]string{"role": "admin"}, nil); st != 409 {
		t.Fatalf("duplicate role=%d", st)
	}
	if st, _, _ := e.do("POST", base+"/roles", e.readerToken, map[string]string{"role": "nope"}, nil); st != 403 {
		t.Fatalf("reader role write=%d", st)
	}
	if st, body, _ := e.do("POST", base+"/roleMappings", e.ownerToken, map[string]string{"group": "admins", "role": "admin"}, nil); st != 201 {
		t.Fatalf("mapping=%d %v", st, body)
	}
	if st, _, _ := e.do("POST", base+"/roleMappings", e.ownerToken, map[string]string{"group": "admins", "role": "admin"}, nil); st != 409 {
		t.Fatalf("duplicate mapping=%d", st)
	}
	if st, body, _ := e.do("POST", base+"/roleMappings", e.ownerToken, map[string]string{"group": "admins", "role": "ghost"}, nil); st != 422 {
		t.Fatalf("mapping ghost role=%d %v", st, body)
	}

	st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Roles User", "email": "roles@local.test", "password": "password123", "groups": []string{"admins"},
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, user)
	}
	userUID := user["uid"].(string)
	verifier, _ := auth.NewRandomToken(32)
	challenge := auth.PKCEChallenge(verifier)
	authForm := url.Values{
		"client_id": {clientID}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"openid profile email groups offline_access"}, "state": {"st-1"}, "nonce": {"no-1"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
		"identifier": {"roles@local.test"}, "password": {"password123"},
	}
	noRedirect := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noRedirect.PostForm(e.ts.URL+"/identity/acme/v1/authorize", authForm)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("authorize=%d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	code := loc.Query().Get("code")
	tokenForm := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI},
		"client_id": {clientID}, "client_secret": {clientSecret}, "code_verifier": {verifier},
	}
	res, err = http.PostForm(e.ts.URL+"/identity/acme/v1/token", tokenForm)
	if err != nil {
		t.Fatal(err)
	}
	var tokens map[string]any
	_ = json.NewDecoder(res.Body).Decode(&tokens)
	_ = res.Body.Close()
	if res.StatusCode != 200 || tokens["access_token"] == nil || tokens["id_token"] == nil || tokens["refresh_token"] == nil {
		t.Fatalf("token=%d %v", res.StatusCode, tokens)
	}
	claims := jwtClaimsForTest(t, tokens["id_token"].(string))
	if !hasStringClaim(claims, "roles", "admin") || !hasStringClaim(claims, "groups", "admins") {
		t.Fatalf("id_token claims=%v", claims)
	}

	accessToken := tokens["access_token"].(string)
	refreshToken := tokens["refresh_token"].(string)
	req, _ := http.NewRequest("GET", e.ts.URL+"/identity/acme/v1/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	_ = json.NewDecoder(res.Body).Decode(&info)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !hasStringClaim(info, "roles", "admin") || !hasStringClaim(info, "groups", "admins") {
		t.Fatalf("userinfo=%d %v", res.StatusCode, info)
	}
	introspect := func(token string) map[string]any {
		res := postFormAuthed(t, e.ts.URL+"/identity/acme/v1/introspect", e.ownerToken, url.Values{"token": {token}})
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		_ = res.Body.Close()
		return out
	}
	if out := introspect(accessToken); out["active"] != true || !hasStringClaim(out, "roles", "admin") || !hasStringClaim(out, "groups", "admins") {
		t.Fatalf("introspect access=%v", out)
	}
	if out := introspect(refreshToken); out["active"] != true || out["token_type"] != "refresh_token" || !hasStringClaim(out, "roles", "admin") {
		t.Fatalf("introspect refresh=%v", out)
	}

	// Removing the user's group removes the role on the next refresh token.
	_, groupsBody, _ := e.do("GET", "/api/v1/tenants/acme/groups", e.ownerToken, nil, nil)
	groupUID := ""
	for _, raw := range groupsBody["items"].([]any) {
		g := raw.(map[string]any)
		if g["name"] == "admins" {
			groupUID = g["uid"].(string)
		}
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/groups/"+groupUID+"/members/"+userUID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("remove member=%d", st)
	}
	refreshForm := url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {refreshToken},
		"client_id": {clientID}, "client_secret": {clientSecret},
	}
	res, err = http.PostForm(e.ts.URL+"/identity/acme/v1/token", refreshForm)
	if err != nil {
		t.Fatal(err)
	}
	var refreshed map[string]any
	_ = json.NewDecoder(res.Body).Decode(&refreshed)
	_ = res.Body.Close()
	if res.StatusCode != 200 || refreshed["id_token"] == nil {
		t.Fatalf("refresh=%d %v", res.StatusCode, refreshed)
	}
	claims = jwtClaimsForTest(t, refreshed["id_token"].(string))
	if roles, ok := claims["roles"].([]any); ok && len(roles) > 0 {
		t.Fatalf("roles still present after group removal: %v", claims)
	}
	req, _ = http.NewRequest("GET", e.ts.URL+"/identity/acme/v1/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	info = map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&info)
	_ = res.Body.Close()
	if roles, ok := info["roles"].([]any); ok && len(roles) > 0 {
		t.Fatalf("userinfo roles still present: %v", info)
	}

	// Built-in CLI OAuth client.
	_, appsBody, _ := e.do("GET", "/api/v1/tenants/acme/applications", e.ownerToken, nil, nil)
	if !strings.Contains(mustJSON(appsBody), `"clientId":"minicloud-cli"`) {
		t.Fatalf("minicloud-cli missing from applications: %v", appsBody)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/applications/minicloud-cli", e.ownerToken, nil, nil); st != 409 {
		t.Fatalf("delete minicloud-cli=%d", st)
	}
	cliQuery := url.Values{
		"client_id": {"minicloud-cli"}, "redirect_uri": {"http://127.0.0.1:53682/callback"},
		"response_type": {"code"}, "scope": {"openid profile email"},
		"state": {"cli-state"}, "nonce": {"cli-nonce"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	res, err = http.Get(e.ts.URL + "/identity/acme/v1/authorize?" + cliQuery.Encode())
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(page), "MiniCloud Identity") {
		t.Fatalf("cli authorize=%d %s", res.StatusCode, page)
	}

	// Public contract: no external component details leaked.
	checkNoExternalDetails(t, mustJSON(appsBody))
	_, usersBody, _ := e.do("GET", "/api/v1/tenants/acme/directory/users", e.ownerToken, nil, nil)
	_, managedBody, _ := e.do("GET", "/api/v1/tenants/acme/managedIdentities", e.ownerToken, nil, nil)
	_, rolesBody, _ := e.do("GET", base+"/roles", e.ownerToken, nil, nil)
	_, mappingsBody, _ := e.do("GET", base+"/roleMappings", e.ownerToken, nil, nil)
	for _, raw := range []string{mustJSON(usersBody), mustJSON(groupsBody), mustJSON(managedBody), mustJSON(rolesBody), mustJSON(mappingsBody)} {
		checkNoExternalDetails(t, raw)
	}
	_, platformBody, _ := e.do("GET", "/api/v1/platform/services", e.ownerToken, nil, nil)
	if !strings.Contains(mustJSON(platformBody), "app-roles") || !strings.Contains(mustJSON(platformBody), "group-role-mapping") {
		t.Fatalf("platform identity contract missing capabilities: %v", platformBody)
	}
	_ = ctx
}

func TestApplicationPatch(t *testing.T) {
	e := newEnv(t)
	redirectURI := "https://app.example.test/callback"
	status, created, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Patch App", "public": false, "redirectUris": []string{redirectURI},
	}, nil)
	if status != 201 {
		t.Fatalf("create app=%d %v", status, created)
	}
	app := created["application"].(map[string]any)
	clientID := app["clientId"].(string)
	base := "/api/v1/tenants/acme/applications/" + clientID

	// Patch name/redirect URIs/scopes/trusted without touching public: no secret returned.
	status, patched, _ := e.do("PATCH", base, e.ownerToken, map[string]any{
		"name": "Renamed App", "redirectUris": []string{"https://app.example.test/cb2"},
		"scopes": []string{"openid", "profile"}, "trusted": true,
	}, nil)
	if status != 200 {
		t.Fatalf("patch=%d %v", status, patched)
	}
	papp := patched["application"].(map[string]any)
	if papp["name"] != "Renamed App" || papp["trusted"] != true {
		t.Fatalf("patch fields=%v", patched)
	}
	if !strings.Contains(mustJSON(papp["redirectUris"]), "cb2") {
		t.Fatalf("patch redirectUris=%v", patched)
	}
	if _, hasSecret := patched["clientSecret"]; hasSecret {
		t.Fatalf("unexpected clientSecret on non-public-transition patch: %v", patched)
	}

	// public false→true: no secret generated, app becomes public.
	status, patched, _ = e.do("PATCH", base, e.ownerToken, map[string]any{"public": true}, nil)
	if status != 200 || patched["application"].(map[string]any)["public"] != true {
		t.Fatalf("patch public=%d %v", status, patched)
	}
	if _, hasSecret := patched["clientSecret"]; hasSecret {
		t.Fatalf("unexpected clientSecret going public: %v", patched)
	}

	// public true→false: generates a secret returned exactly once.
	status, patched, _ = e.do("PATCH", base, e.ownerToken, map[string]any{"public": false}, nil)
	if status != 200 || patched["application"].(map[string]any)["public"] != false {
		t.Fatalf("patch confidential=%d %v", status, patched)
	}
	secret, hasSecret := patched["clientSecret"].(string)
	if !hasSecret || secret == "" {
		t.Fatalf("expected clientSecret once on public→confidential: %v", patched)
	}

	// GET never exposes the secret or secret hash.
	status, got, _ := e.do("GET", base, e.ownerToken, nil, nil)
	if status != 200 || got["clientSecret"] != nil || got["public"] != false || mustJSON(got) == "" {
		t.Fatalf("get app=%d %v", status, got)
	}
	if strings.Contains(strings.ToLower(mustJSON(got)), "secret") {
		t.Fatalf("GET leaks secret: %v", got)
	}

	// Validation matches create: empty name rejected.
	if status, _, _ := e.do("PATCH", base, e.ownerToken, map[string]any{"name": " "}, nil); status != 422 {
		t.Fatalf("patch empty name=%d", status)
	}
	// Invalid scope rejected.
	if status, _, _ := e.do("PATCH", base, e.ownerToken, map[string]any{"scopes": []string{"unknown-scope"}}, nil); status != 422 {
		t.Fatalf("patch bad scope=%d", status)
	}
	// reader cannot patch (rbac/manage).
	if status, _, _ := e.do("PATCH", base, e.readerToken, map[string]any{"name": "x"}, nil); status != 403 {
		t.Fatalf("reader patch=%d", status)
	}
	// Missing application returns 404.
	if status, _, _ := e.do("PATCH", "/api/v1/tenants/acme/applications/missing-client", e.ownerToken, map[string]any{"name": "x"}, nil); status != 404 {
		t.Fatalf("patch missing=%d", status)
	}
}

func checkNoExternalDetails(t *testing.T, raw string) {
	t.Helper()
	lower := strings.ToLower(raw)
	for _, forbidden := range []string{"ldap", "lldap", "authelia", `"backend"`, `"image"`, `"issuer"`} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("public contract leaks %q: %s", forbidden, raw)
		}
	}
}

type fakeOIDC struct {
	server        *httptest.Server
	mu            sync.Mutex
	sub           string
	email         string
	name          string
	groups        []string
	emailVerified *bool
	key           *rsa.PrivateKey
	codes         map[string]string
}

func newFakeOIDC(t *testing.T) *fakeOIDC {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeOIDC{key: key, codes: map[string]string{}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": f.server.URL, "authorization_endpoint": f.server.URL + "/authorize", "token_endpoint": f.server.URL + "/token", "jwks_uri": f.server.URL + "/jwks",
				"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
				"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
			})
		case "/jwks":
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256", "n": base64.RawURLEncoding.EncodeToString(f.key.PublicKey.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(f.key.PublicKey.E)).Bytes())}}})
		case "/authorize":
			q := r.URL.Query()
			code := "code-" + time.Now().Format("150405.000000000")
			f.mu.Lock()
			f.codes[code] = q.Get("nonce")
			f.mu.Unlock()
			http.Redirect(w, r, q.Get("redirect_uri")+"?code="+code+"&state="+q.Get("state"), http.StatusFound)
		case "/token":
			_ = r.ParseForm()
			code := r.FormValue("code")
			f.mu.Lock()
			nonce := f.codes[code]
			delete(f.codes, code)
			sub, email, name, groups := f.sub, f.email, f.name, append([]string{}, f.groups...)
			emailVerified := true
			if f.emailVerified != nil {
				emailVerified = *f.emailVerified
			}
			f.mu.Unlock()
			now := time.Now().Unix()
			header, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": "k1"})
			payload, _ := json.Marshal(map[string]any{"iss": f.server.URL, "aud": "portal", "sub": sub, "email": email, "email_verified": emailVerified, "name": name, "groups": groups, "nonce": nonce, "iat": now, "exp": now + 600})
			enc := base64.RawURLEncoding.EncodeToString
			signing := enc(header) + "." + enc(payload)
			sum := sha256.Sum256([]byte(signing))
			sig, _ := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, sum[:])
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "opaque", "token_type": "Bearer", "expires_in": 600, "id_token": signing + "." + enc(sig)})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeOIDC) set(sub, email, name string, groups ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sub, f.email, f.name, f.groups = sub, email, name, groups
}

func oidcPortalLogin(t *testing.T, baseURL string) int {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res, err := client.Get(baseURL + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res.StatusCode
}

func TestExternalOIDCRespectsDisabledBlockedAndSyncsOnlyGroups(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	fake := newFakeOIDC(t)
	if st, body, _ := e.do("PUT", "/api/v1/settings/identity", e.ownerToken, map[string]string{
		"issuer": fake.server.URL, "clientId": "portal", "clientSecret": "top-secret",
	}, nil); st != 200 {
		t.Fatalf("settings identity=%d %v", st, body)
	}

	fed, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, "sub-fed-ext", "idp@example.test", "IdP Name", []string{"old-claims"})
	if err != nil {
		t.Fatal(err)
	}
	if st, body, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+fed.UID, e.ownerToken, map[string]any{
		"name": "Edited Name", "email": "edited@example.test",
	}, nil); st != 200 {
		t.Fatalf("patch federated=%d %v", st, body)
	}
	fake.set("sub-fed-ext", "idp@example.test", "IdP Name", "new-claims")
	if st := oidcPortalLogin(t, e.ts.URL); st != 200 {
		t.Fatalf("external login after edit=%d", st)
	}
	synced, _ := e.st.GetPrincipal(ctx, fed.UID)
	if synced.Name != "Edited Name" || synced.Email != "edited@example.test" || strings.Join(synced.Groups, ",") != "new-claims" {
		t.Fatalf("federated sync=%+v", synced)
	}

	if st, _, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+fed.UID, e.ownerToken, map[string]any{"disabled": true}, nil); st != 200 {
		t.Fatalf("disable federated=%d", st)
	}
	fake.set("sub-fed-ext", "idp@example.test", "IdP Name", "new-claims")
	if st := oidcPortalLogin(t, e.ts.URL); st != 403 {
		t.Fatalf("disabled federated login=%d", st)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/directory/users/"+fed.UID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete federated=%d", st)
	}
	if st := oidcPortalLogin(t, e.ts.URL); st != 403 {
		t.Fatalf("blocked federated login=%d", st)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Recreated Local", "email": "edited@example.test", "password": "password123",
	}, nil); st != 201 {
		t.Fatalf("recreate user=%d %v", st, body)
	}
	if st := oidcPortalLogin(t, e.ts.URL); st != 200 {
		t.Fatalf("federated login after unblock=%d", st)
	}
	var buf bytes.Buffer
	_ = buf
}
