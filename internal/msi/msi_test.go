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
	tampered := token[:len(token)-2] + "aa"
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
