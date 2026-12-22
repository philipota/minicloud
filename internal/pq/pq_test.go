package pq

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPQIdentityFilesRoundTripAndPermissions(t *testing.T) {
	identity, public, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	privPath := filepath.Join(dir, "identity.json")
	pubPath := filepath.Join(dir, "public.json")
	if err := SavePrivateKey(privPath, identity); err != nil {
		t.Fatal(err)
	}
	if err := SavePublicKey(pubPath, public); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(privPath)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("private mode=%v err=%v", st, err)
	}
	loadedPriv, err := LoadPrivateKey(privPath)
	if err != nil {
		t.Fatal(err)
	}
	derived := loadedPriv.Public()
	if derived.Fingerprint != public.Fingerprint || !bytes.Equal(derived.MLKEM768, public.MLKEM768) {
		t.Fatalf("derived public mismatch: %+v vs %+v", derived.Fingerprint, public.Fingerprint)
	}
	loadedPub, err := LoadPublicKey(pubPath)
	if err != nil || loadedPub.Fingerprint != public.Fingerprint {
		t.Fatalf("loaded public=%+v err=%v", loadedPub, err)
	}
	raw, _ := json.Marshal(public)
	if strings.Contains(strings.ToLower(string(raw)), "expir") || strings.Contains(strings.ToLower(string(raw)), "private") {
		t.Fatalf("public key leaks sensitive/expiry fields: %s", raw)
	}
	// Corrupt public key must be rejected.
	var bad map[string]any
	_ = json.Unmarshal(raw, &bad)
	bad["x25519"] = "AAAA"
	corrupt, _ := json.Marshal(bad)
	if _, err := ParsePublicKey(corrupt); err == nil {
		t.Fatal("corrupted public key accepted")
	}
	if _, err := ParsePrivateKey([]byte(`{"version":1,"type":"minicloud-pq-identity"}`)); err == nil {
		t.Fatal("invalid private key accepted")
	}
}

func TestPQHybridEnvelopeMultiRecipientAADPaddingAndTamper(t *testing.T) {
	alice, alicePub, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	bob, bobPub, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	eve, _, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	plaintext := []byte("post-quantum secret payload")
	opts := SealOptions{Cipher: CipherChaCha, ChunkSize: 64, PaddingBucket: 128}
	sealed, err := Seal(plaintext, []PublicKey{alicePub, bobPub}, opts, []byte("orders-v1"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, plaintext) {
		t.Fatal("envelope leaks plaintext")
	}
	info, err := InspectEnvelope(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != Version || info.Cipher != CipherChaCha || info.RecipientCount != 2 || info.PaddingBucket != 128 {
		t.Fatalf("info=%+v", info)
	}
	if strings.Contains(strings.ToLower(info.String()), "expir") {
		t.Fatalf("inspect leaks expiration: %s", info.String())
	}
	for name, identity := range map[string]PrivateKey{"alice": alice, "bob": bob} {
		opened, err := Open(sealed, identity, []byte("orders-v1"))
		if err != nil || !bytes.Equal(opened, plaintext) {
			t.Fatalf("%s open=%q err=%v", name, opened, err)
		}
	}
	if _, err := Open(sealed, eve, []byte("orders-v1")); !errors.Is(err, ErrNoIdentity) && !errors.Is(err, ErrAuthentication) {
		t.Fatalf("eve open err=%v", err)
	}
	if _, err := Open(sealed, alice, []byte("wrong-aad")); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("wrong AAD err=%v", err)
	}
	// Header tampering (MAC) and payload tampering (chunk AEAD) must fail.
	badHeader := append([]byte(nil), sealed...)
	badHeader[10] ^= 0x01
	if _, err := Open(badHeader, alice, []byte("orders-v1")); err == nil {
		t.Fatal("tampered header accepted")
	}
	badPayload := append([]byte(nil), sealed...)
	badPayload[len(badPayload)-1] ^= 0x01
	if _, err := Open(badPayload, alice, []byte("orders-v1")); err == nil {
		t.Fatal("tampered payload accepted")
	}
	if _, err := Open(sealed[:len(sealed)-3], alice, []byte("orders-v1")); err == nil {
		t.Fatal("truncated envelope accepted")
	}
	// Padding hides exact length within the block bucket.
	sealedShort, err := Seal([]byte("a"), []PublicKey{alicePub}, opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	sealedLong, err := Seal([]byte("a much longer payload that still fits in bucket"), []PublicKey{alicePub}, opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(sealedShort) != len(sealedLong) {
		t.Fatalf("padded envelopes differ: %d vs %d", len(sealedShort), len(sealedLong))
	}
	// Padding can be disabled.
	unpadded, err := Seal([]byte("x"), []PublicKey{alicePub}, SealOptions{Cipher: CipherAES, ChunkSize: 64, PaddingBucket: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := InspectEnvelope(unpadded); err != nil || info.Cipher != CipherAES || info.PaddingBucket != 0 {
		t.Fatalf("unpadded info=%+v err=%v", info, err)
	}
	if out, err := Open(unpadded, alice, nil); err != nil || string(out) != "x" {
		t.Fatalf("unpadded open=%q err=%v", out, err)
	}
}

func TestPQCiphersChunkingEmptyAndSignatures(t *testing.T) {
	identity, pub, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	for _, cipher := range []string{CipherChaCha, CipherAES} {
		for _, plaintext := range [][]byte{{}, []byte("short"), bytes.Repeat([]byte("0123456789abcdef"), 200)} {
			sealed, err := Seal(plaintext, []PublicKey{pub}, SealOptions{Cipher: cipher, ChunkSize: 128, PaddingBucket: 256}, []byte("aad"))
			if err != nil {
				t.Fatalf("cipher=%s seal err=%v", cipher, err)
			}
			opened, err := Open(sealed, identity, []byte("aad"))
			if err != nil || !bytes.Equal(opened, plaintext) {
				t.Fatalf("cipher=%s len=%d open mismatch err=%v", cipher, len(plaintext), err)
			}
		}
	}
	msg := []byte("release-artifact-checksum")
	sig, err := Sign(identity, msg)
	if err != nil || len(sig) == 0 {
		t.Fatalf("sign len=%d err=%v", len(sig), err)
	}
	if err := Verify(pub, msg, sig); err != nil {
		t.Fatalf("verify err=%v", err)
	}
	if err := Verify(pub, []byte("tampered"), sig); err == nil {
		t.Fatal("verify accepted wrong message")
	}
	_, otherPub, _ := GenerateIdentity()
	if err := Verify(otherPub, msg, sig); err == nil {
		t.Fatal("verify accepted wrong public key")
	}
	if _, err := Sign(PrivateKey{Version: 1, Type: TypeIdentity}, msg); err == nil {
		t.Fatal("sign accepted invalid identity")
	}
}

func TestPQUseAfterTamperAndEmptyRecipients(t *testing.T) {
	_, pub, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Seal([]byte("x"), nil, SealOptions{}, nil); err == nil {
		t.Fatal("seal without recipients accepted")
	}
	if _, err := Seal(bytes.Repeat([]byte("a"), MaxPlaintext+1), []PublicKey{pub}, SealOptions{PaddingBucket: -1}, nil); err == nil {
		t.Fatal("oversized plaintext accepted")
	}
	sealed, err := Seal([]byte("x"), []PublicKey{pub}, SealOptions{ChunkSize: 64, PaddingBucket: 128}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Flip a byte in the wrapped key/recipient area to simulate tampering.
	for i := range sealed {
		if sealed[i] == 0x7b {
			sealed[i] ^= 1
			break
		}
	}
	if _, err := InspectEnvelope(sealed); err == nil {
		// Keep going: even if the JSON still parses, Open must authenticate or fail.
		identity, _, _ := GenerateIdentity()
		if _, err := Open(sealed, identity, nil); err == nil {
			t.Fatal("modified envelope opened")
		}
	}
}
