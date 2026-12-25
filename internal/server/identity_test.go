package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	msipkg "github.com/philipota/minicloud/internal/msi"
)

func postFormAuthed(t *testing.T, target, bearer string, values url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, target, strings.NewReader(values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func msiSidecarRequest(t *testing.T, baseURL, target string, headers map[string]string) (int, map[string]string, http.Header) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest(http.MethodGet, baseURL+target, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("msi request %s: %v", target, err)
	}
	defer resp.Body.Close()
	var body map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body == nil {
		body = map[string]string{}
	}
	return resp.StatusCode, body, resp.Header
}

func newMSISidecar(t *testing.T, e *testEnv, resourceUID string) *httptest.Server {
	t.Helper()
	certDir, err := msipkg.CertDir(e.srv.cfg.StateDir, resourceUID)
	if err != nil {
		t.Fatal(err)
	}
	agent := msipkg.NewAgent(msipkg.AgentConfig{
		TokenURL:       e.ts.URL + "/identity/acme/v1/token",
		IdentityHeader: msipkg.SidecarIdentityHeader,
		ConfigFile:     filepath.Join(certDir, "config.json"),
		CertFile:       filepath.Join(certDir, "cert.pem"),
		KeyFile:        filepath.Join(certDir, "key.pem"),
		FullChainFile:  filepath.Join(certDir, "fullchain.pem"),
		CAFile:         filepath.Join(certDir, "ca.crt"),
	})
	ts := httptest.NewServer(agent.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func TestManagedSystemIdentityLifecycleAndSidecarToken(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
	if st != 202 {
		t.Fatalf("resource=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/operations/"+body["operation"].(map[string]any)["uid"].(string)+"/run", e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("run=%d %v", st, body)
	}
	if st, _, _ := e.do("GET", base+"/identity", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("identity before enable=%d", st)
	}
	st, id, _ := e.do("PUT", base+"/identity", e.ownerToken, nil, nil)
	if st != 201 || id["principalId"] == "" || id["clientId"] == "" || id["tenantId"] != e.ten.UID {
		t.Fatalf("enable=%d %v", st, id)
	}
	if _, exposed := id["identityKey"]; exposed {
		t.Fatalf("enable must not return a long-lived identity key: %v", id)
	}
	if id["tokenEndpoint"] != msipkg.SidecarAuthorityURL {
		t.Fatalf("token endpoint=%v", id["tokenEndpoint"])
	}
	resourceUID := id["resourceUid"].(string)
	certDir, err := msipkg.CertDir(e.srv.cfg.StateDir, resourceUID)
	if err != nil {
		t.Fatal(err)
	}
	clientID := id["clientId"].(string)
	if fi, err := os.Stat(filepath.Join(certDir, clientID+"-key.pem")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("identity key mode=%v err=%v", fi, err)
	}
	configRaw, err := os.ReadFile(filepath.Join(certDir, "config.json"))
	if err != nil || !strings.Contains(string(configRaw), `"clientId"`) || !strings.Contains(string(configRaw), `"tokenUrl"`) || !strings.Contains(string(configRaw), clientID+"-fullchain.pem") {
		t.Fatalf("sidecar config=%s err=%v", configRaw, err)
	}
	st, got, _ := e.do("GET", base+"/identity", e.ownerToken, nil, nil)
	if st != 200 || got["identityKey"] != nil || got["principalId"] != id["principalId"] || got["tokenEndpoint"] != msipkg.SidecarAuthorityURL {
		t.Fatalf("get=%d %v", st, got)
	}

	// The external bootstrap-key token endpoint is gone.
	if st, _, _ := e.do("POST", "/api/v1/identity/token", "", map[string]string{"resourceUid": resourceUID, "key": "anything"}, nil); st != 404 && st != 405 {
		t.Fatalf("legacy identity token endpoint still available: %d", st)
	}
	sidecar := newMSISidecar(t, e, resourceUID)
	if st, _, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all", nil); st != 400 {
		t.Fatalf("missing metadata header=%d", st)
	}
	if st, _, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token", map[string]string{"Metadata": "true"}); st != 400 {
		t.Fatalf("missing resource=%d", st)
	}
	if st, _, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all&client_id=wrong", map[string]string{"Metadata": "true"}); st != 400 {
		t.Fatalf("wrong client_id=%d", st)
	}
	st, tok, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all&client_id="+id["clientId"].(string), map[string]string{"Metadata": "true"})
	if st != 200 || tok["access_token"] == "" || tok["token_type"] != "Bearer" {
		t.Fatalf("token=%d %v", st, tok)
	}
	for _, field := range []string{"access_token", "client_id", "expires_in", "expires_on", "ext_expires_in", "not_before", "resource", "token_type"} {
		if tok[field] == "" {
			t.Fatalf("MSI response missing string field %s: %v", field, tok)
		}
	}
	if tok["client_id"] != id["clientId"].(string) || tok["resource"] != "api://minicloud/all" {
		t.Fatalf("MSI response selectors/resource mismatch: %v", tok)
	}
	// Token is a signed RS256 JWT verifiable against the tenant JWKS.
	_, jwks, _ := e.do("GET", "/identity/acme/v1/jwks", "", nil, nil)
	keys := jwks["keys"].([]any)
	claims := verifyJWTWithJWKS(t, tok["access_token"], keys[0].(map[string]any))
	if claims["oid"] != id["principalId"] || claims["client_id"] != id["clientId"] || claims["aud"] != "api://minicloud/all" || claims["idtyp"] != "app" {
		t.Fatalf("MSI claims=%v", claims)
	}
	miToken := tok["access_token"]
	st, me, _ := e.do("GET", "/api/v1/me", miToken, nil, nil)
	if st != 200 || me["kind"] != "managed_identity" || me["uid"] != id["principalId"] {
		t.Fatalf("me=%d %v", st, me)
	}
	// MSI is a real RBAC principal: reader on tenant can read the resource.
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{"principalUid": id["principalId"].(string), "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID}, nil); st != 201 {
		t.Fatalf("role=%d %v", st, body)
	}
	if st, body, _ := e.do("GET", base, miToken, nil, nil); st != 200 {
		t.Fatalf("reader get=%d %v", st, body)
	}
	if st, _, _ := e.do("PUT", base, miToken, map[string]any{"spec": map[string]any{"storageGb": 20}, "plan": "small"}, nil); st != 403 {
		t.Fatalf("reader write=%d", st)
	}
	// MSI JWTs are registered in the token store: introspection is active and
	// revocation invalidates the token immediately for every MiniCloud API.
	introspect := func(token string) map[string]any {
		resp := postFormAuthed(t, e.ts.URL+"/identity/acme/v1/introspect", e.ownerToken, url.Values{"token": {token}})
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	if info := introspect(miToken); info["active"] != true {
		t.Fatalf("msi introspect active=%v", info)
	}
	revokeResp := postFormAuthed(t, e.ts.URL+"/identity/acme/v1/revoke", e.ownerToken, url.Values{"token": {miToken}})
	_ = revokeResp.Body.Close()
	if info := introspect(miToken); info["active"] != false {
		t.Fatalf("msi introspect after revoke=%v", info)
	}
	if st, _, _ := e.do("GET", "/api/v1/me", miToken, nil, nil); st != 401 {
		t.Fatalf("revoked MSI token status=%d", st)
	}
	if st, _, _ := e.do("DELETE", base+"/identity", e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete identity=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/me", miToken, nil, nil); st != 401 {
		t.Fatalf("token after delete=%d", st)
	}
	if st, _, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all", map[string]string{"Metadata": "true"}); st != 502 && st != 503 {
		t.Fatalf("sidecar after delete=%d", st)
	}
}
