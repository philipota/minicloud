package transit

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha3"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func transitTestMasterKey() [32]byte {
	var key [32]byte
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

func legacyWrapKey(master [32]byte, tenantUID, keyUID string, version int) []byte {
	info := "key/" + tenantUID + "/" + keyUID + "/v" + itoa(version)
	k, err := hkdf.Key(sha3.New256, master[:], []byte("minicloud-transit/v1"), info, 32)
	if err != nil {
		panic(err)
	}
	return k
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func legacyFingerprint(material []byte) string {
	sum := sha3.Sum256(material)
	return hex.EncodeToString(sum[:16])
}

func legacyWrapAAD(key domain.TransitKey, version int, fp string) []byte {
	return []byte("minicloud-transit:v1|keywrap|tenant=" + key.TenantUID + "|uid=" + key.UID +
		"|version=" + itoa(version) + "|type=" + key.Type + "|derived=" + boolStr(key.Derived) +
		"|convergent=" + boolStr(key.Convergent) + "|fingerprint=" + fp)
}

func boolStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func legacyTransitAAD(key domain.TransitKey, version int, aad []byte) []byte {
	prefix := "minicloud-transit:v1|cipher|tenant=" + key.TenantUID + "|uid=" + key.UID +
		"|name=" + key.Name + "|version=" + itoa(version) + "|type=" + key.Type +
		"|derived=" + boolStr(key.Derived) + "|convergent=" + boolStr(key.Convergent) + "|"
	out := append([]byte(prefix), aad...)
	return out
}

func createLegacyTransitKey(t *testing.T, st *store.Store, master [32]byte, tenant, name string, opts CreateKeyOptions, material []byte) domain.TransitKey {
	t.Helper()
	keyType, err := normalizeKeyType(opts.Type)
	if err != nil {
		t.Fatal(err)
	}
	key := domain.TransitKey{
		UID: "legacy-" + name, TenantUID: tenant, Name: name, Type: keyType,
		Derived: opts.Derived, Convergent: opts.Convergent, LatestVersion: 1,
		MinEncryptionVersion: 1, CreatedBy: "legacy",
	}
	wrapKey := legacyWrapKey(master, key.TenantUID, key.UID, 1)
	fp := legacyFingerprint(material)
	block, err := aes.NewCipher(wrapKey)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	for i := range nonce {
		nonce[i] = byte(i + 1)
	}
	wrapped := gcm.Seal(nil, nonce, material, legacyWrapAAD(key, 1, fp))
	version := domain.TransitKeyVersion{
		TenantUID: tenant, KeyUID: key.UID, Version: 1, KeyFingerprint: fp,
		Ciphertext: wrapped, Nonce: nonce,
	}
	if err := st.CreateTransitKey(context.Background(), key, version); err != nil {
		t.Fatal(err)
	}
	return key
}

func materialForKeyType(t *testing.T, keyType string, seed byte) []byte {
	t.Helper()
	size, err := keySize(keyType)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, size)
	for i := range out {
		out[i] = byte(int(seed) + i)
	}
	return out
}

func legacyEncryptCiphertext(t *testing.T, key domain.TransitKey, material, plaintext, contextBytes, aad []byte) string {
	t.Helper()
	size, err := keySize(key.Type)
	if err != nil {
		t.Fatal(err)
	}
	encKey := material
	var hmacKey []byte
	if key.Derived {
		deriveLen := size
		if key.Convergent {
			deriveLen += 32
		}
		derived, err := hkdf.Key(sha256.New, material, nil, string(contextBytes), deriveLen)
		if err != nil {
			t.Fatal(err)
		}
		encKey = derived[:size]
		hmacKey = derived[size:]
	}
	var rawAEAD cipher.AEAD
	switch key.Type {
	case TypeAES128GCM, TypeAES256GCM:
		block, err := aes.NewCipher(encKey)
		if err != nil {
			t.Fatal(err)
		}
		rawAEAD, err = cipher.NewGCM(block)
		if err != nil {
			t.Fatal(err)
		}
	case TypeChaCha20Poly1305:
		rawAEAD, err = chacha20poly1305.New(encKey)
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("unsupported legacy type")
	}
	nonce := make([]byte, rawAEAD.NonceSize())
	if key.Convergent {
		mac := hmac.New(sha256.New, hmacKey)
		_, _ = mac.Write(plaintext)
		_, _ = mac.Write(legacyTransitAAD(key, 1, aad))
		copy(nonce, mac.Sum(nil)[:len(nonce)])
	} else if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	sealed := rawAEAD.Seal(nil, nonce, plaintext, legacyTransitAAD(key, 1, aad))
	raw := append(nonce, sealed...)
	return "mc:v1:" + base64.StdEncoding.EncodeToString(raw)
}

func TestTransitLegacyCiphertextsReadableAndNewKeysetsUsed(t *testing.T) {
	ctx := context.Background()
	svc, st, ten := newTransitTest(t)
	master := transitTestMasterKey()

	// Non-derived legacy key and ciphertext.
	material := materialForKeyType(t, TypeAES256GCM, 0x11)
	legacyKey := createLegacyTransitKey(t, st, master, ten.UID, "legacy-aead", CreateKeyOptions{}, material)
	legacyCT := legacyEncryptCiphertext(t, legacyKey, material, []byte("legacy-payload"), nil, []byte("legacy-aad"))
	dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-aead", Ciphertext: legacyCT, AssociatedData: []byte("legacy-aad")})
	if err != nil || string(dec.Plaintext) != "legacy-payload" {
		t.Fatalf("legacy decrypt=%+v err=%v", dec, err)
	}
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-aead", Ciphertext: legacyCT, AssociatedData: []byte("wrong")}); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("legacy wrong aad err=%v", err)
	}
	// New encryption with an existing legacy key version still writes a Tink
	// envelope (derived from the legacy material via Tink primitives).
	enc, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "legacy-aead", Plaintext: []byte("new-under-legacy"), AssociatedData: []byte("aad")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc.Ciphertext, "mc:v1:") {
		t.Fatalf("new ciphertext prefix=%q", enc.Ciphertext)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc.Ciphertext, "mc:v1:"))
	if err != nil || !bytes.HasPrefix(raw, []byte(tinkCiphertextMarker)) {
		t.Fatalf("new ciphertext under legacy key not Tink: raw=%q err=%v", raw, err)
	}
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-aead", Ciphertext: enc.Ciphertext, AssociatedData: []byte("aad")}); err != nil || string(dec.Plaintext) != "new-under-legacy" {
		t.Fatalf("new decrypt=%+v err=%v", dec, err)
	}
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-aead", Ciphertext: legacyCT, AssociatedData: []byte("legacy-aad")}); err != nil || string(dec.Plaintext) != "legacy-payload" {
		t.Fatalf("legacy decrypt after new write=%+v err=%v", dec, err)
	}
	// Rotating creates a persisted Tink keyset version.
	if _, err := svc.RotateKey(ctx, ten.UID, "owner", "legacy-aead", 1, 0); err != nil {
		t.Fatal(err)
	}
	v2, err := st.GetTransitKeyVersion(ctx, ten.UID, legacyKey.UID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(v2.Ciphertext, []byte(transitKeySetPrefix)) || len(v2.Nonce) != 0 {
		t.Fatalf("rotated version not a Tink keyset: ciphertext prefix=%q nonce=%d", v2.Ciphertext[:min(20, len(v2.Ciphertext))], len(v2.Nonce))
	}
	encV2, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "legacy-aead", Plaintext: []byte("v2-tink"), AssociatedData: []byte("aad")})
	if err != nil || encV2.KeyVersion != 2 {
		t.Fatalf("encV2=%+v err=%v", encV2, err)
	}
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-aead", Ciphertext: encV2.Ciphertext, AssociatedData: []byte("aad")}); err != nil || string(dec.Plaintext) != "v2-tink" {
		t.Fatalf("decrypt v2=%+v err=%v", dec, err)
	}
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-aead", Ciphertext: legacyCT, AssociatedData: []byte("legacy-aad")}); err != nil || string(dec.Plaintext) != "legacy-payload" {
		t.Fatalf("old ciphertext after rotation=%+v err=%v", dec, err)
	}
}

func TestTransitLegacyDerivedAndConvergentCiphertextsRemainReadable(t *testing.T) {
	ctx := context.Background()
	svc, st, ten := newTransitTest(t)
	master := transitTestMasterKey()

	// Derived non-convergent legacy key.
	material := materialForKeyType(t, TypeAES256GCM, 0x21)
	legacyDerived := createLegacyTransitKey(t, st, master, ten.UID, "legacy-derived", CreateKeyOptions{Derived: true}, material)
	legacyCT := legacyEncryptCiphertext(t, legacyDerived, material, []byte("derived-old"), []byte("ctx"), []byte("aad"))
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-derived", Ciphertext: legacyCT, Context: []byte("ctx"), AssociatedData: []byte("aad")}); err != nil || string(dec.Plaintext) != "derived-old" {
		t.Fatalf("legacy derived decrypt=%+v err=%v", dec, err)
	}
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-derived", Ciphertext: legacyCT, Context: []byte("other"), AssociatedData: []byte("aad")}); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("legacy derived wrong ctx err=%v", err)
	}
	newDerived, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "legacy-derived", Plaintext: []byte("derived-new"), Context: []byte("ctx"), AssociatedData: []byte("aad")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-derived", Ciphertext: newDerived.Ciphertext, Context: []byte("other"), AssociatedData: []byte("aad")}); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("new derived wrong ctx err=%v", err)
	}
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-derived", Ciphertext: newDerived.Ciphertext, Context: []byte("ctx"), AssociatedData: []byte("aad")}); err != nil || string(dec.Plaintext) != "derived-new" {
		t.Fatalf("new derived decrypt=%+v err=%v", dec, err)
	}

	// Convergent legacy key.
	convMaterial := materialForKeyType(t, TypeAES256GCM, 0x31)
	legacyConv := createLegacyTransitKey(t, st, master, ten.UID, "legacy-conv", CreateKeyOptions{Derived: true, Convergent: true}, convMaterial)
	legacyConvCT := legacyEncryptCiphertext(t, legacyConv, convMaterial, []byte("same"), []byte("ctx"), []byte("aad"))
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-conv", Ciphertext: legacyConvCT, Context: []byte("ctx"), AssociatedData: []byte("aad")}); err != nil || string(dec.Plaintext) != "same" {
		t.Fatalf("legacy convergent decrypt=%+v err=%v", dec, err)
	}
	c1, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "legacy-conv", Plaintext: []byte("same"), Context: []byte("ctx"), AssociatedData: []byte("aad")})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := svc.Encrypt(ctx, ten.UID, "owner", EncryptRequest{Name: "legacy-conv", Plaintext: []byte("same"), Context: []byte("ctx"), AssociatedData: []byte("aad")})
	if err != nil {
		t.Fatal(err)
	}
	if c1.Ciphertext != c2.Ciphertext {
		t.Fatalf("new convergent with legacy key not deterministic")
	}
	if c1.Ciphertext == legacyConvCT {
		t.Fatalf("new convergent reused legacy ciphertext")
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(c1.Ciphertext, "mc:v1:"))
	if !bytes.HasPrefix(raw, []byte(tinkCiphertextMarker)) {
		t.Fatalf("new convergent ciphertext not Tink AES-SIV envelope: %q", raw)
	}
	if _, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-conv", Ciphertext: c1.Ciphertext, Context: []byte("other"), AssociatedData: []byte("aad")}); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("new convergent wrong ctx err=%v", err)
	}
	if dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: "legacy-conv", Ciphertext: legacyConvCT, Context: []byte("ctx"), AssociatedData: []byte("aad")}); err != nil || string(dec.Plaintext) != "same" {
		t.Fatalf("legacy convergent decrypt after new write=%+v err=%v", dec, err)
	}
}

func TestTransitKeysetRowsAreEncryptedAndTamperRejected(t *testing.T) {
	ctx := context.Background()
	svc, st, ten := newTransitTest(t)
	master := transitTestMasterKey()
	for _, tc := range []struct {
		name string
		opts CreateKeyOptions
	}{
		{"aes128", CreateKeyOptions{Type: TypeAES128GCM}},
		{"aes256", CreateKeyOptions{Type: TypeAES256GCM}},
		{"chacha", CreateKeyOptions{Type: TypeChaCha20Poly1305}},
		{"siv", CreateKeyOptions{Derived: true, Convergent: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, err := svc.CreateKey(ctx, ten.UID, "owner", tc.name, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			version, err := st.GetTransitKeyVersion(ctx, ten.UID, key.UID, 1)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(version.Ciphertext, []byte(transitKeySetPrefix)) || len(version.Nonce) != 0 {
				t.Fatalf("version not a Tink keyset envelope")
			}
			if bytes.Contains(version.Ciphertext, []byte("payload")) || bytes.Contains(version.Ciphertext, master[:]) {
				t.Fatalf("keyset storage leaked plaintext or master key")
			}
			req := EncryptRequest{Name: tc.name, Plaintext: []byte("payload"), Context: []byte("ctx"), AssociatedData: []byte("aad")}
			if !tc.opts.Derived {
				req.Context = nil
			}
			enc, err := svc.Encrypt(ctx, ten.UID, "owner", req)
			if err != nil {
				t.Fatal(err)
			}
			dec, err := svc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: tc.name, Ciphertext: enc.Ciphertext, Context: req.Context, AssociatedData: req.AssociatedData})
			if err != nil || string(dec.Plaintext) != "payload" {
				t.Fatalf("roundtrip=%+v err=%v", dec, err)
			}

			// Tampered keyset encryption key id/version fails authentication.
			tampered := version
			tampered.Ciphertext = append([]byte(nil), version.Ciphertext...)
			tampered.Ciphertext[len(tampered.Ciphertext)-2] ^= 0x01
			if _, _, err := svc.loadKeySet(key, tampered); !errors.Is(err, ErrAuthentication) {
				t.Fatalf("tampered keyset err=%v want ErrAuthentication", err)
			}
			// Wrong master key cannot open the keyset.
			wrongSvc, err := NewService(st, bytes.Repeat([]byte{0x7f}, 32))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := wrongSvc.Decrypt(ctx, ten.UID, "owner", DecryptRequest{Name: tc.name, Ciphertext: enc.Ciphertext, Context: req.Context, AssociatedData: req.AssociatedData}); !errors.Is(err, ErrAuthentication) {
				t.Fatalf("wrong master key err=%v want ErrAuthentication", err)
			}
		})
	}
}
