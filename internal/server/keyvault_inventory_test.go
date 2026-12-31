package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
)

// TestKeyVaultInventoryListsAllVaultKindsRBACAndNoLeak verifies the unified
// tenant inventory endpoint returns platform, resource and internal vaults with
// real metadata/counts, enforces per-vault RBAC (tenant and resource scope),
// and never exposes secret/key/certificate material in lists, detail, history
// or audit.
func TestKeyVaultInventoryListsAllVaultKindsRBACAndNoLeak(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	const (
		platformSecret = "platform-inventory-secret-value"
		resourceSecret = "resource-inventory-secret-value"
		internalSecret = "internal-inventory-secret-value"
	)

	// Platform vault created through the /vault/sets compatibility facade.
	st, createdSet, _ := e.do("POST", "/api/v1/tenants/acme/vault/sets", e.ownerToken, map[string]any{
		"name": "platform-gh", "entries": map[string]string{"password": platformSecret},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("create platform vault=%d %v", st, createdSet)
	}
	platformUID := createdSet["uid"].(string)
	st, _, _ = e.do("PUT", "/api/v1/tenants/acme/vault/sets/"+platformUID, e.ownerToken, map[string]any{
		"name": "platform-gh", "entries": map[string]string{"password": platformSecret + "-v2"},
	}, map[string]string{"If-Match": `"1"`})
	if st != http.StatusOK {
		t.Fatalf("update platform vault=%d", st)
	}

	// Resource vault backed by a security/keyvault resource with one secret,
	// one key and one certificate.
	vaultA, _, _ := createKeyVaultResourceStore(t, e, "vault-a")
	_, _, _ = createKeyVaultResourceStore(t, e, "vault-b")
	baseA := "/api/v1/keyvault/vault-a"
	if st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, baseA+"/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{"value": resourceSecret}, nil); st != http.StatusOK {
		t.Fatalf("seed resource secret=%d body=%s", st, raw)
	}
	if st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, baseA+"/keys/enc-key?api-version=7.4", e.ownerToken, map[string]any{"kty": "oct", "key_size": 256}, nil); st != http.StatusOK {
		t.Fatalf("seed resource key=%d body=%s", st, raw)
	}
	if st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, baseA+"/certificates/web?api-version=7.4", e.ownerToken, map[string]any{
		"policy": map[string]any{
			"key_props":    map[string]any{"kty": "EC", "key_size": 256, "exportable": false},
			"secret_props": map[string]any{"content_type": "application/x-x509-ca-cert"},
			"x509_props":   map[string]any{"subject": "CN=web.example.test", "dns_names": []string{"web.example.test"}, "validity_in_months": 3},
			"issuer":       map[string]any{"name": "self"},
		},
	}, nil); st != http.StatusOK {
		t.Fatalf("seed resource certificate=%d body=%s", st, raw)
	}

	// Internal vault created by a secret:// reference.
	if _, err := e.sec.Put(ctx, e.ten.UID, "scope-internal", "secret://res-internal/app-password", []byte(internalSecret)); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated and cross-tenant calls are rejected.
	base := "/api/v1/tenants/acme/keyvault/vaults"
	if st, _, _ := e.do("GET", base, "", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("unauthenticated inventory=%d want 401", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/ghost/keyvault/vaults", e.ownerToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("cross-tenant inventory=%d want 404", st)
	}

	// Owner sees all three kinds with real counts and full permissions.
	st, body, _ := e.do("GET", base+"?limit=50", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("owner inventory=%d %v", st, body)
	}
	rawList := mustJSON(body)
	for _, value := range []string{platformSecret, resourceSecret, internalSecret} {
		if strings.Contains(rawList, value) {
			t.Fatalf("inventory list leaked secret value %q: %s", value, rawList)
		}
	}
	items, _ := body["items"].([]any)
	byUID := map[string]map[string]any{}
	byKind := map[string]map[string]any{}
	for _, raw := range items {
		item := raw.(map[string]any)
		byUID[item["uid"].(string)] = item
		byKind[item["kind"].(string)] = item
	}
	platform := byUID[platformUID]
	if platform == nil || platform["kind"] != "platform" || platform["name"] != "platform-gh" ||
		platform["secretCount"].(float64) != 1 || platform["keyCount"].(float64) != 0 ||
		platform["certificateCount"].(float64) != 0 || platform["version"].(float64) != 2 ||
		platform["source"] != "platform" {
		t.Fatalf("platform inventory item=%v", platform)
	}
	resource := byUID[vaultA]
	if resource == nil || resource["kind"] != "resource" || resource["name"] != "vault-a" ||
		resource["secretCount"].(float64) != 1 || resource["keyCount"].(float64) != 1 ||
		resource["certificateCount"].(float64) != 1 || resource["source"] != "security/keyvault" {
		t.Fatalf("resource inventory item=%v", resource)
	}
	ref, _ := resource["resource"].(map[string]any)
	if ref == nil || ref["uid"] != vaultA || ref["name"] != "vault-a" || ref["project"] != "vault-a-proj" || ref["resourceGroup"] != "vault-a-data" {
		t.Fatalf("resource link=%v", ref)
	}
	internal := byKind["internal"]
	if internal == nil || internal["name"] != "internal:res-internal" || internal["namespace"] != "res-internal" ||
		internal["secretCount"].(float64) != 1 || internal["source"] != "secret-ref" {
		t.Fatalf("internal inventory item=%v", internal)
	}
	for _, item := range []map[string]any{platform, resource, internal} {
		perms, _ := item["permissions"].(map[string]any)
		if perms == nil || perms["read"] != true || perms["write"] != true || perms["reveal"] != true {
			t.Fatalf("owner permissions=%v", item["permissions"])
		}
	}

	// Reader has tenant vault/read only: sees all vaults, no write/reveal.
	st, readerBody, _ := e.do("GET", base+"?limit=50", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("reader inventory=%d %v", st, readerBody)
	}
	readerItems, _ := readerBody["items"].([]any)
	if len(readerItems) != 3 {
		t.Fatalf("reader should see all 3 vaults, got %d: %v", len(readerItems), readerBody)
	}
	for _, raw := range readerItems {
		item := raw.(map[string]any)
		perms, _ := item["permissions"].(map[string]any)
		if perms["read"] != true || perms["write"] != false || perms["reveal"] != false {
			t.Fatalf("reader permissions for %v = %v", item["name"], perms)
		}
	}

	// Detail and history are metadata-only and tenant/RBAC scoped.
	st, detail, _ := e.do("GET", base+"/"+vaultA, e.readerToken, nil, nil)
	if st != http.StatusOK || detail["uid"] != vaultA || strings.Contains(mustJSON(detail), resourceSecret) {
		t.Fatalf("reader detail=%d %v", st, detail)
	}
	st, history, _ := e.do("GET", base+"/"+platformUID+"/versions", e.readerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(mustJSON(history), platformSecret) {
		t.Fatalf("platform history=%d %v", st, history)
	}
	historyItems, _ := history["items"].([]any)
	if len(historyItems) != 2 || historyItems[0].(map[string]any)["reason"] != "update" || historyItems[1].(map[string]any)["reason"] != "create" {
		t.Fatalf("platform history items=%v", history)
	}
	st, resourceHistory, _ := e.do("GET", base+"/"+vaultA+"/versions", e.readerToken, nil, nil)
	if st != http.StatusOK || len(resourceHistory["items"].([]any)) != 0 {
		t.Fatalf("resource history=%d %v", st, resourceHistory)
	}
	if st, _, _ := e.do("GET", base+"/missing", e.ownerToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("missing detail=%d want 404", st)
	}

	// The /vault/vaults alias exposes the same inventory.
	st, aliasBody, _ := e.do("GET", "/api/v1/tenants/acme/vault/vaults?limit=50", e.readerToken, nil, nil)
	if st != http.StatusOK || len(aliasBody["items"].([]any)) != 3 {
		t.Fatalf("vault alias inventory=%d %v", st, aliasBody)
	}

	// A principal with vault/read only at vault-a's resource scope sees only
	// that resource vault, with full per-vault permissions, and is denied on
	// the other vaults and platform detail.
	scopedToken := newUserToken(t, e, "vault-a-scoped", "contributor", "resource", vaultA)
	st, scopedBody, _ := e.do("GET", base+"?limit=50", scopedToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("scoped inventory=%d %v", st, scopedBody)
	}
	scopedItems, _ := scopedBody["items"].([]any)
	if len(scopedItems) != 1 || scopedItems[0].(map[string]any)["uid"] != vaultA {
		t.Fatalf("scoped inventory items=%v", scopedBody)
	}
	scopedPerms, _ := scopedItems[0].(map[string]any)["permissions"].(map[string]any)
	if scopedPerms["read"] != true || scopedPerms["write"] != true || scopedPerms["reveal"] != true {
		t.Fatalf("scoped perms=%v", scopedPerms)
	}
	if st, _, _ := e.do("GET", base+"/"+platformUID, scopedToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("scoped platform detail=%d want 403", st)
	}
	if st, _, _ := e.do("GET", base+"/"+vaultA, scopedToken, nil, nil); st != http.StatusOK {
		t.Fatalf("scoped own detail=%d want 200", st)
	}

	// A user without any vault permission gets 403 on inventory and detail.
	if err := e.st.CreateRoleDefinitionForTenant(ctx, e.ten.UID, domain.RoleDefinition{
		Name: "no-vault", Permissions: []string{"resources/read"},
	}); err != nil {
		t.Fatal(err)
	}
	noVaultToken := newUserToken(t, e, "no-vault-user", "no-vault", "tenant", e.ten.UID)
	if st, _, _ := e.do("GET", base, noVaultToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("no-vault inventory=%d want 403", st)
	}
	if st, _, _ := e.do("GET", base+"/"+vaultA, noVaultToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("no-vault detail=%d want 403", st)
	}
	if st, _, _ := e.do("GET", base+"/"+platformUID+"/versions", noVaultToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("no-vault versions=%d want 403", st)
	}

	// Audit never contains any of the secret values.
	events, err := e.st.ListAudit(ctx, e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	for _, value := range []string{platformSecret, resourceSecret, internalSecret} {
		if strings.Contains(auditJSON, value) {
			t.Fatalf("audit leaked secret value %q", value)
		}
	}
}

// TestPlatformVaultLegacyEntryNamesWorkThroughUnifiedAPIAndStrictAzureNames
// covers legacy /vault/sets entry names (api_key, client_secret, db.password)
// through the unified Azure-compatible endpoints used by VaultScreen: list,
// reveal, rotation (PUT) and delete must work for platform vaults, while
// resource vaults keep the strict Azure name grammar.
func TestPlatformVaultLegacyEntryNamesWorkThroughUnifiedAPIAndStrictAzureNames(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	const (
		apiV1    = "legacy-api-key-v1"
		apiV2    = "legacy-api-key-v2"
		clientV1 = "legacy-client-secret-v1"
		dbV1     = "legacy-db-password-v1"
	)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/vault/sets", e.ownerToken, map[string]any{
		"name": "platform-legacy",
		"entries": map[string]string{
			"api_key":       apiV1,
			"client_secret": clientV1,
			"db.password":   dbV1,
		},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("create legacy platform vault=%d %v", st, created)
	}
	uid := created["uid"].(string)
	base := "/api/v1/keyvault/platform-legacy"

	// List metadata via the Azure-compatible unified path: all legacy names
	// appear and no value leaks.
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list legacy secrets=%d body=%s", st, raw)
	}
	for _, value := range []string{apiV1, clientV1, dbV1} {
		if strings.Contains(string(raw), value) {
			t.Fatalf("legacy secret list leaked %q: %s", value, raw)
		}
	}
	list := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(list.Value) != 3 {
		t.Fatalf("legacy secret list len=%d body=%s", len(list.Value), raw)
	}

	// Reveal api_key through the unified path (owner allowed, reader denied).
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/api_key?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), apiV1) {
		t.Fatalf("reader reveal api_key=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/api_key?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != apiV1 {
		t.Fatalf("owner reveal api_key=%d body=%s", st, raw)
	}
	bundleV1 := keyVaultDecode[keyvault.SecretBundle](t, raw)

	// Rotate api_key through PUT (new secret version) and verify versions.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/api_key?api-version=7.4", e.ownerToken, map[string]any{"value": apiV2}, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != apiV2 {
		t.Fatalf("owner rotate api_key=%d body=%s", st, raw)
	}
	bundleV2 := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if bundleV1.ID == bundleV2.ID {
		t.Fatalf("rotation did not create a new version: %s", bundleV2.ID)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/api_key/versions?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), apiV1) || strings.Contains(string(raw), apiV2) {
		t.Fatalf("api_key versions=%d body=%s", st, raw)
	}
	versions := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(versions.Value) != 2 {
		t.Fatalf("api_key versions len=%d body=%s", len(versions.Value), raw)
	}

	// The /vault/sets facade observes the same rotated value and unchanged peers.
	st, revealed, _ := e.do("POST", "/api/v1/tenants/acme/vault/sets/"+uid+"/reveal", e.ownerToken, nil, nil)
	entries, _ := revealed["entries"].(map[string]any)
	if st != http.StatusOK || entries["api_key"] != apiV2 || entries["client_secret"] != clientV1 || entries["db.password"] != dbV1 {
		t.Fatalf("facade reveal after unified rotate=%d %v", st, revealed)
	}

	// Delete the legacy entry through the unified path; peers remain intact.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodDelete, base+"/secrets/api_key?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("delete api_key=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/api_key?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusNotFound || strings.Contains(string(raw), apiV2) {
		t.Fatalf("get deleted api_key=%d body=%s", st, raw)
	}
	st, revealed, _ = e.do("POST", "/api/v1/tenants/acme/vault/sets/"+uid+"/reveal", e.ownerToken, nil, nil)
	entries, _ = revealed["entries"].(map[string]any)
	if st != http.StatusOK || entries["api_key"] != nil || entries["client_secret"] != clientV1 || entries["db.password"] != dbV1 {
		t.Fatalf("facade reveal after unified delete=%d %v", st, revealed)
	}

	// Resource vaults keep strict Azure validation for non-Azure names.
	vaultA, _, _ := createKeyVaultResourceStore(t, e, "strict-vault")
	strictBase := "/api/v1/keyvault/strict-vault"
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, strictBase+"/secrets/api_key?api-version=7.4", e.ownerToken, map[string]any{"value": "strict-secret-value"}, nil)
	if st != http.StatusBadRequest || strings.Contains(string(raw), "strict-secret-value") {
		t.Fatalf("resource vault accepted invalid Azure name=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, strictBase+"/secrets/api_key?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusBadRequest || strings.Contains(string(raw), "strict-secret-value") {
		t.Fatalf("resource vault read invalid name=%d body=%s", st, raw)
	}
	if st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, strictBase+"/secrets/api-key?api-version=7.4", e.ownerToken, map[string]any{"value": "strict-valid-value"}, nil); st != http.StatusOK {
		t.Fatalf("resource vault valid name=%d body=%s", st, raw)
	}
	if got, err := e.sec.Reveal(ctx, e.ten.UID, "secret://"+vaultA+"/api-key"); err != nil || string(got) != "strict-valid-value" {
		t.Fatalf("strict vault ref reveal=%q err=%v", got, err)
	}

	// Audit never contains any legacy secret value.
	events, err := e.st.ListAudit(ctx, e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	for _, value := range []string{apiV1, apiV2, clientV1, dbV1, "strict-secret-value", "strict-valid-value"} {
		if strings.Contains(auditJSON, value) {
			t.Fatalf("audit leaked %q", value)
		}
	}
}
