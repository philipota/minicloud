// Package cryptox is MiniCloud's versioned cryptography facade. Callers use
// AEAD/MAC and envelopes without depending on Tink types; the implementation
// stores encrypted Tink keysets and keeps the legacy AES-GCM envelope readable.
package cryptox

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"

	aeadsubtle "github.com/tink-crypto/tink-go/v2/aead/subtle"
)

var (
	ErrInvalidEnvelope   = errors.New("cryptox: invalid envelope")
	ErrAuthentication    = errors.New("cryptox: authentication failed")
	ErrUnknownKey        = errors.New("cryptox: unknown key")
	ErrInvalidKey        = errors.New("cryptox: invalid key")
	ErrKeySetUnavailable = errors.New("cryptox: key set unavailable")
	ErrKeySetKind        = errors.New("cryptox: key set kind mismatch")
	ErrKeySetNotFound    = errors.New("cryptox: key set not found")
)

// AEAD seals new values into a versioned Tink envelope and opens both Tink
// envelopes and legacy v1 envelopes. All errors are sanitized and never carry
// keys, plaintext or raw ciphertext.
type AEAD interface {
	Seal(ctx context.Context, plaintext, aad []byte) (Envelope, error)
	Open(ctx context.Context, envelope Envelope, aad []byte) ([]byte, error)
}

// MAC computes and verifies authentication tags with a Tink HMAC keyset.
type MAC interface {
	Compute(ctx context.Context, message []byte) ([]byte, string, error)
	Verify(ctx context.Context, message, tag []byte) error
}

// KMSAEAD is the narrow local-KMS primitive used to encrypt/decrypt Tink
// keyset material. It matches Tink's AEAD primitive methods.
type KMSAEAD interface {
	Encrypt(plaintext, additionalData []byte) ([]byte, error)
	Decrypt(ciphertext, additionalData []byte) ([]byte, error)
}

// MasterKeyRing holds the 32-byte master keys used to protect Tink keysets and
// legacy v1 envelopes. The active key encrypts new keysets; older keys remain
// available for reading legacy keysets until rotation is complete. Key bytes
// are never returned to callers or included in errors.
type MasterKeyRing struct {
	mu     sync.RWMutex
	active string
	keys   map[string][]byte
}

// NewMasterKeyRing builds a master key ring. The active key must be present and
// every key must be exactly 32 bytes.
func NewMasterKeyRing(activeKeyID string, keys map[string][]byte) (*MasterKeyRing, error) {
	if activeKeyID == "" {
		return nil, ErrInvalidKey
	}
	if len(keys) == 0 {
		return nil, ErrInvalidKey
	}
	copied := make(map[string][]byte, len(keys))
	for id, key := range keys {
		if id == "" || len(key) != 32 {
			return nil, ErrInvalidKey
		}
		copied[id] = append([]byte(nil), key...)
	}
	if _, ok := copied[activeKeyID]; !ok {
		return nil, ErrUnknownKey
	}
	return &MasterKeyRing{active: activeKeyID, keys: copied}, nil
}

// ActiveKeyID returns the master key version used for new keyset encryptions.
func (r *MasterKeyRing) ActiveKeyID() string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.active
}

// AddKey stores newKey under newKeyID without changing the active key. It is
// used while re-encrypting rows and keysets during a master-key rotation.
func (r *MasterKeyRing) AddKey(newKeyID string, newKey []byte) error {
	if r == nil || newKeyID == "" || len(newKey) != 32 {
		return ErrInvalidKey
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.keys[newKeyID] = append([]byte(nil), newKey...)
	return nil
}

// Activate selects an already-loaded key as the active master key.
func (r *MasterKeyRing) Activate(keyID string) error {
	if r == nil || keyID == "" {
		return ErrUnknownKey
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.keys[keyID]; !ok {
		return ErrUnknownKey
	}
	r.active = keyID
	return nil
}

// Rotate adds newKey under newKeyID and makes it active. Existing keys remain
// readable until callers migrate their keysets and drop them.
func (r *MasterKeyRing) Rotate(newKeyID string, newKey []byte) error {
	if r == nil || newKeyID == "" || len(newKey) != 32 {
		return ErrInvalidKey
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.keys[newKeyID] = append([]byte(nil), newKey...)
	r.active = newKeyID
	return nil
}

// WithKey invokes fn with the local KMS AEAD bound to keyID without exposing
// key bytes.
func (r *MasterKeyRing) WithKey(keyID string, fn func(KMSAEAD) error) error {
	if fn == nil {
		return ErrUnknownKey
	}
	kms, err := r.withKMS(keyID)
	if err != nil {
		return err
	}
	return fn(kms)
}

func (r *MasterKeyRing) withKMS(keyID string) (*aeadsubtle.AESGCM, error) {
	key, err := r.rawKey(keyID)
	if err != nil {
		return nil, err
	}
	subtle, err := aeadsubtle.NewAESGCM(key)
	if err != nil {
		clear(key)
		return nil, ErrInvalidKey
	}
	clear(key)
	return subtle, nil
}

func (r *MasterKeyRing) rawKey(keyID string) ([]byte, error) {
	if r == nil || keyID == "" {
		return nil, ErrUnknownKey
	}
	r.mu.RLock()
	key, ok := r.keys[keyID]
	if ok {
		key = append([]byte(nil), key...)
	}
	r.mu.RUnlock()
	if !ok || len(key) != 32 {
		return nil, ErrUnknownKey
	}
	return key, nil
}

// OpenLegacy decrypts a legacy v1 envelope using the key version recorded in
// the envelope and the supplied AAD. It is read-only and never creates keysets.
func (r *MasterKeyRing) OpenLegacy(env Envelope, aad []byte) ([]byte, error) {
	return r.legacyOpen(env, aad)
}

func (r *MasterKeyRing) legacyOpen(env Envelope, aad []byte) ([]byte, error) {
	if env.Version != EnvelopeVersionLegacy || env.Format != EnvelopeFormatLegacy {
		return nil, ErrInvalidEnvelope
	}
	keyID := env.KeyID
	subtle, err := r.withKMS(keyID)
	if err != nil {
		return nil, ErrUnknownKey
	}
	combined := make([]byte, 0, len(env.Nonce)+len(env.Ciphertext))
	combined = append(combined, env.Nonce...)
	combined = append(combined, env.Ciphertext...)
	plain, err := subtle.Decrypt(combined, aad)
	if err != nil {
		return nil, ErrAuthentication
	}
	return plain, nil
}

func randomBytes(n int) ([]byte, error) {
	if n <= 0 {
		return nil, fmt.Errorf("cryptox: invalid random length")
	}
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return nil, errors.New("cryptox: random source unavailable")
	}
	return buf, nil
}
