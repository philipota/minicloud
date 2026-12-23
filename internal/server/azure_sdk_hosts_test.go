package server

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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
		e.ts.URL+"/api/v1/storage/objects/media/folder/hello.txt",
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
		{"blob host", "http://example.test/media/a.txt", "acct.blob.core.windows.net", "/api/v1/storage/objects/media/a.txt", true},
		{"blob prefix host", "http://example.test/media?restype=container", "blob.acct.minicloud.local", "/api/v1/storage/objects/media", true},
		{"vault path prefix", "http://example.test/keyvault/orders/secrets/db", "cloud.example", "/api/v1/keyvault/orders/secrets/db", true},
		{"legacy azure vault path not rewritten", "http://example.test/azure/keyvault/orders/secrets/db", "cloud.example", "/azure/keyvault/orders/secrets/db", false},
		{"blob path prefix", "http://example.test/storage/blob/acct/media/a.txt", "cloud.example", "/api/v1/storage/objects/media/a.txt", true},
		{"legacy azure blob path not rewritten", "http://example.test/azure/blob/acct/media/a.txt", "cloud.example", "/azure/blob/acct/media/a.txt", false},
		{"management host", "http://example.test/subscriptions/default/resourceGroups/data", "management.azure.com", "/api/v1/resources/subscriptions/default/resourceGroups/data", true},
		{"api keyvault unchanged", "http://example.test/api/v1/keyvault/orders/secrets/db", "orders.vault.minicloud.local", "/api/v1/keyvault/orders/secrets/db", false},
		{"api blob unchanged", "http://example.test/api/v1/storage/objects/media/a.txt", "acct.blob.minicloud.local", "/api/v1/storage/objects/media/a.txt", false},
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
		"/api/v1/storage/objects/{rest...}",
		"/api/v1/storage/blob/{path...}",
		"/api/v1/sql/token",
		"/api/v1/cache/token",
		"/api/v1/resources/{rest...}",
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

func TestAzureSDKHostRoutingKeyVaultResponseURLsPreserveSDKBase(t *testing.T) {
	e := newEnv(t)
	const secretValue = "host-url-fidelity-secret"

	st, raw, _ := azureSDKHostRequest(t, http.MethodPut,
		e.ts.URL+"/secrets/url-secret?api-version=7.4",
		"orders.vault.minicloud.local", e.ownerToken,
		[]byte(`{"value":"`+secretValue+`"}`),
		map[string]string{"X-Forwarded-Proto": "https"})
	if st != http.StatusOK {
		t.Fatalf("host PUT=%d body=%s", st, raw)
	}
	bundle := keyVaultDecode[keyvault.SecretBundle](t, raw)
	const sdkBase = "https://orders.vault.minicloud.local"
	if !strings.HasPrefix(bundle.ID, sdkBase+"/secrets/url-secret/") || strings.Contains(bundle.ID, "/api/v1/keyvault") {
		t.Fatalf("host bundle id lost SDK base: %s", raw)
	}

	// A second version through another supported host layout must keep its own
	// original hostname in the response id.
	st, raw, _ = azureSDKHostRequest(t, http.MethodPut,
		e.ts.URL+"/secrets/url-secret?api-version=7.4",
		"vault.orders.home.lab", e.ownerToken,
		[]byte(`{"value":"second-value"}`), nil)
	if st != http.StatusOK {
		t.Fatalf("alias host PUT=%d body=%s", st, raw)
	}
	aliasBundle := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if !strings.HasPrefix(aliasBundle.ID, "http://vault.orders.home.lab/secrets/url-secret/") || strings.Contains(aliasBundle.ID, "/api/v1/keyvault") {
		t.Fatalf("alias host bundle id lost SDK base: %s", raw)
	}

	// Paginated nextLink keeps the SDK hostname and stays usable through the
	// same host-based route.
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/secrets/url-secret/versions?api-version=7.4&maxresults=1",
		"orders.vault.azure.net", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("host versions page1=%d body=%s", st, raw)
	}
	page1 := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if page1.NextLink == "" || !strings.HasPrefix(page1.NextLink, "http://orders.vault.azure.net/secrets/url-secret/versions?") || strings.Contains(page1.NextLink, "/api/v1/keyvault") {
		t.Fatalf("host nextLink lost SDK base: %s", raw)
	}
	if len(page1.Value) != 1 || !strings.HasPrefix(page1.Value[0].ID, "http://orders.vault.azure.net/secrets/url-secret/") {
		t.Fatalf("host list item id lost SDK base: %s", raw)
	}
	nextURL, err := url.Parse(page1.NextLink)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+nextURL.RequestURI(),
		"orders.vault.azure.net", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("host versions page2=%d body=%s", st, raw)
	}
	page2 := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(page2.Value) != 1 || page2.NextLink != "" || !strings.HasPrefix(page2.Value[0].ID, "http://orders.vault.azure.net/secrets/url-secret/") {
		t.Fatalf("host versions page2 lost SDK base: %s", raw)
	}

	// Keys and certificates generated after host requests must also use the
	// SDK base in kid/id fields.
	st, raw, _ = azureSDKHostRequest(t, http.MethodPut,
		e.ts.URL+"/keys/host-key?api-version=7.4",
		"orders.vault.minicloud.local", e.ownerToken,
		[]byte(`{"kty":"oct","key_size":256,"key_ops":["encrypt","decrypt"]}`),
		map[string]string{"X-Forwarded-Proto": "https"})
	if st != http.StatusOK {
		t.Fatalf("host key PUT=%d body=%s", st, raw)
	}
	keyBundle := keyVaultDecode[keyvault.KeyBundle](t, raw)
	if !strings.HasPrefix(keyBundle.Key.Kid, sdkBase+"/keys/host-key/") || strings.Contains(keyBundle.Key.Kid, "/api/v1/keyvault") {
		t.Fatalf("host key kid lost SDK base: %s", raw)
	}

	// The historical /api/v1 route still returns gateway-path URLs.
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/api/v1/keyvault/orders/secrets/url-secret?api-version=7.4",
		"", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("path GET=%d body=%s", st, raw)
	}
	pathBundle := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if pathBundle.Value != "second-value" || !strings.HasPrefix(pathBundle.ID, e.ts.URL+"/api/v1/keyvault/orders/secrets/url-secret/") {
		t.Fatalf("path bundle id regressed: %s", raw)
	}
}

func TestAzureSDKHostRoutingBlobEndpointMatchesSDKHostAndAccount(t *testing.T) {
	e := newEnv(t)
	e.srv.SetAzureBlobBackend(newServerFakeBlobBackend())

	st, raw, _ := azureSDKHostRequest(t, http.MethodPut,
		e.ts.URL+"/media?restype=container",
		"acct.blob.minicloud.local", e.ownerToken, nil, nil)
	if st != http.StatusCreated {
		t.Fatalf("host create container=%d body=%s", st, raw)
	}

	// Host-based container list must advertise the original SDK host and scheme.
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/?comp=list",
		"acct.blob.minicloud.local", e.readerToken, nil,
		map[string]string{"X-Forwarded-Proto": "https"})
	if st != http.StatusOK {
		t.Fatalf("host list containers=%d body=%s", st, raw)
	}
	var page struct {
		ServiceEndpoint string `xml:"ServiceEndpoint,attr"`
	}
	if err := xml.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode container list: %v body=%s", err, raw)
	}
	if page.ServiceEndpoint != "https://acct.blob.minicloud.local/" {
		t.Fatalf("host ServiceEndpoint=%q body=%s", page.ServiceEndpoint, raw)
	}

	// Path-style SDK route keeps its account/base path in the XML endpoint.
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/storage/blob/pathacct/media?restype=container&comp=list",
		"cloud.example", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("path-style list blobs=%d body=%s", st, raw)
	}
	page.ServiceEndpoint = ""
	if err := xml.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode blob list: %v body=%s", err, raw)
	}
	if page.ServiceEndpoint != "http://cloud.example/storage/blob/pathacct/" {
		t.Fatalf("path-style ServiceEndpoint=%q body=%s", page.ServiceEndpoint, raw)
	}

	// Existing /api/v1 route remains reachable with its original gateway base.
	st, raw, _ = azureSDKHostRequest(t, http.MethodGet,
		e.ts.URL+"/api/v1/storage/objects/media?restype=container&comp=list",
		"", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("api list blobs=%d body=%s", st, raw)
	}
	page.ServiceEndpoint = ""
	if err := xml.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode api blob list: %v body=%s", err, raw)
	}
	if page.ServiceEndpoint != e.ts.URL+"/" {
		t.Fatalf("api ServiceEndpoint=%q body=%s", page.ServiceEndpoint, raw)
	}
}
