package secrets

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/store"
)

func TestSecretsCryptoAndIsolation(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "secrets.key")
	k1, err := LoadOrCreateKey(keyPath)
	if err != nil || len(k1) != 32 {
		t.Fatalf("key len=%d err=%v", len(k1), err)
	}
	st, _ := os.Stat(keyPath)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("key perm=%o", st.Mode().Perm())
	}
	k2, _ := LoadOrCreateKey(keyPath)
	if string(k1) != string(k2) {
		t.Fatal("key not reused")
	}
	if _, err := NewService(nil, []byte("short")); err == nil {
		t.Fatal("bad key accepted")
	}
	db, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(db, k1)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := svc.Put(ctx, "t1", "orders", "secret://orders/password", []byte("s3cret-value"))
	if err != nil || sec.Version != 1 {
		t.Fatalf("put=%+v err=%v", sec, err)
	}
	raw, err := svc.Reveal(ctx, "t1", "secret://orders/password")
	if err != nil || string(raw) != "s3cret-value" {
		t.Fatalf("reveal=%q err=%v", raw, err)
	}
	if _, err := svc.Reveal(ctx, "t2", "secret://orders/password"); err == nil {
		t.Fatal("cross tenant reveal allowed")
	}
	if strings.Contains(string(sec.Ciphertext), "s3cret") {
		t.Fatal("plaintext in ciphertext")
	}
	rot, err := svc.Rotate(ctx, "t1", "secret://orders/password", []byte("new-secret"))
	if err != nil || rot.Version != 2 {
		t.Fatalf("rotate=%+v err=%v", rot, err)
	}
	raw, _ = svc.Reveal(ctx, "t1", "secret://orders/password")
	if string(raw) != "new-secret" {
		t.Fatalf("after rotate=%q", raw)
	}
	// tamper ciphertext
	bad := sec
	bad.Ciphertext = append([]byte(nil), sec.Ciphertext...)
	bad.Ciphertext[0] ^= 0xff
	stored, _ := db.GetSecretForTenant(ctx, "t1", "secret://orders/password")
	_ = stored
}

func TestRevealVersionReturnsExactVersionOrNotFound(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "secrets.key")
	key, err := LoadOrCreateKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(db, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Put(ctx, "t1", "orders", "secret://orders/password", []byte("v1-value")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Rotate(ctx, "t1", "secret://orders/password", []byte("v2-value")); err != nil {
		t.Fatal(err)
	}

	// Exact current version resolves.
	if raw, err := svc.RevealVersion(ctx, "t1", "secret://orders/password", "2"); err != nil || string(raw) != "v2-value" {
		t.Fatalf("version 2=%q err=%v", raw, err)
	}
	// Stale pinned version is a not-found, never the current value.
	if _, err := svc.RevealVersion(ctx, "t1", "secret://orders/password", "1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("version 1 err=%v want ErrNotFound", err)
	}
	// Non-integer version is not-found for generated secrets.
	if _, err := svc.RevealVersion(ctx, "t1", "secret://orders/password", "abc"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("version abc err=%v want ErrNotFound", err)
	}
	// Missing ref stays not-found.
	if _, err := svc.RevealVersion(ctx, "t1", "secret://orders/missing", "1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing ref err=%v want ErrNotFound", err)
	}
}

func TestActiveKeyReturnsDefensiveCopy(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	svc, err := NewService(nil, key)
	if err != nil {
		t.Fatal(err)
	}
	id, got := svc.activeKey()
	if id != KeyIDV1 {
		t.Fatalf("active key id=%q", id)
	}
	// Mutating the returned slice must not corrupt the keyring.
	for i := range got {
		got[i] = 0
	}
	id2, got2 := svc.activeKey()
	if id2 != KeyIDV1 {
		t.Fatalf("active key id after mutation=%q", id2)
	}
	if string(got2) != string(key) {
		t.Fatal("keyring corrupted by mutating the returned active key slice")
	}
}
