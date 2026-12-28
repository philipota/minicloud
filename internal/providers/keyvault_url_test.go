package providers

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestKeyVaultOutputsPublicAPIAndPortalURLs(t *testing.T) {
	_, rsvc, _, _, _ := setup(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bootstrap.json"), []byte(`{"publicUrl":"https://minicloud.example.test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	provRaw, ok := rsvc.Provider("security", "keyvault")
	if !ok {
		t.Fatal("keyvault provider absent")
	}
	kv, ok := provRaw.(*keyVaultProvider)
	if !ok {
		t.Fatalf("provider=%T", provRaw)
	}
	kv.stateDir = dir
	r := domain.Resource{
		UID: "vault-url-uid", Name: "secrets", Provider: "security", Type: "keyvault",
		TenantUID: "t1", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
	}
	status, out, refs, err := kv.Apply(context.Background(), domain.Operation{UID: "op-vault-url"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("apply status=%+v err=%v", status, err)
	}
	if out["vaultUri"] != "https://minicloud.example.test/api/v1/keyvault/secrets" {
		t.Fatalf("vaultUri=%v", out["vaultUri"])
	}
	if out["vaultPortalUrl"] != "https://minicloud.example.test/vault" {
		t.Fatalf("vaultPortalUrl=%v", out["vaultPortalUrl"])
	}
	r.Outputs, r.SecretRefs = out, refs
	out, refs = doProviderAction(t, context.Background(), kv, domain.Operation{UID: "op-vault-put"}, r, "put-secret", map[string]any{"name": "token", "value": "secret"})
	if out["vaultUri"] != "https://minicloud.example.test/api/v1/keyvault/secrets" || out["vaultPortalUrl"] != "https://minicloud.example.test/vault" {
		t.Fatalf("action outputs=%v refs=%v", out, refs)
	}
}
