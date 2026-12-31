package secrets

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/cryptox"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

var legacyTestMasterKey = func() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}()

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newCryptoxTestService(t *testing.T, keyring *Keyring) (*Service, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc, err := NewServiceWithKeyring(db, keyring)
	if err != nil {
		t.Fatal(err)
	}
	return svc, db
}

func TestLegacyGoldenRowsRemainReadableAndNewRowsUseTinkEnvelope(t *testing.T) {
	ctx := context.Background()
	svc, db := newCryptoxTestService(t, &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: append([]byte(nil), legacyTestMasterKey...)}})

	// Frozen vectors produced by the historical AES-256-GCM row format.
	legacyNoAADCT := mustB64(t, "1bRaB57Md2oQI8MKlahW5Tui1cdw7z7eiin4Z47PzNxY_tk")
	legacyNoAADNonce := mustB64(t, "oKGio6Slpqeoqaqr")
	if err := db.CreateSecret(ctx, domain.Secret{
		UID: "legacy-no-aad", TenantUID: "tenant-1", ScopeUID: "orders",
		Ref: "secret://orders/no-aad", Version: 1,
		Ciphertext: legacyNoAADCT, Nonce: legacyNoAADNonce,
	}); err != nil {
		t.Fatal(err)
	}
	legacyAADCT := mustB64(t, "1bRaB57Md2Ueao8dkOlV4cZiNVNZpYbwwREyjwegNa4")
	legacyAADNonce := mustB64(t, "oKGio6Slpqeoqaqr")
	if err := db.CreateSecret(ctx, domain.Secret{
		UID: "legacy-aad", TenantUID: "tenant-1", ScopeUID: "orders",
		Ref: "secret://orders/legacy", Version: 1, KeyID: KeyIDV1,
		Ciphertext: legacyAADCT, Nonce: legacyAADNonce,
	}); err != nil {
		t.Fatal(err)
	}

	if got, err := svc.Reveal(ctx, "tenant-1", "secret://orders/no-aad"); err != nil || string(got) != "legacy-no-aad-value" {
		t.Fatalf("legacy no-AAD reveal=%q err=%v", got, err)
	}
	if got, err := svc.Reveal(ctx, "tenant-1", "secret://orders/legacy"); err != nil || string(got) != "legacy-aad-value" {
		t.Fatalf("legacy AAD reveal=%q err=%v", got, err)
	}

	put, err := svc.Put(ctx, "tenant-1", "orders", "secret://orders/new", []byte("new-tink-value"))
	if err != nil {
		t.Fatal(err)
	}
	row, err := db.GetSecretForTenant(ctx, "tenant-1", "secret://orders/new")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(row.Ciphertext, []byte("mc-enc:v2:secrets:")) {
		t.Fatalf("new row ciphertext is not a Tink envelope: %q", row.Ciphertext)
	}
	if len(row.Nonce) != 0 {
		t.Fatalf("new row nonce len=%d want 0", len(row.Nonce))
	}
	if row.KeyID != "secrets" {
		t.Fatalf("new row key id=%q want secrets", row.KeyID)
	}
	if bytes.Contains(row.Ciphertext, []byte("new-tink-value")) || strings.Contains(string(put.Ciphertext), "new-tink-value") {
		t.Fatalf("new row leaked plaintext")
	}
	if got, err := svc.Reveal(ctx, "tenant-1", "secret://orders/new"); err != nil || string(got) != "new-tink-value" {
		t.Fatalf("new reveal=%q err=%v", got, err)
	}

	rot, err := svc.Rotate(ctx, "tenant-1", "secret://orders/new", []byte("rotated-tink-value"))
	if err != nil || rot.Version != 2 {
		t.Fatalf("rotate=%+v err=%v", rot, err)
	}
	rotRow, err := db.GetSecretForTenant(ctx, "tenant-1", "secret://orders/new")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(rotRow.Ciphertext, []byte("mc-enc:v2:secrets:")) || len(rotRow.Nonce) != 0 {
		t.Fatalf("rotated row format ciphertext=%q nonce=%d", rotRow.Ciphertext, len(rotRow.Nonce))
	}
	if got, err := svc.Reveal(ctx, "tenant-1", "secret://orders/new"); err != nil || string(got) != "rotated-tink-value" {
		t.Fatalf("rotated reveal=%q err=%v", got, err)
	}
}

func TestMasterKeyRotationMigratesMixedRowsAndRewrapsKeysets(t *testing.T) {
	ctx := context.Background()
	kr := &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: append([]byte(nil), legacyTestMasterKey...)}}
	svc, db := newCryptoxTestService(t, kr)

	if err := db.CreateSecret(ctx, domain.Secret{
		UID: "legacy-rotate", TenantUID: "tenant-1", ScopeUID: "orders",
		Ref: "secret://orders/legacy", Version: 1, KeyID: KeyIDV1,
		Ciphertext: mustB64(t, "1bRaB57Md2Ueao8dkOlV4cZiNVNZpYbwwREyjwegNa4"),
		Nonce:      mustB64(t, "oKGio6Slpqeoqaqr"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Put(ctx, "tenant-1", "orders", "secret://orders/tink", []byte("tink-value")); err != nil {
		t.Fatal(err)
	}

	newKey := bytes.Repeat([]byte{0x42}, 32)
	n, err := svc.RotateMasterKey(ctx, "v2", newKey)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("rotated rows=%d want 2", n)
	}
	if kr.ActiveKeyID != "v2" {
		t.Fatalf("active key=%q want v2", kr.ActiveKeyID)
	}
	for _, ref := range []string{"secret://orders/legacy", "secret://orders/tink"} {
		row, err := db.GetSecretForTenant(ctx, "tenant-1", ref)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(row.Ciphertext, []byte("mc-enc:v2:secrets:")) || len(row.Nonce) != 0 {
			t.Fatalf("%s not migrated to Tink envelope: ciphertext=%q nonce=%d", ref, row.Ciphertext, len(row.Nonce))
		}
	}
	if got, err := svc.Reveal(ctx, "tenant-1", "secret://orders/legacy"); err != nil || string(got) != "legacy-aad-value" {
		t.Fatalf("legacy after rotation=%q err=%v", got, err)
	}
	if got, err := svc.Reveal(ctx, "tenant-1", "secret://orders/tink"); err != nil || string(got) != "tink-value" {
		t.Fatalf("tink after rotation=%q err=%v", got, err)
	}

	// A fresh service with only the new master key must read every row, proving
	// the encrypted keyset itself was rewrapped under v2.
	fresh, err := NewServiceWithKeyring(db, &Keyring{ActiveKeyID: "v2", Keys: map[string][]byte{"v2": newKey}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := fresh.Reveal(ctx, "tenant-1", "secret://orders/legacy"); err != nil || string(got) != "legacy-aad-value" {
		t.Fatalf("fresh legacy reveal=%q err=%v", got, err)
	}
	if got, err := fresh.Reveal(ctx, "tenant-1", "secret://orders/tink"); err != nil || string(got) != "tink-value" {
		t.Fatalf("fresh tink reveal=%q err=%v", got, err)
	}
}

func TestTinkEnvelopeRejectsCorruptionUnknownKeyAndMalformedWithoutLeaks(t *testing.T) {
	ctx := context.Background()
	svc, db := newCryptoxTestService(t, &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: append([]byte(nil), legacyTestMasterKey...)}})
	const secretValue = "do-not-leak-this-value"
	if _, err := svc.Put(ctx, "tenant-1", "orders", "secret://orders/secret", []byte(secretValue)); err != nil {
		t.Fatal(err)
	}
	row, err := db.GetSecretForTenant(ctx, "tenant-1", "secret://orders/secret")
	if err != nil {
		t.Fatal(err)
	}
	assertSafeErr := func(err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected error")
		}
		msg := err.Error()
		if strings.Contains(msg, secretValue) || strings.Contains(msg, string(legacyTestMasterKey[:8])) || strings.Contains(msg, base64.RawURLEncoding.EncodeToString(legacyTestMasterKey[:8])) {
			t.Fatalf("error leaked sensitive material: %q", msg)
		}
	}

	// Tamper the envelope ciphertext.
	tampered := append([]byte(nil), row.Ciphertext...)
	tampered[len(tampered)-1] ^= 0x01
	if err := db.UpdateSecretCiphertext(ctx, row.UID, tampered, row.Nonce, row.KeyID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Reveal(ctx, "tenant-1", "secret://orders/secret")
	assertSafeErr(err)
	if !errors.Is(err, cryptox.ErrAuthentication) {
		t.Fatalf("tampered reveal err=%v want ErrAuthentication", err)
	}
	// Restore the original row then test an unknown keyset id inside the envelope.
	if err := db.UpdateSecretCiphertext(ctx, row.UID, row.Ciphertext, row.Nonce, row.KeyID); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(row.Ciphertext), ":")
	if len(parts) != 4 {
		t.Fatalf("unexpected envelope parts: %d", len(parts))
	}
	unknown := []byte(parts[0] + ":" + parts[1] + ":missing:" + parts[3])
	if err := db.UpdateSecretCiphertext(ctx, row.UID, unknown, []byte{}, row.KeyID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Reveal(ctx, "tenant-1", "secret://orders/secret")
	assertSafeErr(err)

	// Malformed envelope fails closed.
	if err := db.UpdateSecretCiphertext(ctx, row.UID, []byte("mc-enc:v2:secrets:%%%"), []byte{}, row.KeyID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Reveal(ctx, "tenant-1", "secret://orders/secret")
	assertSafeErr(err)
}

func TestKeysetsArePersistedEncryptedAndSurviveLogicalBackupRestore(t *testing.T) {
	ctx := context.Background()
	kr := &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: append([]byte(nil), legacyTestMasterKey...)}}
	svc, db := newCryptoxTestService(t, kr)
	const value = "backup-restored-secret"
	if _, err := svc.Put(ctx, "tenant-1", "orders", "secret://orders/backup", []byte(value)); err != nil {
		t.Fatal(err)
	}
	setting, err := db.GetSetting(ctx, "crypto/keysets")
	if err != nil {
		t.Fatalf("keyset setting: %v", err)
	}
	raw := string(setting.Value)
	if strings.Contains(raw, value) || bytes.Contains(setting.Value, legacyTestMasterKey) || strings.Contains(raw, base64.StdEncoding.EncodeToString(legacyTestMasterKey)) {
		t.Fatalf("keyset setting leaked plaintext or master key")
	}
	if !strings.Contains(raw, "keysets") && !strings.Contains(raw, "items") {
		t.Fatalf("unexpected keyset setting payload: %s", raw)
	}

	backup, err := db.ExportLogical(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(backup.Settings) == 0 {
		t.Fatal("logical backup omitted keyset setting")
	}
	dir := t.TempDir()
	restoredStore, err := store.Open("file:" + filepath.Join(dir, "restored.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restoredStore.Close() })
	if err := restoredStore.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := restoredStore.ImportLogical(ctx, backup); err != nil {
		t.Fatal(err)
	}
	restored, err := NewServiceWithKeyring(restoredStore, &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: append([]byte(nil), legacyTestMasterKey...)}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := restored.Reveal(ctx, "tenant-1", "secret://orders/backup"); err != nil || string(got) != value {
		t.Fatalf("restored reveal=%q err=%v", got, err)
	}
}
