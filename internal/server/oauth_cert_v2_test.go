package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	msipkg "github.com/philipota/minicloud/internal/msi"
)

func TestOAuthV2DiscoveryAndClientCertificateAssertion(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	// v2.0 authority discovery alias.
	res, err := http.Get(e.ts.URL + "/identity/acme/v2.0/.well-known/openid-configuration")
	if err != nil {
		t.Fatal(err)
	}
	var disc map[string]any
	_ = json.NewDecoder(res.Body).Decode(&disc)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.HasSuffix(disc["issuer"].(string), "/identity/"+e.ten.UID+"/v2.0") || !strings.Contains(disc["token_endpoint"].(string), "/v2.0/token") {
		t.Fatalf("v2 discovery=%d %v", res.StatusCode, disc)
	}
	if !strings.Contains(mustJSON(disc["token_endpoint_auth_methods_supported"]), "private_key_jwt") {
		t.Fatalf("private_key_jwt not advertised: %v", disc)
	}
	// Generate an application certificate and register it on a confidential app.
	certDir := t.TempDir()
	m, err := e.srv.pki.LeafPath("client-test")
	if err != nil {
		t.Fatal(err)
	}
	_ = certDir
	issued, err := e.srv.pki.IssueClientCertificate("oauth-app", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = m
	// IssueClientCertificate returns a certificate signed by the internal CA;
	// write a temporary PEM only to build the assertion in this test.
	certFile := filepath.Join(t.TempDir(), "cert.pem")
	keyFile := filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(certFile, issued.CertificatePEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, issued.PrivateKeyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Cert App", "public": false, "redirectUris": []string{"https://app.example.test/cb"},
		"clientCertificate": string(issued.CertificatePEM),
	}, nil)
	if st != 201 {
		t.Fatalf("create cert app=%d %v", st, created)
	}
	if _, hasSecret := created["clientSecret"]; hasSecret {
		t.Fatalf("certificate app should not get a client secret: %v", created)
	}
	app := created["application"].(map[string]any)
	clientID := app["clientId"].(string)
	tokenURL := e.ts.URL + "/identity/" + e.ten.UID + "/v2.0/token"
	assertion, err := msipkg.BuildAssertion(clientID, tokenURL, issued.FullChainPEM, issued.PrivateKeyPEM, time.Now().UTC(), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// Obtain an authorization code directly from the embedded IdP for the owner principal.
	_, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	owner, err := e.st.GetPrincipal(t.Context(), me["uid"].(string))
	if err != nil {
		t.Fatal(err)
	}
	redirectURI := "https://app.example.test/cb"
	verifier := "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-._~"
	code, err := e.srv.idp.IssueCode(e.ten.UID, e.ten.Name, clientID, redirectURI, auth.PKCEChallenge(verifier), auth.Principal{UID: owner.UID, TenantUID: owner.TenantUID, Kind: owner.Kind, Subject: owner.Subject, Email: owner.Email, Name: owner.Name, Groups: owner.Groups, SecurityStamp: owner.SecurityStamp}, "n", "openid api://minicloud/all", false, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI},
		"client_id": {clientID}, "code_verifier": {verifier},
		"client_assertion_type": {msipkg.ClientAssertionType}, "client_assertion": {assertion},
	}
	resp, err := http.PostForm(tokenURL, form)
	if err != nil {
		t.Fatal(err)
	}
	var tok map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&tok)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || tok["access_token"] == nil || tok["id_token"] == nil {
		t.Fatalf("cert assertion token=%d %v", resp.StatusCode, tok)
	}
	// A tampered assertion is rejected.
	form.Set("client_assertion", assertion[:len(assertion)-3]+"abc")
	// issue a fresh code because codes are single-use
	code2, _ := e.srv.idp.IssueCode(e.ten.UID, e.ten.Name, clientID, redirectURI, auth.PKCEChallenge(verifier), auth.Principal{UID: owner.UID, TenantUID: owner.TenantUID, Kind: owner.Kind, Subject: owner.Subject, Email: owner.Email, Name: owner.Name, Groups: owner.Groups, SecurityStamp: owner.SecurityStamp}, "n", "openid", false, time.Minute)
	form.Set("code", code2)
	resp, err = http.PostForm(tokenURL, form)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("bad assertion status=%d", resp.StatusCode)
	}
}
