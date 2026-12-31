package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/store"
)

// TestVaultSetFacadeBackedByUnifiedKeyVaultAndAzureAPI verifies that
// /vault/sets is a compatibility facade over the unified KeyVault model: no
// legacy vault_sets row is written, Azure-compatible paths read the same
// platform vault and versioned secrets, secret:// refs resolve, RBAC/audit are
// enforced and no secret value leaks in lists, metadata, audit or errors.
func TestVaultSetFacadeBackedByUnifiedKeyVaultAndAzureAPI(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	base := "/api/v1/tenants/acme/vault/sets"
	const (
		secretV1 = "platform-super-secret-v1"
		secretV2 = "platform-super-secret-v2"
	)

	st, created, hdr := e.do("POST", base, e.ownerToken, map[string]any{
		"name": "platform-gh",
		"entries": map[string]string{
			"username": "alice",
			"password": secretV1,
		},
	}, nil)
	if st != http.StatusCreated || hdr.Get("ETag") != `"1"` {
		t.Fatalf("create=%d %v etag=%q", st, created, hdr.Get("ETag"))
	}
	if strings.Contains(mustJSON(created), secretV1) {
		t.Fatalf("create response leaked value: %v", created)
	}
	uid := created["uid"].(string)
	setPath := base + "/" + uid

	// No duplicate legacy storage: the old vault_sets table must stay empty.
	if _, err := e.st.GetVaultSet(ctx, e.ten.UID, uid); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("legacy vault_sets row unexpectedly written: err=%v", err)
	}
	repo, err := e.srv.ensureKeyVaultRepo()
	if err != nil {
		t.Fatal(err)
	}
	vaults, err := repo.ListVaults(ctx, e.ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	foundPlatform := false
	for _, v := range vaults {
		if v.UID == uid && v.Kind == keyvault.VaultKindPlatform && v.Name == "platform-gh" {
			foundPlatform = true
		}
	}
	if !foundPlatform {
		t.Fatalf("platform vault missing from unified registry: %+v", vaults)
	}
	metaItems, err := repo.ListSecrets(ctx, e.ten.UID, uid, "platform-gh", "https://vault.test")
	if err != nil || len(metaItems) != 2 {
		t.Fatalf("unified secret metadata=%+v err=%v", metaItems, err)
	}
	if strings.Contains(mustJSON(metaItems), secretV1) {
		t.Fatalf("secret metadata leaked value")
	}

	// Azure-compatible API resolves the platform vault by name and its
	// versioned secrets through the same unified repository.
	azureBase := "/api/v1/keyvault/platform-gh"
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodGet, azureBase+"/secrets/password?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != secretV1 {
		t.Fatalf("azure get=%d body=%s", st, raw)
	}
	bundleV1 := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if !strings.Contains(bundleV1.ID, "/api/v1/keyvault/platform-gh/secrets/password/") {
		t.Fatalf("bad azure id: %s", bundleV1.ID)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, azureBase+"/secrets?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), secretV1) {
		t.Fatalf("azure list=%d body=%s", st, raw)
	}
	list := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(list.Value) != 2 {
		t.Fatalf("azure list len=%d body=%s", len(list.Value), raw)
	}
	// Reader has vault/read but not vault/reveal: reveal denied without leak.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, azureBase+"/secrets/password?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), secretV1) {
		t.Fatalf("reader azure reveal=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, azureBase+"/secrets/other?api-version=7.4", e.readerToken, map[string]any{"value": "reader-value"}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "reader-value") {
		t.Fatalf("reader azure write=%d body=%s", st, raw)
	}

	// secret:// refs resolve by vault UID and vault name through the facade.
	if plain, err := e.sec.Reveal(ctx, e.ten.UID, "secret://"+uid+"/password"); err != nil || string(plain) != secretV1 {
		t.Fatalf("ref by uid=%q err=%v", plain, err)
	}
	if plain, err := e.sec.Reveal(ctx, e.ten.UID, "secret://platform-gh/password"); err != nil || string(plain) != secretV1 {
		t.Fatalf("ref by vault name=%q err=%v", plain, err)
	}
	if v, _, _, err := revealProjectionRef(ctx, e.sec, e.ten.UID, "secret://"+uid+"/password", ""); err != nil || v != secretV1 {
		t.Fatalf("projection reveal=%q err=%v", v, err)
	}

	// Alias update/reveal/rotate/versions/delete remain compatible.
	st, updated, hdr := e.do("PUT", setPath, e.ownerToken, map[string]any{
		"name":    "platform-gh-renamed",
		"entries": map[string]string{"password": secretV2},
	}, map[string]string{"If-Match": `"1"`})
	if st != http.StatusOK || updated["version"].(float64) != 2 || updated["entryCount"].(float64) != 1 || hdr.Get("ETag") != `"2"` {
		t.Fatalf("update=%d %v etag=%q", st, updated, hdr.Get("ETag"))
	}
	st, revealed, _ := e.do("POST", setPath+"/reveal", e.ownerToken, nil, nil)
	entries, _ := revealed["entries"].(map[string]any)
	if st != http.StatusOK || entries["password"] != secretV2 || entries["username"] != nil {
		t.Fatalf("reveal after update=%d %v", st, revealed)
	}
	if _, err := e.sec.Reveal(ctx, e.ten.UID, "secret://"+uid+"/username"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("removed entry still resolves: %v", err)
	}
	// Azure paths follow the rename and updated value.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, "/api/v1/keyvault/platform-gh-renamed/secrets/password?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != secretV2 {
		t.Fatalf("azure renamed get=%d body=%s", st, raw)
	}
	// The old vault name no longer resolves the renamed platform vault.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, "/api/v1/keyvault/platform-gh/secrets/password?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusNotFound || strings.Contains(string(raw), secretV2) {
		t.Fatalf("azure old name get=%d body=%s", st, raw)
	}

	st, rotated, hdr := e.do("POST", setPath+"/rotate", e.ownerToken, nil, map[string]string{"If-Match": `"2"`})
	if st != http.StatusOK || rotated["version"].(float64) != 3 || rotated["keyVersion"].(float64) != 2 || hdr.Get("ETag") != `"3"` {
		t.Fatalf("rotate=%d %v", st, rotated)
	}
	if rotated["keyFingerprint"] == updated["keyFingerprint"] {
		t.Fatalf("fingerprint did not change on rotate")
	}
	st, versions, _ := e.do("GET", setPath+"/versions", e.readerToken, nil, nil)
	items, _ := versions["items"].([]any)
	if st != http.StatusOK || len(items) != 3 || items[0].(map[string]any)["reason"] != "rotate" || strings.Contains(mustJSON(versions), secretV2) {
		t.Fatalf("versions=%d %v", st, versions)
	}
	// Rotation produces a new secret version, not a duplicate storage row.
	secretVersions, err := repo.ListSecretVersions(ctx, e.ten.UID, uid, "platform-gh-renamed", "https://vault.test", "password")
	if err != nil || len(secretVersions) < 2 {
		t.Fatalf("versioned password secrets=%d err=%v", len(secretVersions), err)
	}

	// Audit and list responses never contain secret values.
	events, err := e.st.ListAudit(ctx, e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	if strings.Contains(auditJSON, secretV1) || strings.Contains(auditJSON, secretV2) {
		t.Fatalf("audit leaked secret value: %s", auditJSON)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, "/api/v1/keyvault/platform-gh-renamed/secrets?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), secretV2) {
		t.Fatalf("azure list leaked value: %d %s", st, raw)
	}

	if st, _, _ := e.do("DELETE", setPath, e.ownerToken, nil, map[string]string{"If-Match": `"3"`}); st != http.StatusNoContent {
		t.Fatalf("delete=%d", st)
	}
	if st, _, _ := e.do("GET", setPath, e.ownerToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("get after delete=%d", st)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, "/api/v1/keyvault/platform-gh-renamed/secrets/password?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusNotFound || strings.Contains(string(raw), secretV2) {
		t.Fatalf("azure get after delete=%d body=%s", st, raw)
	}
	if _, err := e.sec.Reveal(ctx, e.ten.UID, "secret://"+uid+"/password"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ref still resolves after delete: %v", err)
	}
}

func TestSecretsServiceUsesUnifiedRepository(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	const ref = "secret://res-internal/app-password"
	if _, err := e.sec.Put(ctx, e.ten.UID, "res-internal", ref, []byte("internal-v1")); err != nil {
		t.Fatal(err)
	}
	repo, err := e.srv.ensureKeyVaultRepo()
	if err != nil {
		t.Fatal(err)
	}
	vaults, err := repo.ListVaults(ctx, e.ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	var internalVault *keyvault.VaultRecord
	for i := range vaults {
		if vaults[i].Kind == keyvault.VaultKindInternal && vaults[i].Namespace == "res-internal" {
			internalVault = &vaults[i]
		}
	}
	if internalVault == nil {
		t.Fatalf("internal vault missing from unified registry: %+v", vaults)
	}
	got, err := repo.GetSecretVersion(ctx, e.ten.UID, internalVault.UID, internalVault.Name, "https://vault.test", "app-password", "")
	if err != nil || got.Value != "internal-v1" {
		t.Fatalf("unified secret=%+v err=%v", got, err)
	}
	if _, err := e.sec.Rotate(ctx, e.ten.UID, ref, []byte("internal-v2")); err != nil {
		t.Fatal(err)
	}
	versions, err := repo.ListSecretVersions(ctx, e.ten.UID, internalVault.UID, internalVault.Name, "https://vault.test", "app-password")
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions=%d err=%v", len(versions), err)
	}
	got, err = repo.GetSecretVersion(ctx, e.ten.UID, internalVault.UID, internalVault.Name, "https://vault.test", "app-password", "")
	if err != nil || got.Value != "internal-v2" {
		t.Fatalf("rotated unified secret=%+v err=%v", got, err)
	}
	if raw := mustJSON(vaults); strings.Contains(raw, "internal-v1") || strings.Contains(raw, "internal-v2") {
		t.Fatalf("vault metadata leaked secret value: %s", raw)
	}
}
