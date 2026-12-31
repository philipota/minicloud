package keyvault

import (
	"context"
	"errors"
	"testing"
)

const testKVBase = "https://vault.test/api/v1/keyvault/orders"

func TestRepositoryPersistsKeyAcrossInstances(t *testing.T) {
	repo1, st, sec, _ := newTestRepo(t)
	repo2 := NewDBRepository(st, sec)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	b, err := repo1.PutKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", KeyCreateParameters{
		Kty: "oct", KeySize: 256, KeyOps: []string{"encrypt", "decrypt"}, Tags: map[string]string{"env": "prod"},
	})
	if err != nil {
		t.Fatalf("put key: %v", err)
	}
	if b.Key.Kid == "" || b.Key.Kty != "oct" {
		t.Fatalf("bad key bundle: %+v", b)
	}
	version := versionOf(b.Key.Kid)

	// A second repository instance over the same store sees the key immediately.
	got, err := repo2.GetKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", "")
	if err != nil {
		t.Fatalf("repo2 get: %v", err)
	}
	if got.Key.Kid != b.Key.Kid || got.Key.Kty != "oct" || !got.Attributes.Enabled {
		t.Fatalf("repo2 key mismatch: %+v", got)
	}
	if got.Tags["env"] != "prod" {
		t.Fatalf("tags lost: %+v", got)
	}

	keys, err := repo2.ListKeys(ctx, tenant, vaultUID, vaultName, testKVBase)
	if err != nil || len(keys) != 1 || keys[0].Kid != b.Key.Kid {
		t.Fatalf("repo2 list keys=%v err=%v", keys, err)
	}
	versions, err := repo2.ListKeyVersions(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key")
	if err != nil || len(versions) != 1 || versions[0].Kid != b.Key.Kid {
		t.Fatalf("repo2 list versions=%v err=%v", versions, err)
	}

	// Key material survives: encrypt via repo1's backend, decrypt via repo2's.
	kb1 := repo1.NewKeyBackend(tenant, vaultUID)
	kb2 := repo2.NewKeyBackend(tenant, vaultUID)
	ref := KeyRef{VaultURL: testKVBase, Name: "enc-key", Version: version, KID: b.Key.Kid}
	plaintext := []byte("persisted-key-material-roundtrip")
	ct, err := kb1.Encrypt(ctx, ref, "A256GCM", plaintext)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	pt, err := kb2.Decrypt(ctx, ref, "A256GCM", ct)
	if err != nil {
		t.Fatalf("decrypt via second instance: %v", err)
	}
	if string(pt) != string(plaintext) {
		t.Fatalf("roundtrip mismatch: %q", pt)
	}

	// Deleting through one instance is observed by the other.
	if _, err := repo1.DeleteKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := repo2.GetKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", ""); err == nil {
		t.Fatalf("key still readable after delete")
	}
}

func TestRepositoryPersistsCertificateAcrossInstances(t *testing.T) {
	repo1, st, sec, _ := newTestRepo(t)
	repo2 := NewDBRepository(st, sec)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	b, err := repo1.PutCertificateVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "web", CertificateCreateParameters{
		Policy: &CertificatePolicy{
			KeyProperties: &CertificateKeyProperties{Kty: "EC", KeySize: 256},
			X509Properties: &X509CertificateProperties{
				Subject: "CN=web.example.test", DNSNames: []string{"web.example.test"}, ValidityInMonths: 3,
			},
		},
		Tags: map[string]string{"env": "prod"},
	})
	if err != nil {
		t.Fatalf("put cert: %v", err)
	}
	if b.Cer == "" || b.ID == "" {
		t.Fatalf("bad cert bundle: %+v", b)
	}

	got, err := repo2.GetCertificateVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "web", "")
	if err != nil {
		t.Fatalf("repo2 get cert: %v", err)
	}
	if got.ID != b.ID || got.Cer != b.Cer || got.Tags["env"] != "prod" || !got.Attributes.Enabled {
		t.Fatalf("repo2 cert mismatch: %+v", got)
	}

	certs, err := repo2.ListCertificates(ctx, tenant, vaultUID, vaultName, testKVBase)
	if err != nil || len(certs) != 1 || certs[0].ID != b.ID {
		t.Fatalf("repo2 list certs=%v err=%v", certs, err)
	}
	versions, err := repo2.ListCertificateVersions(ctx, tenant, vaultUID, vaultName, testKVBase, "web")
	if err != nil || len(versions) != 1 || versions[0].ID != b.ID {
		t.Fatalf("repo2 list cert versions=%v err=%v", versions, err)
	}

	if _, err := repo1.DeleteCertificateVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "web", ""); err != nil {
		t.Fatalf("delete cert: %v", err)
	}
	if _, err := repo2.GetCertificateVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "web", ""); err == nil {
		t.Fatalf("cert still readable after delete")
	}
}

func TestRepositoryUnsupportedKeyTypeAndOperationExplicitError(t *testing.T) {
	repo, _, _, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	// RSA/EC keys are refused explicitly, never silently accepted.
	for _, kty := range []string{"RSA", "EC"} {
		if _, err := repo.PutKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "k", KeyCreateParameters{Kty: kty}); err == nil {
			t.Fatalf("%s key creation should be refused explicitly", kty)
		} else {
			var ke *Error
			if !errors.As(err, &ke) || ke.Status != 400 {
				t.Fatalf("%s key creation err=%v want explicit 400", kty, err)
			}
		}
	}

	// An oct key refuses sign/verify explicitly (no silent empty success).
	b, err := repo.PutKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", KeyCreateParameters{Kty: "oct", KeySize: 256, KeyOps: []string{"encrypt", "decrypt"}})
	if err != nil {
		t.Fatalf("put key: %v", err)
	}
	kb := repo.NewKeyBackend(tenant, vaultUID)
	ref := KeyRef{VaultURL: testKVBase, Name: "enc-key", Version: versionOf(b.Key.Kid), KID: b.Key.Kid}
	if _, err := kb.Sign(ctx, ref, "ES256", []byte("digest")); !errors.Is(err, ErrUnsupportedAlgorithm) {
		t.Fatalf("sign err=%v want ErrUnsupportedAlgorithm", err)
	}
	if _, err := kb.Verify(ctx, ref, "ES256", []byte("digest"), []byte("sig")); !errors.Is(err, ErrUnsupportedAlgorithm) {
		t.Fatalf("verify err=%v want ErrUnsupportedAlgorithm", err)
	}
}
