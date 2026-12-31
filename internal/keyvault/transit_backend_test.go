package keyvault

import (
	"context"
	"errors"
	"testing"
)

// spyTransit records calls and round-trips plaintext/ciphertext through an
// in-memory map, mimicking the transit contract without any real crypto.
type spyTransit struct {
	created     []string
	deleted     []string
	encryptCall int
	decryptCall int
	values      map[string][]byte
}

func (s *spyTransit) CreateKey(_ context.Context, _, name string, _ int) error {
	s.created = append(s.created, name)
	if s.values == nil {
		s.values = map[string][]byte{}
	}
	s.values[name] = []byte("material-" + name)
	return nil
}

func (s *spyTransit) DeleteKey(_ context.Context, _, name string) error {
	s.deleted = append(s.deleted, name)
	delete(s.values, name)
	return nil
}

func (s *spyTransit) Encrypt(_ context.Context, _, name string, plaintext []byte) ([]byte, error) {
	s.encryptCall++
	if _, ok := s.values[name]; !ok {
		return nil, errors.New("key material not found")
	}
	return append([]byte("ct:"), plaintext...), nil
}

func (s *spyTransit) Decrypt(_ context.Context, _, name string, ciphertext []byte) ([]byte, error) {
	s.decryptCall++
	if _, ok := s.values[name]; !ok {
		return nil, errors.New("key material not found")
	}
	if len(ciphertext) < 3 || string(ciphertext[:3]) != "ct:" {
		return nil, errors.New("bad ciphertext")
	}
	return ciphertext[3:], nil
}

func TestTransitBackendDelegatesKeyOperations(t *testing.T) {
	repo, st, sec, _ := newTestRepo(t)
	_ = st
	_ = sec
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	spy := &spyTransit{}
	repo.SetTransit(spy)

	b, err := repo.PutKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", KeyCreateParameters{
		Kty: "oct", KeySize: 256, KeyOps: []string{"encrypt", "decrypt", "wrapKey", "unwrapKey"},
	})
	if err != nil {
		t.Fatalf("put key: %v", err)
	}
	if len(spy.created) != 1 {
		t.Fatalf("transit CreateKey calls=%d want 1", len(spy.created))
	}
	if want := transitKeyName(vaultUID, "enc-key", versionOf(b.Key.Kid)); spy.created[0] != want {
		t.Fatalf("transit key name=%q want %q", spy.created[0], want)
	}

	// NewKeyBackend must select the transit backend when configured.
	kb := repo.NewKeyBackend(tenant, vaultUID)
	tb, ok := kb.(*TransitKeyBackend)
	if !ok {
		t.Fatalf("NewKeyBackend with transit returned %T, want *TransitKeyBackend", kb)
	}
	ref := KeyRef{VaultURL: testKVBase, Name: "enc-key", Version: versionOf(b.Key.Kid), KID: b.Key.Kid}

	ct, err := tb.Encrypt(ctx, ref, "A256GCM", []byte("plaintext"))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	pt, err := tb.Decrypt(ctx, ref, "A256GCM", ct)
	if err != nil || string(pt) != "plaintext" {
		t.Fatalf("decrypt=%q err=%v", pt, err)
	}
	if _, err := tb.WrapKey(ctx, ref, "A256GCM", []byte("wrapped-key")); err != nil {
		t.Fatalf("wrap: %v", err)
	}
	if _, err := tb.UnwrapKey(ctx, ref, "A256GCM", []byte("ct:wrapped-key")); err != nil {
		t.Fatalf("unwrap: %v", err)
	}
	if spy.encryptCall != 2 || spy.decryptCall != 2 {
		t.Fatalf("transit call counts encrypt=%d decrypt=%d want 2/2", spy.encryptCall, spy.decryptCall)
	}
	if _, err := tb.Sign(ctx, ref, "ES256", []byte("digest")); !errors.Is(err, ErrUnsupportedAlgorithm) {
		t.Fatalf("sign err=%v want ErrUnsupportedAlgorithm", err)
	}
	if _, err := tb.Verify(ctx, ref, "ES256", []byte("digest"), []byte("sig")); !errors.Is(err, ErrUnsupportedAlgorithm) {
		t.Fatalf("verify err=%v want ErrUnsupportedAlgorithm", err)
	}

	// Delete routes through transit delete.
	if _, err := repo.DeleteKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(spy.deleted) != 1 || spy.deleted[0] != transitKeyName(vaultUID, "enc-key", versionOf(b.Key.Kid)) {
		t.Fatalf("transit DeleteKey=%v", spy.deleted)
	}
}

func TestRepositoryKeyBackendFallbackWhenTransitUnconfigured(t *testing.T) {
	repo, _, _, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	b, err := repo.PutKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", KeyCreateParameters{Kty: "oct", KeySize: 256, KeyOps: []string{"encrypt", "decrypt"}})
	if err != nil {
		t.Fatalf("put key: %v", err)
	}
	kb := repo.NewKeyBackend(tenant, vaultUID)
	if _, ok := kb.(*RepositoryKeyBackend); !ok {
		t.Fatalf("NewKeyBackend without transit returned %T, want *RepositoryKeyBackend", kb)
	}
	ref := KeyRef{VaultURL: testKVBase, Name: "enc-key", Version: versionOf(b.Key.Kid), KID: b.Key.Kid}
	ct, err := kb.Encrypt(ctx, ref, "A256GCM", []byte("fallback-plaintext"))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	pt, err := kb.Decrypt(ctx, ref, "A256GCM", ct)
	if err != nil || string(pt) != "fallback-plaintext" {
		t.Fatalf("decrypt=%q err=%v", pt, err)
	}
}

func TestTransitKeyBackendValidatesAlgorithmAgainstKeySize(t *testing.T) {
	repo, _, _, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	spy := &spyTransit{}
	repo.SetTransit(spy)

	b, err := repo.PutKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", KeyCreateParameters{Kty: "oct", KeySize: 256, KeyOps: []string{"encrypt", "decrypt", "wrapKey", "unwrapKey"}})
	if err != nil {
		t.Fatalf("put key: %v", err)
	}
	kb := repo.NewKeyBackend(tenant, vaultUID)
	tb, ok := kb.(*TransitKeyBackend)
	if !ok {
		t.Fatalf("NewKeyBackend with transit returned %T, want *TransitKeyBackend", kb)
	}
	ref := KeyRef{VaultURL: testKVBase, Name: "enc-key", Version: versionOf(b.Key.Kid), KID: b.Key.Kid}

	// Matching algorithm succeeds.
	if _, err := tb.Encrypt(ctx, ref, "A256GCM", []byte("plaintext")); err != nil {
		t.Fatalf("encrypt A256GCM: %v", err)
	}
	// Mismatched size (A128GCM against a 256-bit key) is rejected explicitly.
	if _, err := tb.Encrypt(ctx, ref, "A128GCM", []byte("plaintext")); !errors.Is(err, ErrBadParameter) {
		t.Fatalf("encrypt A128GCM err=%v want ErrBadParameter", err)
	}
	// Unsupported algorithms are rejected explicitly, not silently accepted.
	for _, alg := range []string{"A192GCM", "RS256", "ES256", "RSA-OAEP-256"} {
		if _, err := tb.Encrypt(ctx, ref, alg, []byte("plaintext")); !errors.Is(err, ErrUnsupportedAlgorithm) {
			t.Fatalf("encrypt %s err=%v want ErrUnsupportedAlgorithm", alg, err)
		}
		if _, err := tb.WrapKey(ctx, ref, alg, []byte("material")); !errors.Is(err, ErrUnsupportedAlgorithm) {
			t.Fatalf("wrap %s err=%v want ErrUnsupportedAlgorithm", alg, err)
		}
	}
}

func TestTransitKeyBackendAcceptsAES128For128BitKey(t *testing.T) {
	repo, _, _, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	spy := &spyTransit{}
	repo.SetTransit(spy)

	b, err := repo.PutKeyVersion(ctx, tenant, vaultUID, vaultName, testKVBase, "enc-key", KeyCreateParameters{Kty: "oct", KeySize: 128, KeyOps: []string{"encrypt", "decrypt"}})
	if err != nil {
		t.Fatalf("put key: %v", err)
	}
	kb := repo.NewKeyBackend(tenant, vaultUID)
	ref := KeyRef{VaultURL: testKVBase, Name: "enc-key", Version: versionOf(b.Key.Kid), KID: b.Key.Kid}

	if _, err := kb.Encrypt(ctx, ref, "A128GCM", []byte("plaintext")); err != nil {
		t.Fatalf("encrypt A128GCM: %v", err)
	}
	if _, err := kb.Encrypt(ctx, ref, "A256GCM", []byte("plaintext")); !errors.Is(err, ErrBadParameter) {
		t.Fatalf("encrypt A256GCM against 128-bit key err=%v want ErrBadParameter", err)
	}
}
