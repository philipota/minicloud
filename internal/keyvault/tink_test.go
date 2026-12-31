package keyvault

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepositoryWritesTinkEnvelopesForSecretsAndKeyMaterial(t *testing.T) {
	repo, st, sec, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	value := "tink-repository-secret"
	if _, err := repo.PutSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "db-pass", SecretSetParameters{Value: &value}); err != nil {
		t.Fatal(err)
	}
	secretRow, err := st.GetSecretForTenant(ctx, tenant, currentRef(vaultUID, "db-pass"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(secretRow.Ciphertext), "mc-enc:v2:secrets:") {
		t.Fatalf("repository secret row is not a Tink envelope: %q", secretRow.Ciphertext)
	}
	if len(secretRow.Nonce) != 0 {
		t.Fatalf("repository secret row nonce len=%d want 0", len(secretRow.Nonce))
	}

	bundle, err := repo.PutKeyVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "kek", KeyCreateParameters{Kty: "oct", KeySize: 256})
	if err != nil {
		t.Fatal(err)
	}
	version := versionOf(bundle.Key.Kid)
	materialRow, err := st.GetSecretForTenant(ctx, tenant, keyMaterialRef(vaultUID, "kek", version))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(materialRow.Ciphertext), "mc-enc:v2:secrets:") {
		t.Fatalf("key material row is not a Tink envelope: %q", materialRow.Ciphertext)
	}
	material, err := sec.RevealDirect(ctx, tenant, keyMaterialRef(vaultUID, "kek", version))
	if err != nil || len(material) != 32 {
		t.Fatalf("key material len=%d err=%v", len(material), err)
	}
}

func TestEncryptedSecretBackendMigratesLegacyEntriesToTink(t *testing.T) {
	ctx := context.Background()
	key := testPersistenceKey(t)
	path := filepath.Join(t.TempDir(), "secrets.json")
	legacy := encryptedSecretFile{
		Version:   persistenceVersionLegacy,
		Algorithm: persistenceAlgorithmLegacy,
		Entries: []encryptedSecretEntry{{
			VaultURL: testVaultURL, Name: "db-pass", Version: "v1",
			Nonce:      "MDEyMzQ1Njc4OTo7",
			Ciphertext: "byL9J6JoyBwPCr41ub6KIE+lgewx314SGUcK/Ihb0w5nyzW2",
		}},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	backend, err := NewEncryptedFileSecretBackend(path, key)
	if err != nil {
		t.Fatal(err)
	}
	legacyRef := SecretRef{VaultURL: testVaultURL, Name: "db-pass", Version: "v1"}
	if got, err := backend.GetSecret(ctx, legacyRef); err != nil || got != "legacy-backend-value" {
		t.Fatalf("legacy get=%q err=%v", got, err)
	}
	newRef := SecretRef{VaultURL: testVaultURL, Name: "api-key", Version: "v2"}
	if err := backend.PutSecret(ctx, newRef, "new-backend-value"); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored encryptedSecretFile
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Version != persistenceVersion || stored.Algorithm != persistenceAlgorithm || stored.Keyset == "" {
		t.Fatalf("stored file header=%+v", stored)
	}
	foundNew := false
	for _, entry := range stored.Entries {
		if entry.Name == "api-key" {
			foundNew = true
			if entry.Format != "tink" {
				t.Fatalf("new entry format=%q want tink", entry.Format)
			}
			decoded, err := base64.RawStdEncoding.DecodeString(entry.Ciphertext)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(decoded), "mc-enc:v2:keyvault-secrets:") {
				t.Fatalf("new entry is not a Tink envelope: %q", decoded)
			}
		}
	}
	if !foundNew {
		t.Fatal("new entry missing from file")
	}
	reloaded, err := NewEncryptedFileSecretBackend(path, key)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reloaded.GetSecret(ctx, legacyRef); err != nil || got != "legacy-backend-value" {
		t.Fatalf("reloaded legacy=%q err=%v", got, err)
	}
	if got, err := reloaded.GetSecret(ctx, newRef); err != nil || got != "new-backend-value" {
		t.Fatalf("reloaded new=%q err=%v", got, err)
	}
}
