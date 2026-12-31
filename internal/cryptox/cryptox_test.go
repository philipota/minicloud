package cryptox_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	aeadsubtle "github.com/tink-crypto/tink-go/v2/aead/subtle"

	"github.com/philipota/minicloud/internal/cryptox"
)

func testMasterRing(t *testing.T) (*cryptox.MasterKeyRing, []byte) {
	t.Helper()
	key := bytes.Repeat([]byte{0x11}, 32)
	ring, err := cryptox.NewMasterKeyRing("v1", map[string][]byte{"v1": key})
	if err != nil {
		t.Fatal(err)
	}
	return ring, key
}

func TestEnvelopeSerializationIsStableAndRejectsMalformed(t *testing.T) {
	env := cryptox.Envelope{Version: 2, Format: cryptox.EnvelopeFormatTink, KeyID: "secrets", Ciphertext: []byte("ciphertext")}
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != env.String() {
		t.Fatalf("MarshalBinary=%q String=%q", raw, env.String())
	}
	parsed, err := cryptox.ParseEnvelope(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Version != env.Version || parsed.Format != env.Format || parsed.KeyID != env.KeyID || !bytes.Equal(parsed.Ciphertext, env.Ciphertext) {
		t.Fatalf("parsed=%+v want=%+v", parsed, env)
	}
	if _, err := cryptox.ParseEnvelope([]byte("mc-enc:v99:bad")); !errors.Is(err, cryptox.ErrInvalidEnvelope) {
		t.Fatalf("unknown version err=%v", err)
	}
	if _, err := cryptox.ParseEnvelope([]byte("not-an-envelope")); !errors.Is(err, cryptox.ErrInvalidEnvelope) {
		t.Fatalf("malformed err=%v", err)
	}
	if _, err := cryptox.ParseEnvelope([]byte("mc-enc:v2::")); !errors.Is(err, cryptox.ErrInvalidEnvelope) {
		t.Fatalf("empty key id err=%v", err)
	}
}

func TestAEADSealOpenAADTamperUnknownKeyAndLegacyRead(t *testing.T) {
	ctx := context.Background()
	ring, masterKey := testMasterRing(t)
	store := cryptox.NewMemoryKeySetStore()
	manager, err := cryptox.NewKeySetManager(ring, store)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := manager.AEAD(ctx, "secrets")
	if err != nil {
		t.Fatal(err)
	}
	aad := []byte("tenant=acme|ref=secret://orders/password|v1")
	env, err := aead.Seal(ctx, []byte("top-secret"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if env.Version != cryptox.EnvelopeVersionTink || env.Format != cryptox.EnvelopeFormatTink || env.KeyID != "secrets" {
		t.Fatalf("envelope metadata=%+v", env)
	}
	if strings.Contains(string(env.Ciphertext), "top-secret") || strings.Contains(env.String(), "top-secret") {
		t.Fatal("ciphertext leaks plaintext")
	}
	parsed, err := cryptox.ParseEnvelope([]byte(env.String()))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := aead.Open(ctx, parsed, aad)
	if err != nil || string(plain) != "top-secret" {
		t.Fatalf("open=%q err=%v", plain, err)
	}
	if _, err := aead.Open(ctx, parsed, []byte("wrong-aad")); !errors.Is(err, cryptox.ErrAuthentication) {
		t.Fatalf("wrong AAD err=%v", err)
	}
	tampered := parsed
	tampered.Ciphertext = append([]byte(nil), parsed.Ciphertext...)
	tampered.Ciphertext[len(tampered.Ciphertext)-1] ^= 0xff
	if _, err := aead.Open(ctx, tampered, aad); !errors.Is(err, cryptox.ErrAuthentication) {
		t.Fatalf("tampered err=%v", err)
	}
	other, err := manager.AEAD(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := aead.Open(ctx, parsed, aad); err != nil || string(got) != "top-secret" {
		t.Fatalf("first aead after second keyset=%q err=%v", got, err)
	}
	_, foreignErr := other.Open(ctx, parsed, aad)
	if !errors.Is(foreignErr, cryptox.ErrUnknownKey) {
		t.Fatalf("foreign envelope err=%v", foreignErr)
	}
	if msg := foreignErr.Error(); strings.Contains(msg, "top-secret") || strings.Contains(msg, fmt.Sprintf("%x", masterKey[:4])) {
		t.Fatalf("error leaks secret or key material: %q", msg)
	}
	unknown := parsed
	unknown.KeyID = "missing"
	if _, err := aead.Open(ctx, unknown, aad); !errors.Is(err, cryptox.ErrUnknownKey) {
		t.Fatalf("unknown key err=%v", err)
	}

	// Legacy v1 envelope (old AES-GCM row with separate nonce) remains readable
	// through the facade using the master ring's existing key.
	subtle, err := aeadsubtle.NewAESGCM(masterKey)
	if err != nil {
		t.Fatal(err)
	}
	legacyCombined, err := subtle.Encrypt([]byte("legacy-value"), aad)
	if err != nil {
		t.Fatal(err)
	}
	legacy := cryptox.NewLegacyEnvelope("v1", legacyCombined[:12], legacyCombined[12:])
	if legacy.Version != cryptox.EnvelopeVersionLegacy || legacy.Format != cryptox.EnvelopeFormatLegacy {
		t.Fatalf("legacy envelope=%+v", legacy)
	}
	legacyParsed, err := cryptox.ParseEnvelope([]byte(legacy.String()))
	if err != nil {
		t.Fatal(err)
	}
	legacyPlain, err := aead.Open(ctx, legacyParsed, aad)
	if err != nil || string(legacyPlain) != "legacy-value" {
		t.Fatalf("legacy open=%q err=%v", legacyPlain, err)
	}
	if _, err := aead.Open(ctx, legacyParsed, []byte("wrong")); !errors.Is(err, cryptox.ErrAuthentication) {
		t.Fatalf("legacy wrong aad err=%v", err)
	}
	_ = masterKey
}

func TestMACComputeVerifyAndRotation(t *testing.T) {
	ctx := context.Background()
	ring, _ := testMasterRing(t)
	manager, err := cryptox.NewKeySetManager(ring, cryptox.NewMemoryKeySetStore())
	if err != nil {
		t.Fatal(err)
	}
	mac, err := manager.MAC(ctx, "backup-ids")
	if err != nil {
		t.Fatal(err)
	}
	tag, keyID, err := mac.Compute(ctx, []byte("message"))
	if err != nil || len(tag) == 0 || keyID != "backup-ids" {
		t.Fatalf("compute tag=%d keyID=%q err=%v", len(tag), keyID, err)
	}
	if err := mac.Verify(ctx, []byte("message"), tag); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := mac.Verify(ctx, []byte("other"), tag); !errors.Is(err, cryptox.ErrAuthentication) {
		t.Fatalf("wrong message err=%v", err)
	}
	if err := manager.RotateMAC(ctx, "backup-ids"); err != nil {
		t.Fatal(err)
	}
	rotated, err := manager.MAC(ctx, "backup-ids")
	if err != nil {
		t.Fatal(err)
	}
	if err := rotated.Verify(ctx, []byte("message"), tag); err != nil {
		t.Fatalf("rotated MAC must verify old tag: %v", err)
	}
	newTag, _, err := rotated.Compute(ctx, []byte("message"))
	if err != nil || bytes.Equal(newTag, tag) {
		t.Fatalf("rotated MAC did not use new key: err=%v", err)
	}
	if oldTag, _, err := mac.Compute(ctx, []byte("message")); err != nil || !bytes.Equal(oldTag, newTag) {
		t.Fatalf("existing MAC handle did not follow rotation: err=%v", err)
	}
}

func TestKeyRingRotateAndFileStoreRemainsEncryptedAndPersistent(t *testing.T) {
	ctx := context.Background()
	ring, _ := testMasterRing(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "keysets.json")
	store, err := cryptox.NewFileKeySetStore(path)
	if err != nil {
		t.Fatal(err)
	}
	manager, err := cryptox.NewKeySetManager(ring, store)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := manager.AEAD(ctx, "secrets")
	if err != nil {
		t.Fatal(err)
	}
	env, err := aead.Seal(ctx, []byte("persisted"), []byte("aad"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("AES")) || bytes.Contains(raw, []byte("persisted")) || bytes.Contains(raw, []byte("key")) {
		t.Fatalf("keyset store appears to contain cleartext material: %s", raw)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("keyset store mode=%o want 0600", st.Mode().Perm())
	}
	reloadedStore, err := cryptox.NewFileKeySetStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reloadedManager, err := cryptox.NewKeySetManager(ring, reloadedStore)
	if err != nil {
		t.Fatal(err)
	}
	reloadedAEAD, err := reloadedManager.AEAD(ctx, "secrets")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := reloadedAEAD.Open(ctx, env, []byte("aad"))
	if err != nil || string(plain) != "persisted" {
		t.Fatalf("reloaded open=%q err=%v", plain, err)
	}
	if err := ring.Rotate("v2", bytes.Repeat([]byte{0x22}, 32)); err != nil {
		t.Fatal(err)
	}
	if ring.ActiveKeyID() != "v2" {
		t.Fatalf("active=%q", ring.ActiveKeyID())
	}
	if err := manager.RewrapAll(ctx); err != nil {
		t.Fatal(err)
	}
	// Old master key may be removed after rewrapping; the keyset remains usable.
	freshRing, err := cryptox.NewMasterKeyRing("v2", map[string][]byte{"v2": bytes.Repeat([]byte{0x22}, 32)})
	if err != nil {
		t.Fatal(err)
	}
	freshManager, err := cryptox.NewKeySetManager(freshRing, reloadedStore)
	if err != nil {
		t.Fatal(err)
	}
	freshAEAD, err := freshManager.AEAD(ctx, "secrets")
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := freshAEAD.Open(ctx, env, []byte("aad")); err != nil || string(plain) != "persisted" {
		t.Fatalf("post-rotation open=%q err=%v", plain, err)
	}
}

func TestKeySetManagerConcurrentSealOpenAndRotate(t *testing.T) {
	ctx := context.Background()
	ring, _ := testMasterRing(t)
	manager, err := cryptox.NewKeySetManager(ring, cryptox.NewMemoryKeySetStore())
	if err != nil {
		t.Fatal(err)
	}
	aead, err := manager.AEAD(ctx, "concurrent")
	if err != nil {
		t.Fatal(err)
	}
	env, err := aead.Seal(ctx, []byte("data"), []byte("aad"))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				sealed, err := aead.Seal(ctx, []byte("data"), []byte("aad"))
				if err != nil {
					errs <- err
					return
				}
				plain, err := aead.Open(ctx, sealed, []byte("aad"))
				if err != nil || string(plain) != "data" {
					errs <- errors.New("concurrent roundtrip failed")
					return
				}
				if _, err := aead.Open(ctx, env, []byte("aad")); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := manager.RotateAEAD(ctx, "concurrent"); err != nil {
			errs <- err
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	rotated, err := manager.AEAD(ctx, "concurrent")
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := rotated.Open(ctx, env, []byte("aad")); err != nil || string(plain) != "data" {
		t.Fatalf("rotated open old=%q err=%v", plain, err)
	}
}
