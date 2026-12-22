package transit

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

func newTransitTest(t *testing.T) (*Service, *store.Store, domain.Tenant) {
	t.Helper()
	st, err := store.Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	svc, err := NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	ten := domain.Tenant{UID: "tenant-1", Name: "acme"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	return svc, st, ten
}

func TestTransitKeyLifecycleEncryptDecryptAADAndRotation(t *testing.T) {
	ctx := context.Background()
	svc, _, ten := newTransitTest(t)
	key, err := svc.CreateKey(ctx, ten.UID, "owner", "orders", CreateKeyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if key.Name != "orders" || key.Type != TypeAES256GCM || key.LatestVersion != 1 || key.Derived || key.Convergent {
		t.Fatalf("key=%+v", key)
	}
	if _, err := svc.CreateKey(ctx, ten.UID, "owner", "orders", CreateKeyOptions{}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate create err=%v", err)
	}
	plaintext := []byte("orders-secret-payload")
	aad := []byte("orders:v1")
	enc, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "orders", Plaintext: plaintext, AssociatedData: aad})
	if err != nil {
		t.Fatal(err)
	}
	if enc.KeyVersion != 1 || !strings.HasPrefix(enc.Ciphertext, "mc:v1:") {
		t.Fatalf("encrypt=%+v", enc)
	}
	if strings.Contains(enc.Ciphertext, string(plaintext)) {
		t.Fatal("ciphertext leaks plaintext")
	}
	dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "orders", Ciphertext: enc.Ciphertext, AssociatedData: aad})
	if err != nil || string(dec.Plaintext) != string(plaintext) || dec.KeyVersion != 1 {
		t.Fatalf("decrypt=%+v err=%v", dec, err)
	}
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "orders", Ciphertext: enc.Ciphertext, AssociatedData: []byte("wrong-aad")}); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("wrong AAD err=%v", err)
	}
	tampered := enc.Ciphertext[:len(enc.Ciphertext)-2] + "AA"
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "orders", Ciphertext: tampered, AssociatedData: aad}); !errors.Is(err, ErrAuthentication) && !errors.Is(err, ErrInvalid) {
		t.Fatalf("tampered ciphertext err=%v", err)
	}
	// Rotate: new encryptions use v2 while old v1 ciphertext remains decryptable.
	rotated, err := svc.RotateKey(ctx, ten.UID, "owner", "orders", 0, 0)
	if err != nil || rotated.LatestVersion != 2 {
		t.Fatalf("rotated=%+v err=%v", rotated, err)
	}
	enc2, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "orders", Plaintext: plaintext, AssociatedData: aad})
	if err != nil || enc2.KeyVersion != 2 || !strings.HasPrefix(enc2.Ciphertext, "mc:v2:") {
		t.Fatalf("enc2=%+v err=%v", enc2, err)
	}
	if decOld, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "orders", Ciphertext: enc.Ciphertext, AssociatedData: aad}); err != nil || string(decOld.Plaintext) != string(plaintext) {
		t.Fatalf("old decrypt=%+v err=%v", decOld, err)
	}
	// Explicit older version encryption remains possible until min version moves.
	encV1, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "orders", Plaintext: plaintext, KeyVersion: 1})
	if err != nil || encV1.KeyVersion != 1 {
		t.Fatalf("encV1=%+v err=%v", encV1, err)
	}
	rotatedAgain, err := svc.RotateKey(ctx, ten.UID, "owner", "orders", 2, 2)
	if err != nil || rotatedAgain.LatestVersion != 3 || rotatedAgain.MinEncryptionVersion != 2 {
		t.Fatalf("rotatedAgain=%+v err=%v", rotatedAgain, err)
	}
	if _, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "orders", Plaintext: plaintext, KeyVersion: 1}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("below min version err=%v", err)
	}
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "orders", Ciphertext: enc.Ciphertext, AssociatedData: aad}); err != nil {
		t.Fatalf("old decrypt after min bump: %v", err)
	}
	// Rewrap moves ciphertext to latest without exposing plaintext.
	rewrapped, err := svc.Rewrap(ctx, ten.UID, "owner", DecryptRequest{Name: "orders", Ciphertext: enc.Ciphertext, AssociatedData: aad})
	if err != nil || rewrapped.KeyVersion != 3 || !strings.HasPrefix(rewrapped.Ciphertext, "mc:v3:") {
		t.Fatalf("rewrapped=%+v err=%v", rewrapped, err)
	}
	decRewrap, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "orders", Ciphertext: rewrapped.Ciphertext, AssociatedData: aad})
	if err != nil || string(decRewrap.Plaintext) != string(plaintext) {
		t.Fatalf("decrypt rewrapped=%+v err=%v", decRewrap, err)
	}
	// Ciphertext bound to the key name cannot be decrypted through another key.
	if _, err := svc.CreateKey(ctx, ten.UID, "owner", "other", CreateKeyOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "other", Ciphertext: enc2.Ciphertext, AssociatedData: aad}); !errors.Is(err, ErrAuthentication) && !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-key decrypt err=%v", err)
	}
	// Detail and list do not expose key material or future expiration.
	detail, err := svc.GetKey(ctx, ten.UID, "orders")
	if err != nil || detail.LatestVersion != 3 || len(detail.Versions) != 3 {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
	raw, _ := json.Marshal(detail)
	lower := strings.ToLower(string(raw))
	if strings.Contains(lower, "expir") || strings.Contains(lower, "ciphertext") || strings.Contains(lower, "nonce") {
		t.Fatalf("detail leaks key material or expiration: %s", raw)
	}
	list, err := svc.ListKeys(ctx, ten.UID)
	if err != nil || len(list) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if err := svc.DeleteKey(ctx, ten.UID, "orders"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "orders", Plaintext: plaintext}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("encrypt deleted key err=%v", err)
	}
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "orders", Ciphertext: enc.Ciphertext, AssociatedData: aad}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("decrypt deleted key err=%v", err)
	}
}

func TestTransitDerivedAndConvergentEncryption(t *testing.T) {
	ctx := context.Background()
	svc, _, ten := newTransitTest(t)
	if _, err := svc.CreateKey(ctx, ten.UID, "owner", "bad", CreateKeyOptions{Convergent: true}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("convergent without derived err=%v", err)
	}
	if _, err := svc.CreateKey(ctx, ten.UID, "owner", "derived", CreateKeyOptions{Derived: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "derived", Plaintext: []byte("data")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("derived without context err=%v", err)
	}
	a, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "derived", Plaintext: []byte("data"), Context: []byte("tenant-a")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "derived", Plaintext: []byte("data"), Context: []byte("tenant-b")})
	if err != nil {
		t.Fatal(err)
	}
	if a.Ciphertext == b.Ciphertext {
		t.Fatal("different derivation contexts produced identical ciphertext")
	}
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "derived", Ciphertext: a.Ciphertext, Context: []byte("tenant-b")}); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("wrong context err=%v", err)
	}
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "derived", Ciphertext: a.Ciphertext, Context: []byte("tenant-a")}); err != nil || string(dec.Plaintext) != "data" {
		t.Fatalf("derived decrypt=%+v err=%v", dec, err)
	}
	if _, err := svc.CreateKey(ctx, ten.UID, "owner", "convergent", CreateKeyOptions{Derived: true, Convergent: true}); err != nil {
		t.Fatal(err)
	}
	c1, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "convergent", Plaintext: []byte("same"), Context: []byte("ctx"), AssociatedData: []byte("aad")})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "convergent", Plaintext: []byte("same"), Context: []byte("ctx"), AssociatedData: []byte("aad")})
	if err != nil {
		t.Fatal(err)
	}
	if c1.Ciphertext != c2.Ciphertext {
		t.Fatalf("convergent encryption not deterministic: %q vs %q", c1.Ciphertext, c2.Ciphertext)
	}
	c3, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "convergent", Plaintext: []byte("same"), Context: []byte("other"), AssociatedData: []byte("aad")})
	if err != nil || c3.Ciphertext == c1.Ciphertext {
		t.Fatalf("convergent different context=%+v err=%v", c3, err)
	}
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "convergent", Ciphertext: c1.Ciphertext, Context: []byte("ctx"), AssociatedData: []byte("aad")}); err != nil || string(dec.Plaintext) != "same" {
		t.Fatalf("convergent decrypt=%+v err=%v", dec, err)
	}
	// Same plaintext/context with different AAD must derive a different nonce,
	// avoiding GCM key+nonce reuse across AAD domains.
	cAAD, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "convergent", Plaintext: []byte("same"), Context: []byte("ctx"), AssociatedData: []byte("other-aad")})
	if err != nil || cAAD.Ciphertext == c1.Ciphertext {
		t.Fatalf("convergent AAD change reused ciphertext=%+v err=%v", cAAD, err)
	}
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "convergent", Ciphertext: cAAD.Ciphertext, Context: []byte("ctx"), AssociatedData: []byte("other-aad")}); err != nil || string(dec.Plaintext) != "same" {
		t.Fatalf("convergent other AAD decrypt=%+v err=%v", dec, err)
	}
	// ChaCha20-Poly1305 key type from OpenBao's symmetric options.
	if _, err := svc.CreateKey(ctx, ten.UID, "owner", "stream", CreateKeyOptions{Type: TypeChaCha20Poly1305}); err != nil {
		t.Fatal(err)
	}
	if enc, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "stream", Plaintext: []byte("stream-secret")}); err != nil {
		t.Fatal(err)
	} else if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "stream", Ciphertext: enc.Ciphertext}); err != nil || string(dec.Plaintext) != "stream-secret" {
		t.Fatalf("chacha decrypt=%+v err=%v", dec, err)
	}
	if _, err := svc.CreateKey(ctx, ten.UID, "owner", "unknown", CreateKeyOptions{Type: "rsa-unknown"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown key type err=%v", err)
	}
}

func TestTransitInvalidInputsAndVersionConflict(t *testing.T) {
	ctx := context.Background()
	svc, _, ten := newTransitTest(t)
	for _, name := range []string{"", "../bad", "with space", strings.Repeat("a", 200)} {
		if _, err := svc.CreateKey(ctx, ten.UID, "owner", name, CreateKeyOptions{}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("name %q err=%v", name, err)
		}
	}
	if _, err := svc.CreateKey(ctx, ten.UID, "owner", "key1", CreateKeyOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RotateKey(ctx, ten.UID, "owner", "key1", 99, 0); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("version conflict err=%v", err)
	}
	for _, cipher := range []string{"", "vault:v1:abc", "mc:v0:abc", "mc:v1:***", "mc:v99:AAAA"} {
		if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "key1", Ciphertext: cipher}); err == nil {
			t.Fatalf("ciphertext %q accepted", cipher)
		}
	}
	if _, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "key1", Plaintext: []byte("x"), KeyVersion: 9}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("future key version err=%v", err)
	}
}
