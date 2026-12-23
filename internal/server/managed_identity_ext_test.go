package server

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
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

func signTestJWT(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	enc := base64.RawURLEncoding
	header, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid})
	payload, _ := json.Marshal(claims)
	signing := enc.EncodeToString(header) + "." + enc.EncodeToString(payload)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return signing + "." + enc.EncodeToString(sig)
}

func startTestOIDCProvider(t *testing.T) (*httptest.Server, *rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	kid := "test-key"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize",
				"token_endpoint": srv.URL + "/token", "jwks_uri": srv.URL + "/jwks",
				"response_types_supported": []string{"id_token"}, "subject_types_supported": []string{"public"},
				"id_token_signing_alg_values_supported": []string{"RS256"},
			})
		case "/jwks":
			n := base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes())
			e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes())
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{"kty": "RSA", "kid": kid, "use": "sig", "alg": "RS256", "n": n, "e": e}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, key, kid
}

func TestUserAssignedManagedIdentityAttachAndToken(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	// Create user-assigned identity.
	st, ua, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{"name": "worker"}, nil)
	if st != 201 || ua["clientId"] == "" || ua["principalId"] == "" || ua["type"] != "UserAssigned" {
		t.Fatalf("create uai=%d %v", st, ua)
	}
	if st, got, _ := e.do("GET", "/api/v1/tenants/acme/userAssignedIdentities/worker", e.ownerToken, nil, nil); st != 200 || got["clientId"] != ua["clientId"] {
		t.Fatalf("get uai=%d %v", st, got)
	}
	// Create a resource and attach the UAI alongside its system identity.
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	if st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil); st != 202 {
		t.Fatalf("resource=%d %v", st, body)
	}
	st, id, _ := e.do("PUT", base+"/identity", e.ownerToken, map[string]any{"userAssignedIdentities": []string{"worker"}}, nil)
	if st != 201 {
		t.Fatalf("enable=%d %v", st, id)
	}
	uas, _ := id["userAssignedIdentities"].([]any)
	if len(uas) != 1 || uas[0].(map[string]any)["clientId"] != ua["clientId"] {
		t.Fatalf("attached uas=%v", id)
	}
	if id["type"] != "SystemAssigned" {
		t.Fatalf("resource should keep its system identity alongside UAI: %v", id)
	}
	sidecar := newMSISidecar(t, e, id["resourceUid"].(string))
	// Without selector the system identity is returned; client_id selects the UAI.
	st, sysTok, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all", map[string]string{"Metadata": "true"})
	if st != 200 || sysTok["access_token"] == "" || sysTok["client_id"] != id["clientId"].(string) {
		t.Fatalf("system token with UAI attached=%d %v", st, sysTok)
	}
	st, tok, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all&client_id="+ua["clientId"].(string), map[string]string{"Metadata": "true"})
	if st != 200 || tok["access_token"] == "" || tok["client_id"] != ua["clientId"].(string) {
		t.Fatalf("uai token=%d %v", st, tok)
	}
	// The UAI principal can receive RBAC roles.
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{"principalUid": ua["principalId"].(string), "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID}, nil); st != 201 {
		t.Fatalf("role=%d %v", st, body)
	}
	if st, body, _ := e.do("GET", "/api/v1/catalog", tok["access_token"], nil, nil); st != 200 {
		t.Fatalf("uai catalog=%d %v", st, body)
	}
	// Delete UAI: bundle/leaf cleaned and token rejected.
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/userAssignedIdentities/worker", e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete uai=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/catalog", tok["access_token"], nil, nil); st != 401 {
		t.Fatalf("token after uai delete=%d", st)
	}
	certDir, _ := msipkg.CertDir(e.srv.cfg.StateDir, id["resourceUid"].(string))
	configRaw, _ := os.ReadFile(filepath.Join(certDir, "config.json"))
	if strings.Contains(string(configRaw), ua["clientId"].(string)) {
		t.Fatalf("deleted uai still in sidecar config: %s", configRaw)
	}
}

func TestFederatedIdentityCredentialTokenExchange(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	oidcSrv, key, kid := startTestOIDCProvider(t)
	st, ua, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{"name": "federated"}, nil)
	if st != 201 {
		t.Fatalf("uai=%d %v", st, ua)
	}
	credURL := "/api/v1/tenants/acme/userAssignedIdentities/federated/federatedIdentityCredentials"
	st, cred, _ := e.do("POST", credURL, e.ownerToken, map[string]any{"name": "ci", "issuer": oidcSrv.URL, "subject": "system:serviceaccount:ci:runner", "audiences": []string{"api://minicloud/all"}}, nil)
	if st != 201 || cred["name"] != "ci" {
		t.Fatalf("cred=%d %v", st, cred)
	}
	if st, list, _ := e.do("GET", credURL, e.ownerToken, nil, nil); st != 200 || !strings.Contains(mustJSON(list), "ci") {
		t.Fatalf("list creds=%d %v", st, list)
	}
	now := time.Now().UTC()
	ext := signTestJWT(t, key, kid, map[string]any{
		"iss": oidcSrv.URL, "sub": "system:serviceaccount:ci:runner", "aud": "api://minicloud/all",
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "jti": "ext-1",
	})
	form := map[string]string{
		"grant_type": "client_credentials", "client_id": ua["clientId"].(string),
		"client_assertion_type": msipkg.ClientAssertionType, "client_assertion": ext,
		"resource": "api://minicloud/all",
	}
	resp, err := http.PostForm(e.ts.URL+"/identity/acme/v1/token", valuesFrom(form))
	if err != nil {
		t.Fatal(err)
	}
	var token map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&token)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || token["access_token"] == nil {
		t.Fatalf("federated token=%d %v", resp.StatusCode, token)
	}
	// Wrong subject rejected.
	bad := signTestJWT(t, key, kid, map[string]any{
		"iss": oidcSrv.URL, "sub": "system:serviceaccount:evil:runner", "aud": "api://minicloud/all",
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "jti": "ext-2",
	})
	form["client_assertion"] = bad
	resp, err = http.PostForm(e.ts.URL+"/identity/acme/v1/token", valuesFrom(form))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("bad subject status=%d", resp.StatusCode)
	}
	if st, _, _ := e.do("DELETE", credURL+"/ci", e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete cred=%d", st)
	}
}

func valuesFrom(m map[string]string) url.Values {
	v := url.Values{}
	for k, val := range m {
		v.Set(k, val)
	}
	return v
}

func TestManagedIdentityMultipleAttachmentsAndLeastPrivilegePolicy(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	if st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil); st != 202 {
		t.Fatalf("resource=%d %v", st, body)
	}
	st, sysID, _ := e.do("PUT", base+"/identity", e.ownerToken, nil, nil)
	if st != 201 || sysID["type"] != "SystemAssigned" {
		t.Fatalf("system identity=%d %v", st, sysID)
	}
	sidecar := newMSISidecar(t, e, sysID["resourceUid"].(string))
	st, sysTok, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all", map[string]string{"Metadata": "true"})
	if st != 200 || sysTok["access_token"] == "" {
		t.Fatalf("system identity token=%d %v", st, sysTok)
	}
	systemToken := sysTok["access_token"]
	if st, _, _ := e.do("GET", "/api/v1/me", systemToken, nil, nil); st != 200 {
		t.Fatalf("system identity token userinfo=%d", st)
	}
	// owner grants rbac/manage and is forbidden for workload identities.
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": sysID["principalId"].(string), "role": "owner", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 422 {
		t.Fatalf("owner assignment to MI status=%d body=%v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": sysID["principalId"].(string), "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("reader assignment to MI status=%d body=%v", st, body)
	}
	// Azure parity: one system identity plus several user-assigned identities.
	st, ua1, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{"name": "worker-a"}, nil)
	if st != 201 {
		t.Fatalf("uai1=%d %v", st, ua1)
	}
	st, ua2, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{"name": "worker-b"}, nil)
	if st != 201 {
		t.Fatalf("uai2=%d %v", st, ua2)
	}
	st, attached, _ := e.do("PUT", base+"/identity", e.ownerToken, map[string]any{"userAssignedIdentities": []string{"worker-a", "worker-b"}}, nil)
	if st != 201 || attached["type"] != "SystemAssigned" || len(attached["userAssignedIdentities"].([]any)) != 2 {
		t.Fatalf("attach multiple identities=%d %v", st, attached)
	}
	st, got, _ := e.do("GET", base+"/identity", e.ownerToken, nil, nil)
	if st != 200 || got["principalId"] != sysID["principalId"] || len(got["userAssignedIdentities"].([]any)) != 2 {
		t.Fatalf("get multiple identities=%d %v", st, got)
	}
	// The sidecar serves the system default and each user-assigned selector.
	st, tok1, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all&client_id="+ua1["clientId"].(string), map[string]string{"Metadata": "true"})
	if st != 200 {
		t.Fatalf("uai1 token=%d %v", st, tok1)
	}
	if st, me, _ := e.do("GET", "/api/v1/me", tok1["access_token"], nil, nil); st != 200 || me["uid"] != ua1["principalId"] {
		t.Fatalf("uai1 /me=%d %v", st, me)
	}
	st, tok2, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all&client_id="+ua2["clientId"].(string), map[string]string{"Metadata": "true"})
	if st != 200 {
		t.Fatalf("uai2 token=%d %v", st, tok2)
	}
	if st, me, _ := e.do("GET", "/api/v1/me", tok2["access_token"], nil, nil); st != 200 || me["uid"] != ua2["principalId"] {
		t.Fatalf("uai2 /me=%d %v", st, me)
	}
	// Replacing the UAI list keeps the system identity and detaches removed UAIs.
	st, reduced, _ := e.do("PUT", base+"/identity", e.ownerToken, map[string]any{"userAssignedIdentities": []string{"worker-a"}}, nil)
	if st != 201 || len(reduced["userAssignedIdentities"].([]any)) != 1 {
		t.Fatalf("reduce identities=%d %v", st, reduced)
	}
	if st, _, _ := msiSidecarRequest(t, sidecar.URL, "/metadata/identity/oauth2/token?resource=api://minicloud/all&client_id="+ua2["clientId"].(string), map[string]string{"Metadata": "true"}); st != 400 {
		t.Fatalf("detached uai2 token status=%d", st)
	}
	st, cleared, _ := e.do("PUT", base+"/identity", e.ownerToken, map[string]any{"userAssignedIdentities": []string{}}, nil)
	if st != 201 || len(cleared["userAssignedIdentities"].([]any)) != 0 || cleared["type"] != "SystemAssigned" {
		t.Fatalf("clear identities=%d %v", st, cleared)
	}
	if st, _, _ := e.do("GET", "/api/v1/me", systemToken, nil, nil); st != 200 {
		t.Fatalf("system identity token after UAI changes=%d", st)
	}
	// Deleting the resource identity removes the system principal and tokens.
	if st, _, _ := e.do("DELETE", base+"/identity", e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete identity=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/me", systemToken, nil, nil); st != 401 {
		t.Fatalf("deleted system identity token status=%d", st)
	}
}
