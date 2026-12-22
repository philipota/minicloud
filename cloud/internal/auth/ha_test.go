package auth

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/store"
)

func TestIdentityCodeSharedAcrossStoreInstances(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	a, err := store.Open("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := store.Open("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := a.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := LoadOrCreateSigningKey(filepath.Join(t.TempDir(), "signing.pem"))
	if err != nil {
		t.Fatal(err)
	}
	idpA := NewIdentityProviderWithStore(key, a)
	idpB := NewIdentityProviderWithStore(key, b)
	code, err := idpA.IssueCode("t1", "acme", "client", "https://app.test/cb", "", Principal{UID: "u1", TenantUID: "t1", Kind: "user"}, "nonce", "openid", true, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	item, err := idpB.ConsumeCode(code, "t1", "client", "https://app.test/cb", "")
	if err != nil || item.Principal.UID != "u1" || item.Nonce != "nonce" {
		t.Fatalf("item=%+v err=%v", item, err)
	}
	if _, err := idpA.ConsumeCode(code, "t1", "client", "https://app.test/cb", ""); err == nil {
		t.Fatal("code rejoué accepté")
	}
}
