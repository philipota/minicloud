package transit

import (
	"bytes"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/tink-crypto/tink-go/v2/aead"
	aeadsubtle "github.com/tink-crypto/tink-go/v2/aead/subtle"
	"github.com/tink-crypto/tink-go/v2/daead"
	"github.com/tink-crypto/tink-go/v2/keyset"
	tinkpb "github.com/tink-crypto/tink-go/v2/proto/tink_go_proto"
	"github.com/tink-crypto/tink-go/v2/tink"

	"github.com/philipota/minicloud/internal/domain"
)

const (
	transitKeySetPrefix  = "mc-tkey:v2:"
	tinkCiphertextMarker = "mc-tink:v1:"
)

func keysetTemplateFor(key domain.TransitKey) (*tinkpb.KeyTemplate, error) {
	if key.Convergent {
		return daead.AESSIVKeyTemplate(), nil
	}
	switch key.Type {
	case TypeAES128GCM:
		return aead.AES128GCMKeyTemplate(), nil
	case TypeAES256GCM:
		return aead.AES256GCMKeyTemplate(), nil
	case TypeChaCha20Poly1305:
		return aead.ChaCha20Poly1305KeyTemplate(), nil
	default:
		return nil, fmt.Errorf("%w: type de clé non supporté", ErrInvalid)
	}
}

func newKeysetFingerprint() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("transit: fingerprint generation failed")
	}
	return hex.EncodeToString(buf), nil
}

// sealKeySet encrypts a Tink keyset with the per-key/version wrap key derived
// from the service master key, binds it to the Transit key metadata via AAD,
// and stores only the encrypted keyset blob with an explicit format prefix.
func (s *Service) sealKeySet(key domain.TransitKey, version int, handle *keyset.Handle) (ciphertext, nonce []byte, fingerprint string, err error) {
	if handle == nil {
		return nil, nil, "", errors.New("transit: keyset unavailable")
	}
	wrapKey, err := deriveWrapKey(s.masterKey, key.TenantUID, key.UID, version)
	if err != nil {
		return nil, nil, "", errors.New("transit: key wrap unavailable")
	}
	defer clear(wrapKey)
	kms, err := aeadsubtle.NewAESGCM(wrapKey)
	if err != nil {
		return nil, nil, "", errors.New("transit: key wrap unavailable")
	}
	fingerprint, err = newKeysetFingerprint()
	if err != nil {
		return nil, nil, "", err
	}
	var buf bytes.Buffer
	if err := handle.WriteWithAssociatedData(keyset.NewBinaryWriter(&buf), kms, wrapAAD(key, version, fingerprint)); err != nil {
		return nil, nil, "", errors.New("transit: keyset encryption failed")
	}
	encoded := base64.RawStdEncoding.EncodeToString(buf.Bytes())
	out := make([]byte, 0, len(transitKeySetPrefix)+len(encoded))
	out = append(out, transitKeySetPrefix...)
	out = append(out, encoded...)
	return out, []byte{}, fingerprint, nil
}

// loadKeySet opens a persisted Tink keyset version. The bool reports whether
// the row uses the Tink keyset format; legacy wrapped-material rows return
// (nil, false, nil) and are handled by the compatibility path.
func (s *Service) loadKeySet(key domain.TransitKey, version domain.TransitKeyVersion) (*keyset.Handle, bool, error) {
	prefix := []byte(transitKeySetPrefix)
	if !bytes.HasPrefix(version.Ciphertext, prefix) {
		return nil, false, nil
	}
	if keyFingerprintFromSealed(version) == "" {
		return nil, true, fmt.Errorf("%w: empreinte de clé invalide", ErrAuthentication)
	}
	blob, err := base64.RawStdEncoding.DecodeString(string(version.Ciphertext[len(prefix):]))
	if err != nil || len(blob) == 0 {
		return nil, true, fmt.Errorf("%w: keyset invalide", ErrAuthentication)
	}
	wrapKey, err := deriveWrapKey(s.masterKey, key.TenantUID, key.UID, version.Version)
	if err != nil {
		return nil, true, fmt.Errorf("%w: clé de version illisible", ErrAuthentication)
	}
	defer clear(wrapKey)
	kms, err := aeadsubtle.NewAESGCM(wrapKey)
	if err != nil {
		return nil, true, fmt.Errorf("%w: clé de version illisible", ErrAuthentication)
	}
	handle, err := keyset.ReadWithAssociatedData(keyset.NewBinaryReader(bytes.NewReader(blob)), kms, wrapAAD(key, version.Version, version.KeyFingerprint))
	if err != nil {
		return nil, true, fmt.Errorf("%w: keyset illisible", ErrAuthentication)
	}
	return handle, true, nil
}

func aeadFromHandle(handle *keyset.Handle) (tink.AEAD, error) {
	primitive, err := aead.New(handle)
	if err != nil {
		return nil, fmt.Errorf("%w: primitive AEAD indisponible", ErrAuthentication)
	}
	return primitive, nil
}

func deterministicAEADFromHandle(handle *keyset.Handle) (tink.DeterministicAEAD, error) {
	primitive, err := daead.New(handle)
	if err != nil {
		return nil, fmt.Errorf("%w: primitive AEAD déterministe indisponible", ErrAuthentication)
	}
	return primitive, nil
}

func subtleAEADForKeyType(keyType string, material []byte) (tink.AEAD, error) {
	switch keyType {
	case TypeAES128GCM, TypeAES256GCM:
		primitive, err := aeadsubtle.NewAESGCM(material)
		if err != nil {
			return nil, fmt.Errorf("%w: clé AES invalide", ErrAuthentication)
		}
		return primitive, nil
	case TypeChaCha20Poly1305:
		primitive, err := aeadsubtle.NewChaCha20Poly1305(material)
		if err != nil {
			return nil, fmt.Errorf("%w: clé ChaCha20 invalide", ErrAuthentication)
		}
		return primitive, nil
	default:
		return nil, fmt.Errorf("%w: type de clé non supporté", ErrInvalid)
	}
}

// transitTinkAAD preserves the historical metadata/associated-data AAD and
// binds the derivation context for derived keys. Non-derived keys keep ignoring
// the context as before.
func transitTinkAAD(key domain.TransitKey, version int, contextBytes, associatedData []byte) []byte {
	aad := transitAAD(key, version, associatedData)
	if !key.Derived {
		return aad
	}
	out := make([]byte, 0, len(aad)+len("|context=")+8+len(contextBytes))
	out = append(out, aad...)
	out = append(out, "|context="...)
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(contextBytes)))
	out = append(out, length[:]...)
	out = append(out, contextBytes...)
	return out
}

// deriveSIVKey derives a 64-byte AES-SIV key for new deterministic writes
// under a legacy (pre-keyset) key version, preserving context isolation while
// using Tink's AES-SIV primitive.
func deriveSIVKey(material, contextBytes []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, material, nil, "minicloud-transit/tink-aessiv/v1|"+string(contextBytes), 64)
}
