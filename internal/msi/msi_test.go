package msi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/pki"
)

func testIdentityCert(t *testing.T, stateDir, clientID string) (certDir string, bundle []byte, issued pki.IssuedCertificate) {
	t.Helper()
	m, err := pki.NewManager(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	iss, err := m.IssueClientCertificate(clientID, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveLeaf(LeafName("r1"), iss); err != nil {
		t.Fatal(err)
	}
	dir, err := m.LeafPath(LeafName("r1"))
	if err != nil {
		t.Fatal(err)
	}
	bundle, err = m.TrustBundlePEM()
	if err != nil {
		t.Fatal(err)
	}
	return dir, bundle, iss
}

func TestBuildAndVerifyAssertion(t *testing.T) {
	dir, bundle, issued := testIdentityCert(t, t.TempDir(), "client-1")
	now := time.Now().UTC()
	aud := "https://cloud.example/identity/acme/v1/token"
	token, err := BuildAssertion("client-1", aud, issued.FullChainPEM, issued.PrivateKeyPEM, now, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	v, err := VerifyAssertion(token, bundle, "client-1", aud, now)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := pki.ParseCertificate(issued.CertificatePEM)
	if err != nil {
		t.Fatal(err)
	}
	if pki.KeyFingerprint(v.Certificate) != pki.KeyFingerprint(parsed) {
		t.Fatal("fingerprint mismatch")
	}
	if _, err := VerifyAssertion(token, bundle, "other-client", aud, now); err == nil {
		t.Fatal("wrong client accepted")
	}
	if _, err := VerifyAssertion(token, bundle, "client-1", aud+"/other", now); err == nil {
		t.Fatal("wrong audience accepted")
	}
	if _, err := VerifyAssertion(token, bundle, "client-1", aud, now.Add(6*time.Minute)); err == nil {
		t.Fatal("expired assertion accepted")
	}
	dot := strings.LastIndex(token, ".")
	tamperedBytes := []byte(token)
	if tamperedBytes[dot+1] == 'A' {
		tamperedBytes[dot+1] = 'B'
	} else {
		tamperedBytes[dot+1] = 'A'
	}
	tampered := string(tamperedBytes)
	if _, err := VerifyAssertion(tampered, bundle, "client-1", aud, now); err == nil {
		t.Fatal("tampered signature accepted")
	}
	// Certificate from another CA must not verify against this trust bundle.
	_, otherBundle, otherIssued := testIdentityCert(t, t.TempDir(), "client-1")
	_ = otherBundle
	otherToken, err := BuildAssertion("client-1", aud, otherIssued.FullChainPEM, otherIssued.PrivateKeyPEM, now, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyAssertion(otherToken, bundle, "client-1", aud, now); err == nil {
		t.Fatal("foreign CA assertion accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "key.pem")); err != nil {
		t.Fatal(err)
	}
}

func TestAgentConfigFromEnvReadsIdentityHeader(t *testing.T) {
	t.Setenv("MINICLOUD_MSI_IDENTITY_HEADER", SidecarIdentityHeader)
	cfg := AgentConfigFromEnv()
	if cfg.IdentityHeader != SidecarIdentityHeader {
		t.Fatalf("IdentityHeader=%q want %q", cfg.IdentityHeader, SidecarIdentityHeader)
	}
}

func TestAgentExchangesAssertionAndServesIMDS(t *testing.T) {
	stateDir := t.TempDir()
	dir, bundle, _ := testIdentityCert(t, stateDir, "client-1")
	var exchanges atomic.Int32
	var tokenSrv *httptest.Server
	tokenSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/identity/acme/v1/token" {
			t.Errorf("unexpected token request %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "client-1" {
			t.Errorf("bad grant form=%v", r.Form)
		}
		if r.Form.Get("client_assertion_type") != ClientAssertionType {
			t.Errorf("bad assertion type=%q", r.Form.Get("client_assertion_type"))
		}
		if _, err := VerifyAssertion(r.Form.Get("client_assertion"), bundle, "client-1", tokenSrv.URL+"/identity/acme/v1/token", time.Now().UTC()); err != nil {
			t.Errorf("assertion verify: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "jwt-token", "token_type": "Bearer", "expires_in": 900,
			"expires_on": time.Now().Add(15 * time.Minute).Unix(), "not_before": time.Now().Unix(),
			"resource": r.Form.Get("resource"), "client_id": "client-1",
		})
	}))
	defer tokenSrv.Close()
	config := map[string]string{
		"tokenUrl": tokenSrv.URL + "/identity/acme/v1/token", "clientId": "client-1",
		"objectId": "principal-1", "resourceId": "resource-1",
	}
	raw, _ := json.Marshal(config)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	agent := NewAgent(AgentConfig{
		TokenURL:   "http://unused.invalid", // config.json overrides it
		ConfigFile: filepath.Join(dir, "config.json"), CertFile: filepath.Join(dir, "cert.pem"),
		KeyFile: filepath.Join(dir, "key.pem"), FullChainFile: filepath.Join(dir, "fullchain.pem"),
		CAFile: filepath.Join(dir, "ca.crt"),
	})
	ts := httptest.NewServer(agent.Handler())
	defer ts.Close()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, ts.URL+"/metadata/identity/oauth2/token?resource=api://minicloud/all", nil)
	req.Header.Set("Metadata", "true")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var body map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body["access_token"] != "jwt-token" || body["expires_in"] == "" || body["expires_on"] == "" || body["resource"] != "api://minicloud/all" || body["client_id"] != "client-1" {
		t.Fatalf("body=%v", body)
	}
	// Cached on second call.
	req2, _ := http.NewRequest(http.MethodGet, ts.URL+"/metadata/identity/oauth2/token?resource=api://minicloud/all", nil)
	req2.Header.Set("Metadata", "true")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil || resp2.StatusCode != 200 {
		t.Fatalf("second response err=%v resp=%v", err, resp2)
	}
	_ = resp2.Body.Close()
	if exchanges.Load() != 1 {
		t.Fatalf("token endpoint called %d times", exchanges.Load())
	}
	// Removing config stops serving identity immediately even before cache expiry.
	if err := os.Remove(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	req3, _ := http.NewRequest(http.MethodGet, ts.URL+"/metadata/identity/oauth2/token?resource=api://minicloud/all", nil)
	req3.Header.Set("Metadata", "true")
	resp3, err := http.DefaultClient.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != 503 {
		t.Fatalf("status after config removal=%d", resp3.StatusCode)
	}
	_ = url.Values{}
}

func TestAgentRejectsBadSelectorsWithoutCallingControlPlane(t *testing.T) {
	stateDir := t.TempDir()
	dir, _, _ := testIdentityCert(t, stateDir, "client-1")
	raw, _ := json.Marshal(map[string]string{"tokenUrl": "https://127.0.0.1:1/token", "clientId": "client-1", "objectId": "obj-1", "resourceId": "res-1"})
	_ = os.WriteFile(filepath.Join(dir, "config.json"), raw, 0o644)
	agent := NewAgent(AgentConfig{ConfigFile: filepath.Join(dir, "config.json"), CertFile: filepath.Join(dir, "cert.pem"), KeyFile: filepath.Join(dir, "key.pem"), FullChainFile: filepath.Join(dir, "fullchain.pem"), CAFile: filepath.Join(dir, "ca.crt")})
	ts := httptest.NewServer(agent.Handler())
	defer ts.Close()
	cases := []struct {
		target string
		header map[string]string
		status int
	}{
		{"/metadata/identity/oauth2/token?resource=x", nil, 400},
		{"/metadata/identity/oauth2/token", map[string]string{"Metadata": "true"}, 400},
		{"/metadata/identity/oauth2/token?resource=x&client_id=wrong", map[string]string{"Metadata": "true"}, 400},
		{"/metadata/identity/oauth2/token?resource=x&object_id=wrong", map[string]string{"Metadata": "true"}, 400},
		{"/metadata/identity/oauth2/token?resource=x&client_id=c&object_id=o", map[string]string{"Metadata": "true"}, 400},
		{"/metadata/identity/oauth2/token?resource=x&client_id=c&mi_res_id=r", map[string]string{"Metadata": "true"}, 400},
	}
	for _, tc := range cases {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+tc.target, nil)
		for k, v := range tc.header {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Fatalf("%s status=%d want %d", tc.target, resp.StatusCode, tc.status)
		}
	}
}

func TestCertDirSafePath(t *testing.T) {
	if _, err := CertDir("", "r1"); err == nil {
		t.Fatal("empty state dir accepted")
	}
	if _, err := CertDir("/state", "../escape"); err == nil {
		t.Fatal("path traversal uid accepted")
	}
	dir, err := EnsureCertDir(t.TempDir(), "r1")
	if err != nil || !strings.HasPrefix(dir, "/") {
		t.Fatalf("dir=%q err=%v", dir, err)
	}
}

func TestAgentCloudIdentityCompatibilityPOSTAndSelectors(t *testing.T) {
	stateDir := t.TempDir()
	dir, _, _ := testIdentityCert(t, stateDir, "client-1")
	var exchanges atomic.Int32
	var tokenSrv *httptest.Server
	tokenSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		_ = r.ParseForm()
		resource := r.Form.Get("resource")
		if resource == "" {
			resource = "api://minicloud/all"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "token-" + r.Form.Get("client_id"), "token_type": "Bearer", "expires_in": 300,
			"expires_on": time.Now().Add(5 * time.Minute).Unix(), "not_before": time.Now().Unix(),
			"resource": resource, "client_id": r.Form.Get("client_id"),
		})
	}))
	defer tokenSrv.Close()
	_ = os.WriteFile(filepath.Join(dir, "config.json"), mustJSON(t, map[string]any{
		"tokenUrl": tokenSrv.URL + "/identity/acme/v1/token",
		"identities": []map[string]string{
			{"type": "SystemAssigned", "clientId": "client-1", "objectId": "obj-1", "resourceId": "res-1"},
			{"type": "UserAssigned", "clientId": "client-2", "objectId": "obj-2", "resourceId": "res-2"},
			{"type": "UserAssigned", "clientId": "client-3", "objectId": "obj-3", "resourceId": "res-3"},
		},
	}), 0o644)
	agent := NewAgent(AgentConfig{
		ConfigFile:     filepath.Join(dir, "config.json"),
		IdentityHeader: "secret-header-value",
		TokenURL:       tokenSrv.URL + "/identity/acme/v1/token",
		CertFile:       filepath.Join(dir, "cert.pem"),
		KeyFile:        filepath.Join(dir, "key.pem"),
		FullChainFile:  filepath.Join(dir, "fullchain.pem"),
		CAFile:         filepath.Join(dir, "ca.crt"),
	})
	ts := httptest.NewServer(agent.Handler())
	defer ts.Close()
	getToken := func(t *testing.T, target string, headers map[string]string) map[string]string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, ts.URL+target, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return body
	}
	// No selector returns the system-assigned identity when both system and
	// user-assigned identities are attached, as on Azure.
	if body := getToken(t, "/metadata/identity/oauth2/token?resource=api://minicloud/all", map[string]string{"Metadata": "true"}); body["access_token"] != "token-client-1" {
		t.Fatalf("default system identity=%v", body)
	}
	// POST App Service/cloud-identity style request with api-version and scope.
	form := url.Values{"api-version": {"2019-08-01"}, "scope": {"api://minicloud/.default"}, "client_id": {"client-2"}}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/msi/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-IDENTITY-HEADER", "secret-header-value")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != 200 || body["access_token"] != "token-client-2" || body["resource"] != "api://minicloud" {
		t.Fatalf("POST status=%d body=%v", resp.StatusCode, body)
	}
	// Wrong selector is rejected without calling the control plane.
	before := exchanges.Load()
	reqWrong, _ := http.NewRequest(http.MethodGet, ts.URL+"/msi/token?resource=api://minicloud/all&client_id=client-9", nil)
	reqWrong.Header.Set("X-IDENTITY-HEADER", "secret-header-value")
	respWrong, err := http.DefaultClient.Do(reqWrong)
	if err != nil {
		t.Fatal(err)
	}
	_ = respWrong.Body.Close()
	if respWrong.StatusCode != 400 || exchanges.Load() != before {
		t.Fatalf("wrong selector status=%d exchanges=%d", respWrong.StatusCode, exchanges.Load()-before)
	}
	// Invalid identity header is rejected for the App Service endpoint.
	req2, _ := http.NewRequest(http.MethodGet, ts.URL+"/msi/token?resource=api://minicloud/all", nil)
	req2.Header.Set("X-IDENTITY-HEADER", "wrong")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != 401 {
		t.Fatalf("bad identity header status=%d", resp2.StatusCode)
	}
	// App Service / MSAL clients use mi_res_id for a user-assigned resource ID.
	reqMI, _ := http.NewRequest(http.MethodGet, ts.URL+"/msi/token?api-version=2019-08-01&resource=api://minicloud/all&mi_res_id=res-2", nil)
	reqMI.Header.Set("X-IDENTITY-HEADER", "secret-header-value")
	respMI, err := http.DefaultClient.Do(reqMI)
	if err != nil {
		t.Fatal(err)
	}
	defer respMI.Body.Close()
	var bodyMI map[string]string
	_ = json.NewDecoder(respMI.Body).Decode(&bodyMI)
	if respMI.StatusCode != 200 || bodyMI["access_token"] != "token-client-2" {
		t.Fatalf("mi_res_id App Service status=%d body=%v", respMI.StatusCode, bodyMI)
	}
	// Machine Learning / MSAL source uses clientid and the secret header.
	reqML, _ := http.NewRequest(http.MethodGet, ts.URL+"/msi/token?api-version=2017-09-01&resource=api://minicloud/all&clientid=client-1", nil)
	reqML.Header.Set("X-IDENTITY-HEADER", "secret-header-value")
	respML, err := http.DefaultClient.Do(reqML)
	if err != nil {
		t.Fatal(err)
	}
	defer respML.Body.Close()
	var bodyML map[string]string
	_ = json.NewDecoder(respML.Body).Decode(&bodyML)
	if respML.StatusCode != 200 || bodyML["access_token"] != "token-client-1" {
		t.Fatalf("clientid Machine Learning status=%d body=%v", respML.StatusCode, bodyML)
	}
	// IMDS endpoint requires Metadata: true and supports object_id/msi_res_id selectors.
	if body := getToken(t, "/metadata/identity/oauth2/token?api-version=2019-08-01&resource=api://minicloud/all&object_id=obj-3", map[string]string{"Metadata": "true"}); body["access_token"] != "token-client-3" {
		t.Fatalf("object_id selector body=%v", body)
	}
	if body := getToken(t, "/metadata/identity/oauth2/token?resource=x&msi_res_id=missing", map[string]string{"Metadata": "true"}); body["error"] == "" {
		t.Fatalf("missing identity accepted: %v", body)
	}
	// POST is also accepted on the IMDS path (some clients use POST).
	req5, _ := http.NewRequest(http.MethodPost, ts.URL+"/metadata/identity/oauth2/token?api-version=2019-08-01&resource=api://minicloud/all&client_id=client-2", strings.NewReader(""))
	req5.Header.Set("Metadata", "true")
	resp5, err := http.DefaultClient.Do(req5)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp5.Body.Close()
	if resp5.StatusCode != 200 {
		t.Fatalf("IMDS POST status=%d", resp5.StatusCode)
	}
	if exchanges.Load() == 0 {
		t.Fatal("token endpoint was never called")
	}
}

func TestAgentDefaultsToSoleUserAssignedIdentityWithoutSystem(t *testing.T) {
	stateDir := t.TempDir()
	dir, _, _ := testIdentityCert(t, stateDir, "client-1")
	var tokenSrv *httptest.Server
	tokenSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "token-" + r.Form.Get("client_id"), "token_type": "Bearer", "expires_in": 300,
			"expires_on": time.Now().Add(5 * time.Minute).Unix(), "not_before": time.Now().Unix(),
			"resource": r.Form.Get("resource"), "client_id": r.Form.Get("client_id"),
		})
	}))
	defer tokenSrv.Close()
	_ = os.WriteFile(filepath.Join(dir, "config.json"), mustJSON(t, map[string]any{
		"tokenUrl": tokenSrv.URL + "/identity/acme/v1/token",
		"identities": []map[string]string{
			{"type": "UserAssigned", "clientId": "client-1", "objectId": "obj-1", "resourceId": "res-1"},
		},
	}), 0o644)
	agent := NewAgent(AgentConfig{
		ConfigFile: filepath.Join(dir, "config.json"), CertFile: filepath.Join(dir, "cert.pem"),
		KeyFile: filepath.Join(dir, "key.pem"), FullChainFile: filepath.Join(dir, "fullchain.pem"),
		CAFile: filepath.Join(dir, "ca.crt"),
	})
	ts := httptest.NewServer(agent.Handler())
	defer ts.Close()
	// Azure default identity rule: no system identity + exactly one
	// user-assigned identity => requests without selector use that UAI.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/metadata/identity/oauth2/token?resource=api://minicloud/all", nil)
	req.Header.Set("Metadata", "true")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != http.StatusOK || body["access_token"] != "token-client-1" || body["client_id"] != "client-1" {
		t.Fatalf("sole UAI default status=%d body=%v", resp.StatusCode, body)
	}
}

func TestAgentRequiresSelectorForMultipleUserAssigned(t *testing.T) {
	stateDir := t.TempDir()
	dir, _, _ := testIdentityCert(t, stateDir, "client-1")
	_ = os.WriteFile(filepath.Join(dir, "config.json"), mustJSON(t, map[string]any{
		"tokenUrl": "https://127.0.0.1:1/identity/acme/v1/token",
		"identities": []map[string]string{
			{"type": "UserAssigned", "clientId": "client-1", "objectId": "obj-1", "resourceId": "res-1"},
			{"type": "UserAssigned", "clientId": "client-2", "objectId": "obj-2", "resourceId": "res-2"},
		},
	}), 0o644)
	agent := NewAgent(AgentConfig{
		ConfigFile: filepath.Join(dir, "config.json"), CertFile: filepath.Join(dir, "cert.pem"),
		KeyFile: filepath.Join(dir, "key.pem"), FullChainFile: filepath.Join(dir, "fullchain.pem"), CAFile: filepath.Join(dir, "ca.crt"),
	})
	ts := httptest.NewServer(agent.Handler())
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/metadata/identity/oauth2/token?resource=api://minicloud/all", nil)
	req.Header.Set("Metadata", "true")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body["error_description"], "Multiple user assigned identities") {
		t.Fatalf("ambiguous selector status=%d body=%v want 400", resp.StatusCode, body)
	}
}

func TestAgentCacheInvalidatesOnCertificateRotation(t *testing.T) {
	stateDir := t.TempDir()
	dir, bundle, issued := testIdentityCert(t, stateDir, "client-1")
	var exchanges atomic.Int32
	var tokenSrv *httptest.Server
	tokenSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		_ = r.ParseForm()
		if _, err := VerifyAssertion(r.Form.Get("client_assertion"), bundle, "client-1", tokenSrv.URL+"/identity/acme/v1/token", time.Now().UTC()); err != nil {
			t.Errorf("assertion invalid on exchange %d: %v", exchanges.Load(), err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "token", "token_type": "Bearer", "expires_in": 900,
			"expires_on": time.Now().Add(15 * time.Minute).Unix(), "not_before": time.Now().Unix(),
			"resource": "api://minicloud/all", "client_id": "client-1",
		})
	}))
	defer tokenSrv.Close()
	_ = os.WriteFile(filepath.Join(dir, "config.json"), mustJSON(t, map[string]string{
		"tokenUrl": tokenSrv.URL + "/identity/acme/v1/token", "clientId": "client-1",
	}), 0o644)
	agent := NewAgent(AgentConfig{
		ConfigFile: filepath.Join(dir, "config.json"), CertFile: filepath.Join(dir, "cert.pem"),
		KeyFile: filepath.Join(dir, "key.pem"), FullChainFile: filepath.Join(dir, "fullchain.pem"),
		CAFile: filepath.Join(dir, "ca.crt"),
	})
	ts := httptest.NewServer(agent.Handler())
	defer ts.Close()
	fetch := func() {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/metadata/identity/oauth2/token?resource=api://minicloud/all", nil)
		req.Header.Set("Metadata", "true")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("status=%d", resp.StatusCode)
		}
	}
	fetch()
	if exchanges.Load() != 1 {
		t.Fatalf("first exchange count=%d", exchanges.Load())
	}
	// Rotate the certificate files in place; the next request must not reuse the old cache entry.
	rotated, err := pki.NewManager(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	newIssued, err := rotated.IssueClientCertificate("client-1", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if string(newIssued.CertificatePEM) == string(issued.CertificatePEM) {
		t.Fatal("rotation did not issue a new certificate")
	}
	_ = os.WriteFile(filepath.Join(dir, "fullchain.pem"), newIssued.FullChainPEM, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "cert.pem"), newIssued.CertificatePEM, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "key.pem"), newIssued.PrivateKeyPEM, 0o600)
	fetch()
	if exchanges.Load() != 2 {
		t.Fatalf("rotation should trigger a new exchange, count=%d", exchanges.Load())
	}
}

func sidecarBundleConfigForTest(t *testing.T, dir, tokenURL string) map[string]any {
	t.Helper()
	// Ensure placeholder certificate names referenced by config.json exist.
	return map[string]any{"identities": []map[string]string{{"clientId": "client-1"}, {"clientId": "client-2"}}}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
