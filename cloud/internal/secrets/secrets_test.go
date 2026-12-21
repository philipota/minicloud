package secrets

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/store"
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
