package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/auth"
)

func TestOAuthApplicationsConsentRefreshRevokeIntrospectAndScopes(t *testing.T) {
	e := newEnv(t)
	// Local user with owner RBAC assignment.
	st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "OAuth User", "email": "oauth@local.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("local user=%d %v", st, user)
	}
	userUID := user["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": userUID, "role": "owner", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("owner assignment=%d %v", st, body)
	}
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.readerToken, map[string]any{"name": "Nope"}, nil); st != 403 {
		t.Fatalf("reader create app=%d", st)
	}
	redirectURI := "https://app.example.test/callback"
	st, createdApp, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "CLI Test", "public": false, "redirectUris": []string{redirectURI},
		"scopes": []string{"openid", "profile", "email", "groups", "offline_access", "api://minicloud/resources.read"},
	}, nil)
	if st != 201 || createdApp["clientSecret"] == nil {
		t.Fatalf("create application=%d %v", st, createdApp)
	}
	app := createdApp["application"].(map[string]any)
	clientID := app["clientId"].(string)
	clientSecret := createdApp["clientSecret"].(string)
	if st, list, _ := e.do("GET", "/api/v1/tenants/acme/applications", e.ownerToken, nil, nil); st != 200 || !strings.Contains(mustJSON(list), clientID) {
		t.Fatalf("list applications=%d %v", st, list)
	}

	verifier, _ := auth.NewRandomToken(32)
	challenge := auth.PKCEChallenge(verifier)
	baseForm := url.Values{
		"client_id": {clientID}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"openid profile email groups offline_access api://minicloud/resources.read"},
		"state": {"state-a"}, "nonce": {"nonce-a"}, "code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	authorizeURL := e.ts.URL + "/identity/acme/v1/authorize"
	// Login first -> consent page because the new application is untrusted.
	form := cloneValues(baseForm)
	form.Set("identifier", "oauth@local.test")
	form.Set("password", "password123")
	res, err := browser.Get(authorizeURL + "?" + baseForm.Encode())
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("authorize get=%v %v", res, err)
	}
	_ = res.Body.Close()
	res, err = browser.PostForm(authorizeURL, form)
	if err != nil {
		t.Fatal(err)
	}
	consentPage, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(consentPage), "Consentement") || !strings.Contains(string(consentPage), "CLI Test") {
		t.Fatalf("consent page=%d %s", res.StatusCode, consentPage)
	}
	// A query-string consent_action on GET must never bypass the consent page.
	bypassRes, err := browser.Get(authorizeURL + "?" + baseForm.Encode() + "&consent_action=allow")
	if err != nil {
		t.Fatal(err)
	}
	bypassBody, _ := io.ReadAll(bypassRes.Body)
	_ = bypassRes.Body.Close()
	if bypassRes.StatusCode != 200 || !strings.Contains(string(bypassBody), "Consentement") || bypassRes.Header.Get("Location") != "" {
		t.Fatalf("GET consent_action bypassed consent: status=%d location=%q body=%s", bypassRes.StatusCode, bypassRes.Header.Get("Location"), bypassBody)
	}
	consentForm := cloneValues(baseForm)
	consentForm.Set("consent_action", "allow")
	res, err = browser.PostForm(authorizeURL, consentForm)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("consent allow=%d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	if loc.Query().Get("code") == "" || loc.Query().Get("state") != "state-a" {
		t.Fatalf("authorize redirect=%s", res.Header.Get("Location"))
	}
	code := loc.Query().Get("code")
	badSecretForm := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI},
		"client_id": {clientID}, "client_secret": {"wrong-secret"}, "code_verifier": {verifier},
	}
	badSecretRes, err := http.PostForm(e.ts.URL+"/identity/acme/v1/token", badSecretForm)
	if err != nil {
		t.Fatal(err)
	}
	_ = badSecretRes.Body.Close()
	if badSecretRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong client secret=%d", badSecretRes.StatusCode)
	}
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
	if res.StatusCode != 200 || tokens["access_token"] == nil || tokens["refresh_token"] == nil || tokens["id_token"] == nil {
		t.Fatalf("token=%d %v", res.StatusCode, tokens)
	}
	accessToken := tokens["access_token"].(string)
	refreshToken := tokens["refresh_token"].(string)

	// Introspection sees the scoped access token, and API scope + RBAC allow access.
	introspect := func(token string) map[string]any {
		res := postFormAuthed(t, e.ts.URL+"/identity/acme/v1/introspect", e.ownerToken, url.Values{"token": {token}})
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		_ = res.Body.Close()
		return out
	}
	info := introspect(accessToken)
	if info["active"] != true || info["client_id"] != clientID || !strings.Contains(info["scope"].(string), "api://minicloud/resources.read") {
		t.Fatalf("introspect access=%v", info)
	}
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/v1/platform/services", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("scoped API call=%d", res.StatusCode)
	}

	// Refresh token rotation: old token is rejected after use.
	refreshForm := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}, "client_id": {clientID}, "client_secret": {clientSecret}}
	res, err = http.PostForm(e.ts.URL+"/identity/acme/v1/token", refreshForm)
	if err != nil {
		t.Fatal(err)
	}
	var refreshed map[string]any
	_ = json.NewDecoder(res.Body).Decode(&refreshed)
	_ = res.Body.Close()
	if res.StatusCode != 200 || refreshed["access_token"] == nil || refreshed["refresh_token"] == nil || refreshed["refresh_token"] == refreshToken {
		t.Fatalf("refresh=%d %v", res.StatusCode, refreshed)
	}
	res, _ = http.PostForm(e.ts.URL+"/identity/acme/v1/token", refreshForm)
	_ = res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("refresh replay=%d", res.StatusCode)
	}
	if info := introspect(refreshToken); info["active"] != false {
		t.Fatalf("old refresh token still active: %v", info)
	}
	newRefresh := refreshed["refresh_token"].(string)
	if info := introspect(newRefresh); info["active"] != true || info["token_type"] != "refresh_token" {
		t.Fatalf("new refresh introspect=%v", info)
	}
	// Revocation endpoint invalidates access and refresh tokens.
	res = postFormAuthed(t, e.ts.URL+"/identity/acme/v1/revoke", e.ownerToken, url.Values{"token": {refreshed["access_token"].(string)}})
	_ = res.Body.Close()
	if info := introspect(refreshed["access_token"].(string)); info["active"] != false {
		t.Fatalf("revoked access token active: %v", info)
	}
	res = postFormAuthed(t, e.ts.URL+"/identity/acme/v1/revoke", e.ownerToken, url.Values{"token": {newRefresh}})
	_ = res.Body.Close()
	if info := introspect(newRefresh); info["active"] != false {
		t.Fatalf("revoked refresh token active: %v", info)
	}

	// Existing session + stored consent allows SSO; a token without API scope is denied by API scope enforcement.
	form2 := cloneValues(baseForm)
	form2.Set("scope", "openid profile email")
	form2.Set("state", "state-b")
	form2.Set("nonce", "nonce-b")
	res, err = browser.Get(authorizeURL + "?" + form2.Encode())
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("sso authorize=%d", res.StatusCode)
	}
	loc, _ = url.Parse(res.Header.Get("Location"))
	code2 := loc.Query().Get("code")
	form2.Set("code", code2)
	form2.Set("code_verifier", verifier)
	form2.Set("grant_type", "authorization_code")
	form2.Set("client_id", clientID)
	form2.Set("client_secret", clientSecret)
	res, err = http.PostForm(e.ts.URL+"/identity/acme/v1/token", form2)
	if err != nil {
		t.Fatal(err)
	}
	var tokens2 map[string]any
	_ = json.NewDecoder(res.Body).Decode(&tokens2)
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("scope token=%d %v", res.StatusCode, tokens2)
	}
	req, _ = http.NewRequest("GET", e.ts.URL+"/api/v1/platform/services", nil)
	req.Header.Set("Authorization", "Bearer "+tokens2["access_token"].(string))
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("token without API scope should be forbidden, got %d", res.StatusCode)
	}

	// Rotating the application secret invalidates the previous secret.
	st, rotated, _ := e.do("POST", "/api/v1/tenants/acme/applications/"+clientID+"/secret", e.ownerToken, nil, nil)
	if st != 200 || rotated["clientSecret"] == nil || rotated["clientSecret"] == clientSecret {
		t.Fatalf("rotate secret=%d %v", st, rotated)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/applications/"+clientID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete application=%d", st)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/applications/minicloud-portal", e.ownerToken, nil, nil); st != 409 {
		t.Fatalf("delete system portal app=%d", st)
	}
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, list := range v {
		out[k] = append([]string{}, list...)
	}
	return out
}
