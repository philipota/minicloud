package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
)

// createKeyVaultResourceStore registers a security/keyvault resource directly in
// the store (the keyvault provider is not registered in newEnv), returning its
// UID and ancestor UIDs.
func createKeyVaultResourceStore(t *testing.T, e *testEnv, vaultName string) (vaultUID, projectUID, groupUID string) {
	t.Helper()
	ctx := context.Background()
	projectUID, _ = domain.NewUID()
	groupUID, _ = domain.NewUID()
	vaultUID, _ = domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: projectUID, TenantUID: e.ten.UID, Name: vaultName + "-proj"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projectUID, Name: vaultName + "-data"}); err != nil {
		t.Fatal(err)
	}
	res := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(e.ten.Name, vaultName+"-proj", vaultName+"-data", "security", "keyvault", vaultName),
		Name: vaultName, Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID, Project: vaultName + "-proj", ProjectUID: projectUID,
		ResourceGroup: vaultName + "-data", GroupUID: groupUID, Location: "local", Plan: "standard",
	}
	if err := e.st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	return vaultUID, projectUID, groupUID
}

func newUserToken(t *testing.T, e *testEnv, subject, role, scopeType, scopeUID string) (token string) {
	t.Helper()
	ctx := context.Background()
	user, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, subject, subject+"@example.test", subject, nil)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: uid, PrincipalUID: user.UID, Role: role, ScopeType: scopeType, ScopeUID: scopeUID, TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}
	tok, _, err := e.srv.deps.Tokens.Generate(ctx, user.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestKeyVaultRBACScopedByVault(t *testing.T) {
	e := newEnv(t)
	vaultA, _, _ := createKeyVaultResourceStore(t, e, "vault-a")
	_, _, _ = createKeyVaultResourceStore(t, e, "vault-b")

	// A principal granted contributor at the resource scope of vault A only.
	tok := newUserToken(t, e, "vaulter", "contributor", "resource", vaultA)
	baseA := "/api/v1/keyvault/vault-a"
	baseB := "/api/v1/keyvault/vault-b"

	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, baseA+"/secrets/db-pass?api-version=7.4", tok, map[string]any{"value": "vault-a-secret-value"}, nil)
	if st != http.StatusOK {
		t.Fatalf("vault A PUT=%d body=%s", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, baseA+"/secrets/db-pass?api-version=7.4", tok, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != "vault-a-secret-value" {
		t.Fatalf("vault A GET=%d body=%s", st, string(raw))
	}

	// The same principal must be rejected on vault B (no tenant-level grant).
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, baseB+"/secrets/db-pass?api-version=7.4", tok, map[string]any{"value": "vault-b-secret-value"}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "vault-b-secret-value") {
		t.Fatalf("vault B PUT=%d body=%s want 403", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, baseB+"/secrets/db-pass?api-version=7.4", tok, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "vault-a-secret-value") {
		t.Fatalf("vault B GET=%d body=%s want 403", st, string(raw))
	}
}

func TestKeyVaultSecretBindingReadsOnlyBoundSecret(t *testing.T) {
	e := newEnv(t)
	vaultUID, _, _ := createKeyVaultResourceStore(t, e, "bound")

	// Seed two secrets as the tenant owner.
	base := "/api/v1/keyvault/bound"
	if st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{"value": "bound-secret-value"}, nil); st != http.StatusOK {
		t.Fatalf("seed db-pass=%d body=%s", st, string(raw))
	}
	if st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/other?api-version=7.4", e.ownerToken, map[string]any{"value": "other-secret-value"}, nil); st != http.StatusOK {
		t.Fatalf("seed other=%d body=%s", st, string(raw))
	}

	// A principal with an explicit vault/secret binding for db-pass only.
	ctx := context.Background()
	if err := e.st.CreateRoleDefinitionForTenant(ctx, e.ten.UID, domain.RoleDefinition{Name: "kv-bound-reader", Permissions: []string{"vault/read", "vault/reveal"}}); err != nil {
		t.Fatal(err)
	}
	tok := newUserToken(t, e, "bound-reader", "kv-bound-reader", "vault_secret", vaultUID+"/db-pass")

	st, raw, _ := keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", tok, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != "bound-secret-value" {
		t.Fatalf("bound secret GET=%d body=%s", st, string(raw))
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/other?api-version=7.4", tok, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "other-secret-value") {
		t.Fatalf("unbound secret GET=%d body=%s want 403", st, string(raw))
	}
	// No vault-wide read/list grant.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets?api-version=7.4", tok, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "bound-secret-value") || strings.Contains(string(raw), "other-secret-value") {
		t.Fatalf("list GET=%d body=%s want 403 without value leak", st, string(raw))
	}
}

func TestKeyVaultMISecretBindingReadsOnlyBoundSecret(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	vaultUID, _, _ := createKeyVaultResourceStore(t, e, "mi-bound")

	ctx := context.Background()
	if err := e.st.CreateRoleDefinitionForTenant(ctx, e.ten.UID, domain.RoleDefinition{Name: "mi-kv-bound", Permissions: []string{"vault/read", "vault/reveal"}}); err != nil {
		t.Fatal(err)
	}

	// Create a workload with a system-assigned managed identity.
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil); st != http.StatusCreated {
		t.Fatalf("project=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil); st != http.StatusCreated {
		t.Fatalf("group=%d %v", st, body)
	}
	resPath := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/mi-orders"
	if st, body, _ := e.do("PUT", resPath, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10}}, nil); st != http.StatusAccepted {
		t.Fatalf("resource=%d %v", st, body)
	}
	st, id, _ := e.do("PUT", resPath+"/identity", e.ownerToken, nil, nil)
	if st != http.StatusCreated || id["principalId"] == "" || id["clientId"] == "" {
		t.Fatalf("identity=%d %v", st, id)
	}
	uid, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: uid, PrincipalUID: id["principalId"].(string), Role: "mi-kv-bound", ScopeType: "vault_secret", ScopeUID: vaultUID + "/db-pass", TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}

	sidecar := newMSISidecar(t, e, id["resourceUid"].(string))
	target := "/metadata/identity/oauth2/token?resource=" + url.QueryEscape("https://vault.azure.net/.default") + "&client_id=" + url.QueryEscape(id["clientId"].(string))
	st, msiTok, _ := msiSidecarRequest(t, sidecar.URL, target, map[string]string{"Metadata": "true"})
	if st != http.StatusOK || msiTok["access_token"] == "" {
		t.Fatalf("msi token=%d %v", st, msiTok)
	}
	msiToken := msiTok["access_token"]

	base := "/api/v1/keyvault/mi-bound"
	if st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{"value": "mi-bound-secret-value"}, nil); st != http.StatusOK {
		t.Fatalf("seed db-pass=%d %s", st, raw)
	}
	if st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/other?api-version=7.4", e.ownerToken, map[string]any{"value": "mi-other-secret-value"}, nil); st != http.StatusOK {
		t.Fatalf("seed other=%d %s", st, raw)
	}

	st, raw, _ := keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", msiToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != "mi-bound-secret-value" {
		t.Fatalf("mi bound GET=%d %s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/other?api-version=7.4", msiToken, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "mi-other-secret-value") {
		t.Fatalf("mi unbound GET=%d %s want 403", st, raw)
	}
}

func TestKeyVaultUnsupportedKeyOperationExplicitError(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/keyvault/orders"

	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/keys/enc-key?api-version=7.4", e.ownerToken, map[string]any{
		"kty": "oct", "key_size": 256, "key_ops": []string{"encrypt", "decrypt", "sign", "verify"},
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("PUT key=%d body=%s", st, string(raw))
	}
	keyBundle := keyVaultDecode[keyvault.KeyBundle](t, raw)
	version := keyBundle.Key.Kid[strings.LastIndex(keyBundle.Key.Kid, "/")+1:]

	// Sign on an oct key must fail with an explicit 400, never an empty success.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPost, base+"/keys/enc-key/"+version+"/sign?api-version=7.4", e.ownerToken, map[string]any{
		"alg": "ES256", "value": "ZGlnZXN0", // base64url("digest")
	}, nil)
	if st != http.StatusBadRequest {
		t.Fatalf("sign=%d body=%s want 400", st, string(raw))
	}
	if strings.Contains(string(raw), "\"value\":\"\"") {
		t.Fatalf("sign returned empty success: %s", string(raw))
	}
	// RSA/EC key creation is also refused explicitly.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/keys/rsa-key?api-version=7.4", e.ownerToken, map[string]any{"kty": "RSA"}, nil)
	if st != http.StatusBadRequest || strings.Contains(string(raw), "silently") {
		t.Fatalf("RSA key creation=%d body=%s want explicit 400", st, string(raw))
	}
}
