package cryptox_test

import (
	"bytes"
	"testing"

	"github.com/tink-crypto/tink-go/v2/aead"
	aeadsubtle "github.com/tink-crypto/tink-go/v2/aead/subtle"
	"github.com/tink-crypto/tink-go/v2/daead"
	"github.com/tink-crypto/tink-go/v2/keyset"
	"github.com/tink-crypto/tink-go/v2/mac"
)

func TestTinkSpikeAEADMACDeterministicAndKeysetEnvelope(t *testing.T) {
	// AEAD AES-256-GCM with contextual AAD and rotation.
	handle, err := keyset.NewHandle(aead.AES256GCMKeyTemplate())
	if err != nil {
		t.Fatalf("aead handle: %v", err)
	}
	primitive, err := aead.New(handle)
	if err != nil {
		t.Fatalf("aead new: %v", err)
	}
	aad := []byte("tenant=acme|ref=secret|v1")
	ct, err := primitive.Encrypt([]byte("payload"), aad)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	plain, err := primitive.Decrypt(ct, aad)
	if err != nil || string(plain) != "payload" {
		t.Fatalf("decrypt=%q err=%v", plain, err)
	}
	if _, err := primitive.Decrypt(ct, []byte("wrong-aad")); err == nil {
		t.Fatal("wrong AAD accepted")
	}
	tampered := append([]byte(nil), ct...)
	tampered[len(tampered)-1] ^= 0x01
	if _, err := primitive.Decrypt(tampered, aad); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}

	// Encrypted keyset using the local KMS adapter backed by Tink subtle.
	masterKey := bytes.Repeat([]byte{0x42}, 32)
	wrongKey := bytes.Repeat([]byte{0x24}, 32)
	kms, err := aeadsubtle.NewAESGCM(masterKey)
	if err != nil {
		t.Fatal(err)
	}
	wrongKMS, err := aeadsubtle.NewAESGCM(wrongKey)
	if err != nil {
		t.Fatal(err)
	}
	var encrypted bytes.Buffer
	if err := handle.Write(keyset.NewBinaryWriter(&encrypted), kms); err != nil {
		t.Fatalf("keyset write: %v", err)
	}
	reopened, err := keyset.Read(keyset.NewBinaryReader(bytes.NewReader(encrypted.Bytes())), kms)
	if err != nil {
		t.Fatalf("keyset read: %v", err)
	}
	if _, err := keyset.Read(keyset.NewBinaryReader(bytes.NewReader(encrypted.Bytes())), wrongKMS); err == nil {
		t.Fatal("keyset opened with wrong master key")
	}
	reopenedAEAD, err := aead.New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopenedAEAD.Decrypt(ct, aad); err != nil {
		t.Fatalf("reopened keyset cannot decrypt previous ciphertext: %v", err)
	}

	manager := keyset.NewManagerFromHandle(reopened)
	newID, err := manager.Add(aead.AES256GCMKeyTemplate())
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.SetPrimary(newID); err != nil {
		t.Fatal(err)
	}
	rotated, err := manager.Handle()
	if err != nil {
		t.Fatal(err)
	}
	rotatedAEAD, err := aead.New(rotated)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rotatedAEAD.Decrypt(ct, aad); err != nil {
		t.Fatalf("rotated keyset cannot decrypt old ciphertext: %v", err)
	}

	// MAC HMAC-SHA256.
	macHandle, err := keyset.NewHandle(mac.HMACSHA256Tag256KeyTemplate())
	if err != nil {
		t.Fatal(err)
	}
	macPrimitive, err := mac.New(macHandle)
	if err != nil {
		t.Fatal(err)
	}
	tag, err := macPrimitive.ComputeMAC([]byte("message"))
	if err != nil {
		t.Fatal(err)
	}
	if err := macPrimitive.VerifyMAC(tag, []byte("message")); err != nil {
		t.Fatalf("verify mac: %v", err)
	}
	if err := macPrimitive.VerifyMAC(tag, []byte("other")); err == nil {
		t.Fatal("mac accepted for wrong message")
	}

	// Deterministic AEAD: AES-SIV provides a Tink equivalent for convergent mode.
	daeadHandle, err := keyset.NewHandle(daead.AESSIVKeyTemplate())
	if err != nil {
		t.Fatal(err)
	}
	deterministic, err := daead.New(daeadHandle)
	if err != nil {
		t.Fatal(err)
	}
	detAAD := []byte("tenant=acme|context=conv")
	det1, err := deterministic.EncryptDeterministically([]byte("same"), detAAD)
	if err != nil {
		t.Fatal(err)
	}
	det2, err := deterministic.EncryptDeterministically([]byte("same"), detAAD)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(det1, det2) {
		t.Fatal("AES-SIV deterministic ciphertext differs")
	}
	if _, err := deterministic.DecryptDeterministically(det1, []byte("wrong")); err == nil {
		t.Fatal("AES-SIV accepted wrong AAD")
	}
}
