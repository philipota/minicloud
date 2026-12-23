package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/keyvault"
)

func azureSDKHostRequest(t *testing.T, method, rawURL, host, token string, body []byte, headers map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, rawURL, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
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

func TestAzureSDKHostRoutingKeyVaultWireAndNoSecretLeak(t *testing.T) {
	e := newEnv(t)
	const secretValue = "host-based-secret-value-never-leak"

	// Host-based SDK paths: <vault>.vault.<domain>/secrets/{name}.
	st, raw, _ := azureSDKHostRequest(t, http.MethodPut,
		e.ts.URL+"/secrets/host-secret?api-version=7.4",
		"orders.vault.minicloud.local", e.ownerToken,
		[]byte(`{"value":"`+secretValue+`"}`), nil)
	if st != http.StatusOK {
		t.Fatalf("host PUT secret=%d body=%s", st, raw)
	}
	bundle := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if bundle.Value != secretValue || !strings.Contains(bundle.ID, "/secrets/host-secret/") {
		t.Fatalf("bad host secret bundle: %s", raw)
	}

	// Same vault through an Azure-style hostname and through the historical
	// /api/v1 path prefix. Both must address the same stored secret.
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/secrets/host-secret?api-version=7.4",
		"orders.vault.azure.net", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != secretValue {
		t.Fatalf("azure host GET=%d body=%s", st, raw)
	}
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/api/v1/keyvault/orders/secrets/host-secret?api-version=7.4",
		"", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != secretValue {
		t.Fatalf("path GET=%d body=%s", st, raw)
	}

	// Alternate host layout and path-prefix SDK shapes are routed too.
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/secrets/host-secret?api-version=7.4",
		"vault.orders.home.lab", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != secretValue {
		t.Fatalf("vault-prefix host GET=%d body=%s", st, raw)
	}
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/keyvault/orders/secrets/host-secret?api-version=7.4",
		"", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != secretValue {
		t.Fatalf("path-prefix GET=%d body=%s", st, raw)
	}

	// Unauthenticated attempts never echo the submitted secret.
	st, raw, _ = azureSDKHostRequest(t, http.MethodPut,
		e.ts.URL+"/secrets/unauth?api-version=7.4",
		"orders.vault.minicloud.local", "",
		[]byte(`{"value":"unauth-host-secret"}`), nil)
	if st != http.StatusUnauthorized || strings.Contains(string(raw), "unauth-host-secret") {
		t.Fatalf("unauth host PUT=%d body=%s", st, raw)
	}

	// Audit records host-routed operations but never the secret value.
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	if strings.Contains(auditJSON, secretValue) || strings.Contains(auditJSON, "unauth-host-secret") {
		t.Fatalf("audit leaked host secret: %s", auditJSON)
	}
}

func TestAzureSDKHostRoutingBlobWireAndNoSecretLeak(t *testing.T) {
	e := newEnv(t)
	e.srv.SetAzureBlobBackend(newServerFakeBlobBackend())
	const blobContent = "host-blob-secret-content"

	st, raw, _ := azureSDKHostRequest(t, http.MethodPut,
		e.ts.URL+"/media?restype=container",
		"acct.blob.minicloud.local", e.ownerToken, nil, nil)
	if st != http.StatusCreated {
		t.Fatalf("host create container=%d body=%s", st, raw)
	}
	st, raw, _ = azureSDKHostRequest(t, http.MethodPut,
		e.ts.URL+"/media/folder/hello.txt",
		"acct.blob.minicloud.local", e.ownerToken, []byte(blobContent),
		map[string]string{"x-ms-blob-type": "BlockBlob", "x-ms-version": "2023-11-03"})
	if st != http.StatusCreated {
		t.Fatalf("host put blob=%d body=%s", st, raw)
	}

	// Azure-style Blob hostname and the existing /api/v1 route share the same backend.
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/media/folder/hello.txt",
		"acct.blob.core.windows.net", e.readerToken, nil, nil)
	if st != http.StatusOK || string(raw) != blobContent {
		t.Fatalf("azure blob host GET=%d body=%q", st, raw)
	}
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/api/v1/azure/blob/media/folder/hello.txt",
		"", e.readerToken, nil, nil)
	if st != http.StatusOK || string(raw) != blobContent {
		t.Fatalf("path blob GET=%d body=%q", st, raw)
	}
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/blob/acct/media/folder/hello.txt",
		"", e.readerToken, nil, nil)
	if st != http.StatusOK || string(raw) != blobContent {
		t.Fatalf("prefix blob GET=%d body=%q", st, raw)
	}

	// A reader cannot write, and the denied payload is never echoed.
	const deniedPayload = "denied-host-blob-secret"
	st, raw, _ = azureSDKHostRequest(t, http.MethodPut,
		e.ts.URL+"/media/denied.txt",
		"acct.blob.minicloud.local", e.readerToken, []byte(deniedPayload),
		map[string]string{"x-ms-blob-type": "BlockBlob"})
	if st != http.StatusForbidden || strings.Contains(string(raw), deniedPayload) {
		t.Fatalf("reader blob PUT=%d body=%s", st, raw)
	}

	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	if strings.Contains(auditJSON, blobContent) || strings.Contains(auditJSON, deniedPayload) {
		t.Fatalf("audit leaked host blob: %s", auditJSON)
	}
}

func TestAzureSDKRoutingHelpersAndOpenAPIRoutes(t *testing.T) {
	rewrite := func(method, target, host string) (string, bool) {
		t.Helper()
		req := httptest.NewRequest(method, target, nil)
		req.Host = host
		out, ok := azureSDKRewriteRequest(req)
		return out.URL.Path, ok
	}

	cases := []struct {
		name, target, host, want string
		ok                       bool
	}{
		{"vault host", "http://example.test/secrets/db?api-version=7.4", "orders.vault.minicloud.local", "/api/v1/keyvault/orders/secrets/db", true},
		{"azure vault host", "http://example.test/secrets/db?api-version=7.4", "orders.vault.azure.net:443", "/api/v1/keyvault/orders/secrets/db", true},
		{"vault prefix host", "http://example.test/keys/k?api-version=7.4", "vault.orders.home.lab", "/api/v1/keyvault/orders/keys/k", true},
		{"blob host", "http://example.test/media/a.txt", "acct.blob.core.windows.net", "/api/v1/azure/blob/media/a.txt", true},
		{"blob prefix host", "http://example.test/media?restype=container", "blob.acct.minicloud.local", "/api/v1/azure/blob/media", true},
		{"vault path prefix", "http://example.test/keyvault/orders/secrets/db", "cloud.example", "/api/v1/keyvault/orders/secrets/db", true},
		{"blob path prefix", "http://example.test/storage/blob/acct/media/a.txt", "cloud.example", "/api/v1/azure/blob/media/a.txt", true},
		{"management host", "http://example.test/subscriptions/default/resourceGroups/data", "management.azure.com", "/api/v1/azure/arm/subscriptions/default/resourceGroups/data", true},
		{"api keyvault unchanged", "http://example.test/api/v1/keyvault/orders/secrets/db", "orders.vault.minicloud.local", "/api/v1/keyvault/orders/secrets/db", false},
		{"api blob unchanged", "http://example.test/api/v1/azure/blob/media/a.txt", "acct.blob.minicloud.local", "/api/v1/azure/blob/media/a.txt", false},
		{"portal host unchanged", "http://example.test/api/v1/me", "cloud.example", "/api/v1/me", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := rewrite(http.MethodGet, tc.target, tc.host)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("rewrite=%q ok=%v want=%q/%v", got, ok, tc.want, tc.ok)
			}
		})
	}

	e := newEnv(t)
	_, openapi, _ := e.do("GET", "/api/v1/openapi.json", "", nil, nil)
	paths, _ := openapi["paths"].(map[string]any)
	for _, path := range []string{
		"/api/v1/keyvault/{vault}/secrets/{name}/{version}",
		"/api/v1/keyvault/{vault}/keys/{name}/{version}/{operation}",
		"/api/v1/azure/blob/{rest...}",
		"/api/v1/storage/blob/{path...}",
		"/api/v1/azure/sql/token",
		"/api/v1/azure/cache/token",
		"/api/v1/azure/arm/{rest...}",
		"/subscriptions/{resourceId...}",
		"/api/v1/tenants/{tenant}/shared-services/vpn/peers/{peer}",
		"/api/v1/tenants/{tenant}/shared-services/vpn/config/{peer}",
		"/api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials",
		"/api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials/{leaseUID}",
		"/api/v1/tenants/{tenant}/shared-services/{service}/accounts",
		"/api/v1/tenants/{tenant}/shared-services/access",
		"/api/v1/tenants/{tenant}/shared-services/meet/meetings",
		"/api/v1/health",
		"/api/v1/pki/status",
	} {
		if paths[path] == nil {
			t.Fatalf("openapi missing %s", path)
		}
	}

	// The mounted SDK route aliases are reachable and authenticated.
	st, _, _ := e.do("GET", "/api/v1/blob/media", "", nil, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("blob alias unauth=%d", st)
	}
}
