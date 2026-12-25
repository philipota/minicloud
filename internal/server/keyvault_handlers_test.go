package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/keyvault"
)

func keyVaultRawRequest(t *testing.T, e *testEnv, method, path, token string, body any, headers map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw, res.Header
}

func keyVaultDecode[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %q: %v", string(raw), err)
	}
	return out
}

func TestKeyVaultCloudSecretsWireRBACAndAudit(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/keyvault/orders"
	const (
		secretV1 = "super-secret-value-v1"
		secretV2 = "super-secret-value-v2"
	)

	// Unauthenticated requests are rejected by s.auth before the data plane.
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", "", map[string]any{"value": "unauth-secret"}, nil)
	if st != http.StatusUnauthorized || strings.Contains(string(raw), "unauth-secret") {
		t.Fatalf("unauth PUT=%d body=%s", st, string(raw))
	}

	// Reader has vault/read but neither vault/write nor vault/reveal.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", e.readerToken, map[string]any{"value": "reader-secret-value"}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "reader-secret-value") {
		t.Fatalf("reader PUT=%d body=%s", st, string(raw))
	}

	st, raw, hdr := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{
		"value":       secretV1,
		"contentType": "text/plain",
		"attributes":  map[string]any{"enabled": true},
		"tags":        map[string]string{"env": "prod"},
	}, map[string]string{"x-ms-client-request-id": "kv-req-1"})
	if st != http.StatusOK {
		t.Fatalf("PUT v1=%d body=%s", st, string(raw))
	}
	if hdr.Get("x-ms-request-id") == "" || hdr.Get("x-ms-client-request-id") != "kv-req-1" || hdr.Get("x-ms-version") != "7.4" || hdr.Get("ETag") == "" {
		t.Fatalf("bad Cloud headers: %v", hdr)
	}
	bundle1 := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if bundle1.Value != secretV1 || !strings.HasPrefix(bundle1.ID, e.ts.URL+"/api/v1/keyvault/orders/secrets/db-pass/") {
		t.Fatalf("bad v1 bundle: %s", string(raw))
	}
	v1 := bundle1.ID[strings.LastIndex(bundle1.ID, "/")+1:]

	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{
		"value": secretV2,
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("PUT v2=%d body=%s", st, string(raw))
	}
	bundle2 := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if bundle2.Value != secretV2 {
		t.Fatalf("bad v2 bundle: %s", string(raw))
	}
	v2 := bundle2.ID[strings.LastIndex(bundle2.ID, "/")+1:]
	if v1 == v2 {
		t.Fatalf("expected distinct versions, got %q", v1)
	}

	// GET latest and GET a specific version.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("GET latest=%d body=%s", st, string(raw))
	}
	latest := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if latest.Value != secretV2 || !strings.HasSuffix(latest.ID, "/"+v2) {
		t.Fatalf("bad latest secret: %s", string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass/"+v1+"?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("GET v1=%d body=%s", st, string(raw))
	}
	old := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if old.Value != secretV1 || !strings.HasSuffix(old.ID, "/"+v1) {
		t.Fatalf("bad old secret: %s", string(raw))
	}

	// Reader can list metadata but cannot reveal secret values.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("reader list=%d body=%s", st, string(raw))
	}
	if strings.Contains(string(raw), secretV1) || strings.Contains(string(raw), secretV2) {
		t.Fatalf("secret list leaked values: %s", string(raw))
	}
	list := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(list.Value) != 1 || !strings.HasSuffix(list.Value[0].ID, "/"+v2) {
		t.Fatalf("bad secret list: %s", string(raw))
	}
	var rawList map[string]any
	if err := json.Unmarshal(raw, &rawList); err != nil {
		t.Fatal(err)
	}
	items, _ := rawList["value"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["value"] != nil {
		t.Fatalf("list item leaked value: %s", string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), secretV2) {
		t.Fatalf("reader reveal=%d body=%s", st, string(raw))
	}

	// Version listing is paginated and preserves the gateway path in nextLink.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass/versions?api-version=7.4&maxresults=1", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("versions page1=%d body=%s", st, string(raw))
	}
	if strings.Contains(string(raw), secretV1) || strings.Contains(string(raw), secretV2) {
		t.Fatalf("version list leaked values: %s", string(raw))
	}
	page1 := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(page1.Value) != 1 || page1.NextLink == "" || !strings.HasPrefix(page1.NextLink, e.ts.URL+"/api/v1/keyvault/orders/secrets/db-pass/versions?") {
		t.Fatalf("bad versions page1: %s", string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, strings.TrimPrefix(page1.NextLink, e.ts.URL), e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("versions page2=%d body=%s", st, string(raw))
	}
	page2 := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(page2.Value) != 1 || page2.NextLink != "" || !strings.HasSuffix(page2.Value[0].ID, "/"+v2) {
		t.Fatalf("bad versions page2: %s", string(raw))
	}

	// Audit records operations without any secret value.
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	if strings.Contains(auditJSON, secretV1) || strings.Contains(auditJSON, secretV2) || strings.Contains(auditJSON, "reader-secret-value") {
		t.Fatalf("audit leaked secret value: %s", auditJSON)
	}
	seen := map[string]bool{}
	for _, ev := range events {
		if strings.HasPrefix(ev.Action, "keyvault.") {
			seen[ev.Action] = true
			if _, hasValue := ev.Details["value"]; hasValue {
				t.Fatalf("audit details contain secret value field: %+v", ev)
			}
		}
	}
	for _, action := range []string{"keyvault.secret.set", "keyvault.secret.get", "keyvault.secret.list", "keyvault.secret.versions"} {
		if !seen[action] {
			t.Fatalf("missing audit action %q in %v", action, seen)
		}
	}

	// OpenAPI advertises the additive Key Vault routes.
	_, openapi, _ := e.do("GET", "/api/v1/openapi.json", "", nil, nil)
	paths, _ := openapi["paths"].(map[string]any)
	if paths["/api/v1/keyvault/{vault}/secrets"] == nil || paths["/api/v1/keyvault/{vault}/secrets/{name}"] == nil {
		t.Fatalf("openapi missing keyvault routes: %v", openapi)
	}
}

func TestKeyVaultCloudKeysAndCertificatesWire(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/keyvault/orders"

	// Keys: create oct key, encrypt/decrypt through the data plane.
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/keys/enc-key?api-version=7.4", e.ownerToken, map[string]any{
		"kty":      "oct",
		"key_size": 256,
		"key_ops":  []string{"encrypt", "decrypt", "wrapKey", "unwrapKey"},
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("PUT key=%d body=%s", st, string(raw))
	}
	if strings.Contains(string(raw), "\"k\"") || strings.Contains(string(raw), "\"d\"") {
		t.Fatalf("key response leaked key material: %s", string(raw))
	}
	keyBundle := keyVaultDecode[keyvault.KeyBundle](t, raw)
	if !strings.Contains(keyBundle.Key.Kid, "/api/v1/keyvault/orders/keys/enc-key/") {
		t.Fatalf("bad key id: %s", string(raw))
	}
	version := keyBundle.Key.Kid[strings.LastIndex(keyBundle.Key.Kid, "/")+1:]
	plaintext := "wire-level-plaintext-secret"
	encodedPlain := base64.RawURLEncoding.EncodeToString([]byte(plaintext))
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPost, base+"/keys/enc-key/"+version+"/encrypt?api-version=7.4", e.ownerToken, map[string]any{
		"alg": "A256GCM", "value": encodedPlain,
	}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), plaintext) || strings.Contains(string(raw), encodedPlain) {
		t.Fatalf("encrypt=%d body=%s", st, string(raw))
	}
	enc := keyVaultDecode[keyvault.KeyOperationResult](t, raw)
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPost, base+"/keys/enc-key/"+version+"/decrypt?api-version=7.4", e.ownerToken, map[string]any{
		"alg": "A256GCM", "value": enc.Value,
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("decrypt=%d body=%s", st, string(raw))
	}
	dec := keyVaultDecode[keyvault.KeyOperationResult](t, raw)
	got, err := base64.RawURLEncoding.DecodeString(dec.Value)
	if err != nil || string(got) != plaintext {
		t.Fatalf("decrypt mismatch: %s err=%v", string(raw), err)
	}

	// Certificates: issue a public certificate and never expose private key material.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/certificates/web?api-version=7.4", e.ownerToken, map[string]any{
		"policy": map[string]any{
			"key_props": map[string]any{"kty": "EC", "key_size": 256, "exportable": false},
			"x509_props": map[string]any{
				"subject":            "CN=web.example.test",
				"dns_names":          []string{"web.example.test"},
				"validity_in_months": 3,
			},
			"issuer": map[string]any{"name": "self"},
		},
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("PUT certificate=%d body=%s", st, string(raw))
	}
	if strings.Contains(string(raw), "PRIVATE KEY") || strings.Contains(string(raw), "privateKey") || strings.Contains(string(raw), "\"d\"") {
		t.Fatalf("certificate response leaked private key material: %s", string(raw))
	}
	cert := keyVaultDecode[keyvault.CertificateBundle](t, raw)
	if cert.Cer == "" || !strings.Contains(cert.ID, "/api/v1/keyvault/orders/certificates/web/") {
		t.Fatalf("bad certificate bundle: %s", string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/certificates/web?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), "PRIVATE KEY") {
		t.Fatalf("GET certificate=%d body=%s", st, string(raw))
	}

	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	if strings.Contains(auditJSON, plaintext) || strings.Contains(auditJSON, encodedPlain) || strings.Contains(auditJSON, "PRIVATE KEY") {
		t.Fatalf("audit leaked key/certificate material: %s", auditJSON)
	}
	seen := map[string]bool{}
	for _, ev := range events {
		seen[ev.Action] = true
	}
	for _, action := range []string{"keyvault.key.create", "keyvault.key.encrypt", "keyvault.key.decrypt", "keyvault.certificate.put", "keyvault.certificate.get"} {
		if !seen[action] {
			t.Fatalf("missing audit action %q in %v", action, seen)
		}
	}
}

func TestKeyVaultCloudScopesSPNAndMSI(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/keyvault/orders"

	// Service principal using a MiniCloud bearer token.
	st, sp, _ := e.do("POST", "/api/v1/tenants/acme/servicePrincipals", e.ownerToken, map[string]string{"name": "kv-ci"}, nil)
	if st != http.StatusCreated {
		t.Fatalf("sp create=%d %v", st, sp)
	}
	st, assignment, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": sp["uid"].(string), "role": "contributor", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("sp role=%d %v", st, assignment)
	}
	st, tok, _ := e.do("POST", "/api/v1/auth/token", "", map[string]string{
		"clientId": sp["clientId"].(string), "clientSecret": sp["clientSecret"].(string),
	}, nil)
	if st != http.StatusOK || tok["access_token"] == "" {
		t.Fatalf("sp token=%d %v", st, tok)
	}
	spToken := tok["access_token"].(string)
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/sp-secret?api-version=7.4", spToken, map[string]any{"value": "sp-secret-value"}, nil)
	if st != http.StatusOK {
		t.Fatalf("sp PUT=%d body=%s", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/sp-secret?api-version=7.4", spToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != "sp-secret-value" {
		t.Fatalf("sp GET=%d body=%s", st, string(raw))
	}

	// Cloud vault scope is mapped through internal/cloudcompat, and a token
	// scoped for another service is rejected even for an owner principal.
	_, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	ownerUID := me["uid"].(string)
	cloudVaultToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "cloud-client", []string{"https://vault.azure.net/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/cloud-scope?api-version=7.4", cloudVaultToken, map[string]any{"value": "cloud-scope-value"}, nil)
	if st != http.StatusOK {
		t.Fatalf("cloud vault scope PUT=%d body=%s", st, string(raw))
	}
	cloudStorageToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "cloud-client", []string{"https://storage.azure.com/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/wrong-scope?api-version=7.4", cloudStorageToken, map[string]any{"value": "wrong-scope-value"}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "wrong-scope-value") {
		t.Fatalf("cloud storage scope PUT=%d body=%s", st, string(raw))
	}

	// Managed identity (MSI JWT) is accepted with RBAC.
	e.srv.cfg.PublicURL = e.ts.URL
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil); st != http.StatusCreated {
		t.Fatalf("project=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil); st != http.StatusCreated {
		t.Fatalf("group=%d %v", st, body)
	}
	resPath := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	if st, body, _ := e.do("PUT", resPath, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10}}, nil); st != http.StatusAccepted {
		t.Fatalf("resource=%d %v", st, body)
	}
	st, id, _ := e.do("PUT", resPath+"/identity", e.ownerToken, nil, nil)
	if st != http.StatusCreated || id["principalId"] == "" || id["clientId"] == "" {
		t.Fatalf("identity=%d %v", st, id)
	}
	if st, role, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "keyvault-workload", "permissions": []string{"vault/read", "vault/write", "vault/reveal"},
	}, nil); st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("workload role=%d %v", st, role)
	}
	st, assignment, _ = e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": id["principalId"].(string), "role": "keyvault-workload", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("msi role=%d %v", st, assignment)
	}
	sidecar := newMSISidecar(t, e, id["resourceUid"].(string))
	target := "/metadata/identity/oauth2/token?resource=" + url.QueryEscape("https://vault.azure.net/.default") + "&client_id=" + url.QueryEscape(id["clientId"].(string))
	st, msiTok, _ := msiSidecarRequest(t, sidecar.URL, target, map[string]string{"Metadata": "true"})
	if st != http.StatusOK || msiTok["access_token"] == "" {
		t.Fatalf("msi token=%d %v", st, msiTok)
	}
	msiToken := msiTok["access_token"]
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/msi-secret?api-version=7.4", msiToken, map[string]any{"value": "msi-secret-value"}, nil)
	if st != http.StatusOK {
		t.Fatalf("msi PUT=%d body=%s", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/msi-secret?api-version=7.4", msiToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != "msi-secret-value" {
		t.Fatalf("msi GET=%d body=%s", st, string(raw))
	}
}
