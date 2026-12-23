package keyvault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testPersistenceKey(t *testing.T) []byte {
	t.Helper()
	key := bytes.Repeat([]byte{0x5a}, 32)
	return key
}

func TestEncryptedSecretBackendRoundTripAndReload(t *testing.T) {
	ctx := context.Background()
	key := testPersistenceKey(t)
	path := filepath.Join(t.TempDir(), "vault-state", "secrets.json")

	backend, err := NewEncryptedFileSecretBackend(path, key)
	if err != nil {
		t.Fatalf("NewEncryptedFileSecretBackend: %v", err)
	}
	if backend.Path() != path {
		t.Fatalf("Path=%q", backend.Path())
	}
	ref1 := SecretRef{VaultURL: testVaultURL, Name: "db-password", Version: "v1"}
	ref2 := SecretRef{VaultURL: testVaultURL, Name: "api-key", Version: "v2"}
	const value1 = "roundtrip-secret-value-one"
	const value2 = "roundtrip-secret-value-two"

	if err := backend.PutSecret(ctx, ref1, value1); err != nil {
		t.Fatalf("PutSecret ref1: %v", err)
	}
	if err := backend.PutSecret(ctx, ref2, value2); err != nil {
		t.Fatalf("PutSecret ref2: %v", err)
	}
	if backend.Len() != 2 {
		t.Fatalf("Len=%d want 2", backend.Len())
	}
	// Updating an existing version must replace the ciphertext.
	const value1b = "roundtrip-secret-value-one-updated"
	if err := backend.PutSecret(ctx, ref1, value1b); err != nil {
		t.Fatalf("PutSecret ref1 update: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	for _, forbidden := range []string{value1, value1b, value2, "roundtrip-secret"} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatalf("encrypted store leaked plaintext %q: %s", forbidden, raw)
		}
	}
	if bytes.Contains(raw, key) {
		t.Fatalf("encrypted store leaked the master key")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat store: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("store mode = %o want 0600", perm)
	}
	var envelope encryptedSecretFile
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("store is not JSON envelope: %v", err)
	}
	if envelope.Version != persistenceVersion || envelope.Algorithm != persistenceAlgorithm {
		t.Fatalf("envelope header = %+v", envelope)
	}
	if len(envelope.Entries) != 2 {
		t.Fatalf("entries = %d want 2", len(envelope.Entries))
	}

	got, err := backend.GetSecret(ctx, ref1)
	if err != nil || got != value1b {
		t.Fatalf("GetSecret ref1 = %q, %v", got, err)
	}
	got, err = backend.GetSecret(ctx, ref2)
	if err != nil || got != value2 {
		t.Fatalf("GetSecret ref2 = %q, %v", got, err)
	}

	// A fresh backend reloads the file and sees the versioned values.
	reloaded, err := NewEncryptedFileSecretBackend(path, key)
	if err != nil {
		t.Fatalf("reload backend: %v", err)
	}
	if reloaded.Len() != 2 {
		t.Fatalf("reloaded Len=%d want 2", reloaded.Len())
	}
	if got, err := reloaded.GetSecret(ctx, ref1); err != nil || got != value1b {
		t.Fatalf("reloaded GetSecret ref1 = %q, %v", got, err)
	}
	refs := reloaded.Refs()
	if len(refs) != 2 || refs[0].Name != "api-key" || refs[1].Name != "db-password" {
		t.Fatalf("Refs=%+v", refs)
	}

	if err := reloaded.DeleteSecret(ctx, ref1); err != nil {
		t.Fatalf("DeleteSecret: %v", err)
	}
	if _, err := reloaded.GetSecret(ctx, ref1); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("deleted GetSecret err=%v want ErrSecretNotFound", err)
	}
	if err := reloaded.DeleteSecret(ctx, ref1); err != nil {
		t.Fatalf("idempotent DeleteSecret: %v", err)
	}
	again, err := NewEncryptedFileSecretBackend(path, key)
	if err != nil {
		t.Fatalf("reload after delete: %v", err)
	}
	if again.Len() != 1 {
		t.Fatalf("Len after delete=%d want 1", again.Len())
	}
	if got, err := again.GetSecret(ctx, ref2); err != nil || got != value2 {
		t.Fatalf("ref2 after delete = %q, %v", got, err)
	}

	// Reload() picks up changes made by another backend instance.
	if err := backend.PutSecret(ctx, ref1, "third-secret-value"); err != nil {
		t.Fatalf("PutSecret ref1 again: %v", err)
	}
	if err := again.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if got, err := again.GetSecret(ctx, ref1); err != nil || got != "third-secret-value" {
		t.Fatalf("GetSecret after Reload = %q, %v", got, err)
	}
}

func TestEncryptedSecretBackendRejectsWrongKeyAndTampering(t *testing.T) {
	ctx := context.Background()
	key := testPersistenceKey(t)
	path := filepath.Join(t.TempDir(), "secrets.json")
	backend, err := NewEncryptedFileSecretBackend(path, key)
	if err != nil {
		t.Fatal(err)
	}
	ref := SecretRef{VaultURL: testVaultURL, Name: "token", Version: "v1"}
	const secretValue = "tamper-detection-secretValue-value"
	if err := backend.PutSecret(ctx, ref, secretValue); err != nil {
		t.Fatal(err)
	}

	wrongKey := bytes.Repeat([]byte{0x7b}, 32)
	wrong, err := NewEncryptedSecretBackend(wrongKey, path)
	if err != nil {
		t.Fatalf("open with wrong key: %v", err)
	}
	if _, err := wrong.GetSecret(ctx, ref); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("wrong-key GetSecret err=%v want ErrCorruptStore", err)
	} else if strings.Contains(err.Error(), secretValue) {
		t.Fatalf("error leaked secretValue: %v", err)
	}

	// Tamper with the ciphertext on disk.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var envelope encryptedSecretFile
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	ct := []byte(envelope.Entries[0].Ciphertext)
	if ct[0] == 'A' {
		ct[0] = 'B'
	} else {
		ct[0] = 'A'
	}
	envelope.Entries[0].Ciphertext = string(ct)
	tamperedRaw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, tamperedRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	tampered, err := NewEncryptedFileSecretBackend(path, key)
	if err != nil {
		t.Fatalf("open tampered: %v", err)
	}
	if _, err := tampered.GetSecret(ctx, ref); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("tampered GetSecret err=%v want ErrCorruptStore", err)
	} else if strings.Contains(err.Error(), secretValue) {
		t.Fatalf("tampered error leaked secretValue: %v", err)
	}

	// Corrupt JSON fails closed.
	if err := os.WriteFile(path, []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEncryptedFileSecretBackend(path, key); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("corrupt file err=%v want ErrCorruptStore", err)
	}

	if _, err := NewEncryptedSecretBackend(make([]byte, 31), ""); !errors.Is(err, ErrInvalidMasterKey) {
		t.Fatalf("short key err=%v want ErrInvalidMasterKey", err)
	}
	if _, err := NewEncryptedFileSecretBackend("", key); err == nil {
		t.Fatalf("empty path should fail")
	}
}

func TestEncryptedSecretBackendMemoryAndRedaction(t *testing.T) {
	ctx := context.Background()
	key := testPersistenceKey(t)
	backend, err := NewInMemoryEncryptedSecretBackend(key)
	if err != nil {
		t.Fatal(err)
	}
	ref := SecretRef{VaultURL: testVaultURL, Name: "redact-me", Version: "v1"}
	const secretValue = "do-not-print-this-secretValue"
	if err := backend.PutSecret(ctx, ref, secretValue); err != nil {
		t.Fatal(err)
	}
	for _, rendered := range []string{
		fmt.Sprint(backend),
		fmt.Sprintf("%+v", backend),
		fmt.Sprintf("%#v", backend),
	} {
		if strings.Contains(rendered, secretValue) || strings.Contains(rendered, fmt.Sprintf("%x", key)) {
			t.Fatalf("backend formatting leaked sensitive data: %s", rendered)
		}
		if !strings.Contains(rendered, "redacted") {
			t.Fatalf("backend formatting should be marked redacted: %s", rendered)
		}
	}
	version := PersistedSecretVersion{Name: "redact-me", Version: "v1", Value: secretValue, Enabled: true}
	for _, rendered := range []string{
		fmt.Sprint(version),
		fmt.Sprintf("%+v", version),
		fmt.Sprintf("%#v", version),
	} {
		if strings.Contains(rendered, secretValue) {
			t.Fatalf("version formatting leaked secretValue: %s", rendered)
		}
		if !strings.Contains(rendered, "<redacted>") {
			t.Fatalf("version formatting not marked redacted: %s", rendered)
		}
	}
	snapshot := SecretSnapshot{Version: 1, Secrets: []PersistedSecretVersion{version}}
	if rendered := fmt.Sprintf("%v %#v", snapshot, snapshot); strings.Contains(rendered, secretValue) || !strings.Contains(rendered, "redacted") {
		t.Fatalf("snapshot formatting leaked or was not redacted: %s", rendered)
	}
}

func TestServiceEncryptedSnapshotReloadsVersionedSecrets(t *testing.T) {
	ctx := context.Background()
	key := testPersistenceKey(t)
	clock := fixedClock()
	backend, err := NewInMemoryEncryptedSecretBackend(key)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(Config{
		BaseURL:       testVaultURL,
		Now:           clock.Now,
		SecretBackend: backend,
		NewVersion:    newVersionSeq(),
		NewRequestID:  newRequestIDSeq(),
	})

	v1 := "first-version-secret-value"
	v2 := "second-version-secret-value"
	tags := map[string]string{"env": "homelab"}
	attrs := &SecretUpdateAttributes{Enabled: boolPtr(true)}
	bundle1, err := svc.PutSecret(ctx, testVaultURL, "db-password", SecretSetParameters{
		Value: &v1, ContentType: "text/plain", Attributes: attrs, Tags: tags,
	})
	if err != nil {
		t.Fatalf("PutSecret v1: %v", err)
	}
	clock.Advance(60 * time.Second)
	bundle2, err := svc.PutSecret(ctx, testVaultURL, "db-password", SecretSetParameters{
		Value: &v2, ContentType: "text/plain", Attributes: attrs, Tags: map[string]string{"env": "prod"},
	})
	if err != nil {
		t.Fatalf("PutSecret v2: %v", err)
	}
	if bundle1.ID == bundle2.ID {
		t.Fatalf("expected distinct versions")
	}

	meta, err := svc.ExportSecretVersions(ctx, testVaultURL, false)
	if err != nil {
		t.Fatalf("ExportSecretVersions metadata: %v", err)
	}
	if len(meta) != 2 {
		t.Fatalf("metadata versions=%d want 2", len(meta))
	}
	for _, item := range meta {
		if item.Value != "" {
			t.Fatalf("metadata export included a value")
		}
	}
	exported, err := svc.ExportSecretVersions(ctx, testVaultURL, true)
	if err != nil {
		t.Fatalf("ExportSecretVersions values: %v", err)
	}
	if len(exported) != 2 || exported[0].Value != v1 || exported[1].Value != v2 {
		t.Fatalf("exported values mismatch: %+v", exported)
	}
	if exported[0].Created != bundle1.Attributes.Created || exported[1].Created != bundle2.Attributes.Created {
		t.Fatalf("created timestamps mismatch: %+v", exported)
	}
	if exported[1].Updated != bundle2.Attributes.Updated {
		t.Fatalf("updated timestamp mismatch")
	}

	snapshotPath := filepath.Join(t.TempDir(), "snapshots", "vault.json")
	if err := svc.SaveSecretSnapshot(ctx, testVaultURL, snapshotPath, key); err != nil {
		t.Fatalf("SaveSecretSnapshot: %v", err)
	}
	raw, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{v1, v2, "first-version-secret"} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatalf("snapshot leaked plaintext %q", forbidden)
		}
	}
	if bytes.Contains(raw, key) {
		t.Fatalf("snapshot leaked master key")
	}
	if info, err := os.Stat(snapshotPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("snapshot mode=%v err=%v want 0600", info.Mode().Perm(), err)
	}

	// Load into a brand new Service with a fresh default backend.
	restoredBackend := NewDefaultSecretBackend()
	restored := NewService(Config{
		BaseURL:       testVaultURL,
		Now:           clock.Now,
		SecretBackend: restoredBackend,
		NewRequestID:  newRequestIDSeq(),
	})
	if err := restored.LoadSecretSnapshot(ctx, testVaultURL, snapshotPath, key); err != nil {
		t.Fatalf("LoadSecretSnapshot: %v", err)
	}
	latest, err := restored.GetSecret(ctx, testVaultURL, "db-password", "")
	if err != nil {
		t.Fatalf("GetSecret latest after restore: %v", err)
	}
	if latest.Value != v2 || latest.ContentType != "text/plain" || latest.Tags["env"] != "prod" {
		t.Fatalf("latest restored bundle = %+v", latest)
	}
	first, err := restored.GetSecret(ctx, testVaultURL, "db-password", bundle1.ID[strings.LastIndex(bundle1.ID, "/")+1:])
	if err != nil {
		t.Fatalf("GetSecret first version after restore: %v", err)
	}
	if first.Value != v1 || first.Tags["env"] != "homelab" {
		t.Fatalf("first restored bundle = %+v", first)
	}
	versions, err := restored.ListSecretVersions(ctx, testVaultURL, "db-password")
	if err != nil {
		t.Fatalf("ListSecretVersions after restore: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("restored versions=%d want 2", len(versions))
	}

	// Wrong key and corrupt snapshot fail closed without leaking data.
	if _, err := LoadSecretSnapshot(snapshotPath, bytes.Repeat([]byte{0x11}, 32)); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("wrong key snapshot err=%v want ErrCorruptStore", err)
	}
	if err := os.WriteFile(snapshotPath, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSecretSnapshot(snapshotPath, key); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("corrupt snapshot err=%v want ErrCorruptStore", err)
	}
}

func TestRestoreSecretVersionsValidatesBeforeMutating(t *testing.T) {
	ctx := context.Background()
	svc := NewService(Config{BaseURL: testVaultURL, NewRequestID: newRequestIDSeq()})
	value := "keep-existing-value"
	if _, err := svc.PutSecret(ctx, testVaultURL, "existing", SecretSetParameters{Value: &value}); err != nil {
		t.Fatal(err)
	}
	bad := []PersistedSecretVersion{
		{Name: "valid-secret", Version: "v1", Value: "new-value", Enabled: true},
		{Name: "valid-secret", Version: "v1", Value: "duplicate", Enabled: true},
	}
	if err := svc.RestoreSecretVersions(ctx, testVaultURL, bad); err == nil {
		t.Fatalf("expected duplicate snapshot to fail")
	}
	got, err := svc.GetSecret(ctx, testVaultURL, "existing", "")
	if err != nil || got.Value != value {
		t.Fatalf("existing secret changed after rejected restore: %+v, %v", got, err)
	}
	if _, err := svc.GetSecret(ctx, testVaultURL, "valid-secret", ""); err == nil {
		t.Fatalf("rejected snapshot should not have created valid-secret")
	}
	if _, err := svc.ExportSecretVersions(ctx, testVaultURL, true); err != nil {
		t.Fatalf("ExportSecretVersions after rejected restore: %v", err)
	}
}

func boolPtr(v bool) *bool { return &v }
