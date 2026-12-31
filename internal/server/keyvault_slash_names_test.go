package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/keyvault"
)

func TestPlatformSlashSecretNamesAddressableThroughUnifiedAPI(t *testing.T) {
	e := newEnv(t)
	const (
		slashName = "shared-services/meet/meetings/m1/metadata"
		peerName  = "platform/chat/backend-token"
		valueV1   = "slash-platform-secret-v1"
		valueV2   = "slash-platform-secret-v2"
	)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/vault/sets", e.ownerToken, map[string]any{
		"name": "platform-slash",
		"entries": map[string]string{
			slashName: valueV1,
			peerName:  "peer-secret-value",
		},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("create platform vault=%d %v", st, created)
	}
	uid := created["uid"].(string)
	base := "/api/v1/keyvault/platform-slash"
	encName := url.PathEscape(slashName)

	// List exposes explicit full names and never values.
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), valueV1) || strings.Contains(string(raw), "peer-secret-value") {
		t.Fatalf("slash list=%d body=%s", st, raw)
	}
	list := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(list.Value) != 2 {
		t.Fatalf("slash list=%s", raw)
	}
	foundSlash, foundPeer := false, false
	for _, item := range list.Value {
		if item.Name == slashName {
			foundSlash = true
			if !strings.Contains(item.ID, "%2F") {
				t.Fatalf("slash secret ID did not encode name segment: %+v", item)
			}
		}
		if item.Name == peerName {
			foundPeer = true
		}
	}
	if !foundSlash || !foundPeer {
		t.Fatalf("slash secrets missing explicit full names in list: %s", raw)
	}

	// Reveal by encoded slash path (reader denied, owner allowed, no leak).
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/"+encName+"?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), valueV1) {
		t.Fatalf("reader slash reveal=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/"+encName+"?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("owner slash reveal=%d body=%s", st, raw)
	}
	bundle := keyVaultDecode[keyvault.SecretBundle](t, raw)
	if bundle.Value != valueV1 || bundle.Name != slashName || !strings.Contains(bundle.ID, "%2F") {
		t.Fatalf("slash reveal bundle=%+v raw=%s", bundle, raw)
	}

	// PATCH metadata and rotate (PUT) through encoded slash path.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPatch, base+"/secrets/"+encName+"?api-version=7.4", e.ownerToken, map[string]any{
		"contentType": "text/plain", "tags": map[string]string{"kind": "meeting"},
	}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), valueV1) {
		t.Fatalf("slash patch=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/"+encName+"?api-version=7.4", e.ownerToken, map[string]any{"value": valueV2}, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != valueV2 {
		t.Fatalf("slash rotate=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/"+encName+"/versions?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), valueV1) || strings.Contains(string(raw), valueV2) {
		t.Fatalf("slash versions=%d body=%s", st, raw)
	}
	versions := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(versions.Value) != 2 || versions.Value[0].Name != slashName {
		t.Fatalf("slash versions=%s", raw)
	}
	// The platform facade sees the rotated slash entry and bumps vault version.
	st, revealed, _ := e.do("POST", "/api/v1/tenants/acme/vault/sets/"+uid+"/reveal", e.ownerToken, nil, nil)
	entries, _ := revealed["entries"].(map[string]any)
	if st != http.StatusOK || entries[slashName] != valueV2 || entries[peerName] != "peer-secret-value" {
		t.Fatalf("facade slash reveal=%d %v", st, revealed)
	}
	st, detail, _ := e.do("GET", "/api/v1/tenants/acme/keyvault/vaults/"+uid, e.ownerToken, nil, nil)
	// PATCH metadata and PUT rotation each bump the platform vault version.
	if st != http.StatusOK || detail["version"].(float64) != 3 {
		t.Fatalf("platform vault version after Azure patch/rotate=%d %v", st, detail)
	}

	// Delete through encoded slash path; peer remains.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodDelete, base+"/secrets/"+encName+"?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), valueV2) {
		t.Fatalf("slash delete=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/"+encName+"?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("slash reveal after delete=%d body=%s", st, raw)
	}
	st, revealed, _ = e.do("POST", "/api/v1/tenants/acme/vault/sets/"+uid+"/reveal", e.ownerToken, nil, nil)
	entries, _ = revealed["entries"].(map[string]any)
	if st != http.StatusOK || entries[slashName] != nil || entries[peerName] != "peer-secret-value" {
		t.Fatalf("facade reveal after slash delete=%d %v", st, revealed)
	}
	st, detail, _ = e.do("GET", "/api/v1/tenants/acme/keyvault/vaults/"+uid, e.ownerToken, nil, nil)
	if st != http.StatusOK || detail["version"].(float64) != 4 {
		t.Fatalf("platform vault version after Azure delete=%d %v", st, detail)
	}

	// Path traversal and invalid version tokens are rejected without leaks.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/"+url.PathEscape("../escape")+"?api-version=7.4", e.ownerToken, map[string]any{"value": "escape-value"}, nil)
	if st < http.StatusBadRequest || strings.Contains(string(raw), "escape-value") {
		t.Fatalf("path traversal accepted=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/api-key/"+url.PathEscape("../bad")+"?api-version=7.4", e.ownerToken, nil, nil)
	if st < http.StatusBadRequest {
		t.Fatalf("invalid version token accepted=%d body=%s", st, raw)
	}
}

func TestInternalSlashSecretNamesAddressableThroughUnifiedAPI(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	const (
		name  = "meet/meetings/m2/metadata"
		value = "internal-slash-secret-value"
		rotV  = "internal-slash-secret-rotated"
	)
	if _, err := e.sec.Put(ctx, e.ten.UID, "", "secret://shared-services/"+name, []byte(value)); err != nil {
		t.Fatal(err)
	}
	st, inventory, _ := e.do("GET", "/api/v1/tenants/acme/keyvault/vaults?limit=50", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("inventory=%d %v", st, inventory)
	}
	var vaultUID string
	for _, raw := range inventory["items"].([]any) {
		item := raw.(map[string]any)
		if item["kind"] == "internal" && item["namespace"] == "shared-services" {
			vaultUID = item["uid"].(string)
		}
	}
	if vaultUID == "" {
		t.Fatalf("internal vault missing: %v", inventory)
	}
	base := "/api/v1/keyvault/" + vaultUID
	encName := url.PathEscape(name)
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), value) {
		t.Fatalf("internal list=%d body=%s", st, raw)
	}
	list := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(list.Value) != 1 || list.Value[0].Name != name || !strings.Contains(list.Value[0].ID, "%2F") {
		t.Fatalf("internal list names=%s", raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/"+encName+"?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != value {
		t.Fatalf("internal reveal=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/"+encName+"?api-version=7.4", e.readerToken, nil, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), value) {
		t.Fatalf("internal reader reveal=%d body=%s", st, raw)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/"+encName+"?api-version=7.4", e.ownerToken, map[string]any{"value": rotV}, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != rotV {
		t.Fatalf("internal slash rotate=%d body=%s", st, raw)
	}
	if got, err := e.sec.Reveal(ctx, e.ten.UID, "secret://shared-services/"+name); err != nil || string(got) != rotV {
		t.Fatalf("secret ref after internal rotate=%q err=%v", got, err)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodDelete, base+"/secrets/"+encName+"?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), rotV) {
		t.Fatalf("internal slash delete=%d body=%s", st, raw)
	}
	if _, err := e.sec.Reveal(ctx, e.ten.UID, "secret://shared-services/"+name); err == nil {
		t.Fatal("internal slash secret still resolves after delete")
	}

	// Resource vaults preserve strict Azure name grammar (slashes rejected).
	vaultA, _, _ := createKeyVaultResourceStore(t, e, "strict-slash")
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, "/api/v1/keyvault/strict-slash/secrets/"+url.PathEscape(name)+"?api-version=7.4", e.ownerToken, map[string]any{"value": "strict-slash-value"}, nil)
	if st != http.StatusBadRequest || strings.Contains(string(raw), "strict-slash-value") {
		t.Fatalf("resource vault accepted slash secret=%d body=%s", st, raw)
	}
	if got, err := e.sec.Reveal(ctx, e.ten.UID, "secret://"+vaultA+"/"+name); err == nil {
		t.Fatalf("resource slash secret unexpectedly stored: %q", got)
	}
}
