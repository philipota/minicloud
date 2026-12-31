package secrets

import (
	"context"
	"crypto/rand"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func newTestKeyring(t *testing.T) (*Keyring, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	kr, err := LoadOrCreateKeyring(filepath.Join(dir, "secrets.key"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return kr, db
}

func randomKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

func TestLoadOrCreateKeyringTreatsExistingFileAsV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.key")
	kr, err := LoadOrCreateKeyring(path)
	if err != nil {
		t.Fatal(err)
	}
	if kr.ActiveKeyID != "v1" {
		t.Fatalf("active=%q want v1", kr.ActiveKeyID)
	}
	if len(kr.Keys) != 1 || len(kr.Keys["v1"]) != 32 {
		t.Fatalf("keys=%d v1len=%d", len(kr.Keys), len(kr.Keys["v1"]))
	}
	// Reloading reuses the same key bytes.
	kr2, err := LoadOrCreateKeyring(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(kr.Keys["v1"]) != string(kr2.Keys["v1"]) {
		t.Fatal("key not reused")
	}
}

func TestSecretsKeyringRotationKeepsOldRowsReadable(t *testing.T) {
	ctx := context.Background()
	kr, db := newTestKeyring(t)
	svc, err := NewServiceWithKeyring(db, kr)
	if err != nil {
		t.Fatal(err)
	}

	// Put a secret sealed with v1.
	if _, err := svc.Put(ctx, "t1", "orders", "secret://orders/password", []byte("value-v1")); err != nil {
		t.Fatal(err)
	}

	// Rotate the master key to v2.
	n, err := svc.RotateMasterKey(ctx, "v2", randomKey(t))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("rotated rows=%d want 1", n)
	}
	if kr.ActiveKeyID != "v2" {
		t.Fatalf("active key=%q want v2", kr.ActiveKeyID)
	}

	// The old row stays readable after re-encryption under v2.
	raw, err := svc.Reveal(ctx, "t1", "secret://orders/password")
	if err != nil || string(raw) != "value-v1" {
		t.Fatalf("reveal old row=%q err=%v", raw, err)
	}

	// New writes are sealed with the new active key.
	if _, err := svc.Put(ctx, "t1", "orders", "secret://orders/api-token", []byte("value-v2")); err != nil {
		t.Fatal(err)
	}
	raw2, err := svc.Reveal(ctx, "t1", "secret://orders/api-token")
	if err != nil || string(raw2) != "value-v2" {
		t.Fatalf("reveal new row=%q err=%v", raw2, err)
	}

	// A fresh service built from a keyring holding both keys can read both rows.
	krBoth := &Keyring{ActiveKeyID: "v2", Keys: map[string][]byte{
		"v1": kr.Keys["v1"],
		"v2": kr.Keys["v2"],
	}}
	svcBoth, err := NewServiceWithKeyring(db, krBoth)
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := svcBoth.Reveal(ctx, "t1", "secret://orders/password"); err != nil || string(raw) != "value-v1" {
		t.Fatalf("both-key reveal old=%q err=%v", raw, err)
	}
	if raw, err := svcBoth.Reveal(ctx, "t1", "secret://orders/api-token"); err != nil || string(raw) != "value-v2" {
		t.Fatalf("both-key reveal new=%q err=%v", raw, err)
	}
}

func TestSecretsAADRejectsRecordSwap(t *testing.T) {
	ctx := context.Background()
	kr, db := newTestKeyring(t)
	svc, err := NewServiceWithKeyring(db, kr)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Put(ctx, "tenantA", "orders", "refA", []byte("secret-a")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Put(ctx, "tenantB", "orders", "refB", []byte("secret-b")); err != nil {
		t.Fatal(err)
	}

	rowA, err := db.GetSecretForTenant(ctx, "tenantA", "refA")
	if err != nil {
		t.Fatal(err)
	}
	rowB, err := db.GetSecretForTenant(ctx, "tenantB", "refB")
	if err != nil {
		t.Fatal(err)
	}

	// Copy tenantA/refA ciphertext+nonce into the tenantB/refB row: the AAD
	// (tenant|ref|version) no longer matches, so Reveal must fail.
	if err := db.UpdateSecretCiphertext(ctx, rowB.UID, rowA.Ciphertext, rowA.Nonce, rowA.KeyID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reveal(ctx, "tenantB", "refB"); err == nil {
		t.Fatal("AAD record swap was not rejected")
	}

	// The original tenantA row still decrypts fine.
	if raw, err := svc.Reveal(ctx, "tenantA", "refA"); err != nil || string(raw) != "secret-a" {
		t.Fatalf("reveal tenantA=%q err=%v", raw, err)
	}
}

func TestSecretsLegacyRowReadsWithoutAAD(t *testing.T) {
	ctx := context.Background()
	kr, db := newTestKeyring(t)
	svc, err := NewServiceWithKeyring(db, kr)
	if err != nil {
		t.Fatal(err)
	}

	// Seal a legacy row with the v1 key and no AAD (pre-keyring format).
	ct, nonce, err := Seal(kr.Keys["v1"], []byte("legacy-value"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CreateSecret(ctx, domain.Secret{
		UID: "legacy-uid", TenantUID: "t1", ScopeUID: "orders", Ref: "secret://orders/legacy",
		Version: 1, Ciphertext: ct, Nonce: nonce,
	}); err != nil {
		t.Fatal(err)
	}

	raw, err := svc.Reveal(ctx, "t1", "secret://orders/legacy")
	if err != nil || string(raw) != "legacy-value" {
		t.Fatalf("legacy reveal=%q err=%v", raw, err)
	}

	// Rotating the master key lazily rewrites the legacy row with AAD.
	if _, err := svc.RotateMasterKey(ctx, "v2", randomKey(t)); err != nil {
		t.Fatal(err)
	}
	raw, err = svc.Reveal(ctx, "t1", "secret://orders/legacy")
	if err != nil || string(raw) != "legacy-value" {
		t.Fatalf("legacy reveal after rotation=%q err=%v", raw, err)
	}
}
