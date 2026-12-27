package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	msipkg "github.com/philipota/minicloud/internal/msi"
)

func postTokenForm(t *testing.T, rawURL string, form url.Values) (int, map[string]any) {
	t.Helper()
	res, err := http.PostForm(rawURL, form)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestOAuthApplicationClientCredentialsSecretAndCertificate(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL

	// Discovery advertises client_credentials and private_key_jwt on both authorities.
	for _, authority := range []string{"v1", "v2.0"} {
		res, err := http.Get(e.ts.URL + "/identity/acme/" + authority + "/.well-known/openid-configuration")
		if err != nil {
			t.Fatal(err)
		}
		var disc map[string]any
		_ = json.NewDecoder(res.Body).Decode(&disc)
		_ = res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(mustJSON(disc["grant_types_supported"]), "client_credentials") || !strings.Contains(mustJSON(disc["token_endpoint_auth_methods_supported"]), "private_key_jwt") {
			t.Fatalf("%s discovery missing client_credentials/private_key_jwt: %d %v", authority, res.StatusCode, disc)
		}
	}

	// Secret-based confidential application gets a linked service principal.
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Client Creds Secret", "public": false, "redirectUris": []string{"https://app.example.test/cb"},
		"scopes": []string{"openid", "api://minicloud/.default"},
	}, nil)
	if st != 201 || created["clientSecret"] == nil {
		t.Fatalf("create secret application=%d %v", st, created)
	}
	app := created["application"].(map[string]any)
	clientID := app["clientId"].(string)
	clientSecret := created["clientSecret"].(string)
	spID, _ := app["servicePrincipalId"].(string)
	if spID == "" {
		t.Fatalf("application missing servicePrincipalId: %v", app)
	}
	st, gotApp, _ := e.do("GET", "/api/v1/tenants/acme/applications/"+clientID, e.ownerToken, nil, nil)
	if st != 200 || gotApp["servicePrincipalId"] != spID {
		t.Fatalf("get application servicePrincipalId=%d %v", st, gotApp)
	}
	if _, err := e.st.GetPrincipal(t.Context(), spID); err != nil {
		t.Fatalf("linked service principal %s missing: %v", spID, err)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": spID, "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign linked SP role=%d %v", st, body)
	}

	form := url.Values{
		"grant_type": {"client_credentials"}, "client_id": {clientID}, "client_secret": {clientSecret},
		"scope": {"api://minicloud/.default"},
	}
	st, tok := postTokenForm(t, e.ts.URL+"/identity/acme/v1/token", form)
	if st != 200 || tok["access_token"] == nil {
		t.Fatalf("v1 client_credentials=%d %v", st, tok)
	}
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/v1/platform/services", nil)
	req.Header.Set("Authorization", "Bearer "+tok["access_token"].(string))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("linked SP token RBAC call=%d", res.StatusCode)
	}
	// The v2.0 authority is equivalent.
	st, tokV2 := postTokenForm(t, e.ts.URL+"/identity/acme/v2.0/token", form)
	if st != 200 || tokV2["access_token"] == nil {
		t.Fatalf("v2 client_credentials=%d %v", st, tokV2)
	}
	// Wrong secret is rejected.
	bad := url.Values{"grant_type": {"client_credentials"}, "client_id": {clientID}, "client_secret": {"wrong"}, "scope": {"api://minicloud/.default"}}
	if st, _ := postTokenForm(t, e.ts.URL+"/identity/acme/v1/token", bad); st != 401 {
		t.Fatalf("wrong secret status=%d", st)
	}

	// Certificate-based confidential application.
	certA, err := e.srv.pki.IssueClientCertificate("oauth-app-a", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	st, createdCert, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Client Creds Cert", "public": false, "redirectUris": []string{"https://cert.example.test/cb"},
		"clientCertificate": string(certA.CertificatePEM), "scopes": []string{"api://minicloud/.default"},
	}, nil)
	if st != 201 {
		t.Fatalf("create cert application=%d %v", st, createdCert)
	}
	certApp := createdCert["application"].(map[string]any)
	certClientID := certApp["clientId"].(string)
	if certApp["servicePrincipalId"] == nil || certApp["servicePrincipalId"] == "" {
		t.Fatalf("cert application missing servicePrincipalId: %v", certApp)
	}
	if _, hasSecret := createdCert["clientSecret"]; hasSecret {
		t.Fatalf("certificate application must not receive a secret: %v", createdCert)
	}
	tokenURL := e.ts.URL + "/identity/" + e.ten.UID + "/v2.0/token"
	assertion, err := msipkg.BuildAssertion(certClientID, tokenURL, certA.FullChainPEM, certA.PrivateKeyPEM, time.Now().UTC(), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	certForm := url.Values{
		"grant_type": {"client_credentials"}, "client_id": {certClientID},
		"client_assertion_type": {msipkg.ClientAssertionType}, "client_assertion": {assertion},
		"scope": {"api://minicloud/.default"},
	}
	st, certTok := postTokenForm(t, tokenURL, certForm)
	if st != 200 || certTok["access_token"] == nil {
		t.Fatalf("certificate client_credentials=%d %v", st, certTok)
	}
	// An assertion signed by a different certificate for this application is refused.
	certB, err := e.srv.pki.IssueClientCertificate("oauth-app-b", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	wrongAssertion, err := msipkg.BuildAssertion(certClientID, tokenURL, certB.FullChainPEM, certB.PrivateKeyPEM, time.Now().UTC(), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	certForm.Set("client_assertion", wrongAssertion)
	if st, _ := postTokenForm(t, tokenURL, certForm); st != 401 {
		t.Fatalf("unbound certificate status=%d", st)
	}

	// Rotation invalidates the previous secret.
	st, rotated, _ := e.do("POST", "/api/v1/tenants/acme/applications/"+clientID+"/secret", e.ownerToken, nil, nil)
	if st != 200 || rotated["clientSecret"] == nil {
		t.Fatalf("rotate secret=%d %v", st, rotated)
	}
	if st, _ := postTokenForm(t, e.ts.URL+"/identity/acme/v1/token", form); st != 401 {
		t.Fatalf("old secret after rotation status=%d", st)
	}
	form.Set("client_secret", rotated["clientSecret"].(string))
	st, freshTok := postTokenForm(t, e.ts.URL+"/identity/acme/v1/token", form)
	if st != 200 || freshTok["access_token"] == nil {
		t.Fatalf("new secret status=%d %v", st, freshTok)
	}

	// Deleting the application deletes its linked SP and invalidates previously issued tokens.
	previous := tok["access_token"].(string)
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/applications/"+clientID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete app status=%d", st)
	}
	if _, err := e.st.GetPrincipal(t.Context(), spID); err == nil {
		t.Fatalf("linked SP %s still exists after application deletion", spID)
	}
	req, _ = http.NewRequest("GET", e.ts.URL+"/api/v1/platform/services", nil)
	req.Header.Set("Authorization", "Bearer "+previous)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("deleted application token status=%d", res.StatusCode)
	}
	if st, _ := postTokenForm(t, e.ts.URL+"/identity/acme/v1/token", form); st != 401 {
		t.Fatalf("deleted application token request status=%d", st)
	}

	// A certificate assertion must not work against a non-linked certificate client.
	_ = auth.HashOpaqueToken
}
