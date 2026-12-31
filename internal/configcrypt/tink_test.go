package configcrypt

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"strings"
	"testing"
)

func TestConfigCryptLegacyMarkerReadableAndNewMarkerLegacyCompatible(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	const pathValue = "json:legacy-field"
	// Frozen vector produced by the historical AES-256-GCM marker format.
	legacyMarker := "ENC[MC1,cHFyc3R1dnd4eXp7dvtK3JKJCqdTnwl19ozW/v8FSBmcUIjef4TG6o2wFCyuEdlv4Q]"
	plain, err := openField(key, legacyMarker, pathValue)
	if err != nil || string(plain) != `"legacy-config-value"` {
		t.Fatalf("legacy openField=%q err=%v", plain, err)
	}
	if _, err := openField(key, legacyMarker, "json:other-field"); err == nil {
		t.Fatal("legacy marker accepted under wrong path")
	}

	marker, err := sealField(key, []byte(`"new-config-value"`), pathValue)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(marker, markerStart) || !strings.HasSuffix(marker, markerEnd) {
		t.Fatalf("new marker format changed: %q", marker)
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSuffix(strings.TrimPrefix(marker, markerStart), markerEnd))
	if err != nil || len(raw) < 12+16 {
		t.Fatalf("new marker payload invalid: len=%d err=%v", len(raw), err)
	}
	// The historical AES-GCM decoder must still read new markers because the
	// wire layout (nonce||ciphertext, path AAD) is unchanged.
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	legacyRead, err := gcm.Open(nil, raw[:12], raw[12:], fieldAAD(pathValue))
	if err != nil || string(legacyRead) != `"new-config-value"` {
		t.Fatalf("legacy decoder read new marker=%q err=%v", legacyRead, err)
	}
	if _, err := openField(key, marker, "json:wrong-path"); err == nil {
		t.Fatal("new marker accepted under wrong path")
	}
	if got, err := openField(key, marker, pathValue); err != nil || string(got) != `"new-config-value"` {
		t.Fatalf("new marker roundtrip=%q err=%v", got, err)
	}
}
