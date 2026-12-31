package secrets

import (
	"context"
	"errors"
	"fmt"

	"github.com/philipota/minicloud/internal/cryptox"
	"github.com/philipota/minicloud/internal/store"
)

// KeyIDV1 is the key id assigned to the legacy single 32-byte master-key file.
const KeyIDV1 = "v1"

// masterKeyRotationLockID serialises master-key rotation across instances so a
// single rotator re-encrypts rows at a time.
const masterKeyRotationLockID int64 = 0x4d434b52 // "MCKR"

// ErrUnknownKey is returned when a row references a key id that is not present
// in the keyring.
var ErrUnknownKey = errors.New("unknown master key id")

// Keyring holds the master-key versions used to seal and open secrets. The
// active key seals new writes; the other keys are retained only to open rows
// that have not yet been re-encrypted during an online rotation. Key bytes are
// never logged or returned in error messages.
type Keyring struct {
	ActiveKeyID string
	Keys        map[string][]byte
}

// LoadOrCreateKeyring loads an existing 32-byte master-key file as key version
// "v1" (the legacy format), or creates a new random key file atomically with
// 0600 permissions. It never logs key bytes.
func LoadOrCreateKeyring(path string) (*Keyring, error) {
	raw, err := LoadOrCreateKey(path)
	if err != nil {
		return nil, err
	}
	return &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: raw}}, nil
}

// NewServiceWithKeyring builds a Service from an in-memory keyring. The active
// key must be present and 32 bytes; every key in the keyring is validated to be
// 32 bytes so a malformed key is rejected up front rather than at decrypt time.
func NewServiceWithKeyring(st *store.Store, kr *Keyring) (*Service, error) {
	if kr == nil {
		return nil, errors.New("keyring is nil")
	}
	if kr.ActiveKeyID == "" {
		return nil, errors.New("keyring has no active key id")
	}
	if kr.Keys == nil {
		return nil, errors.New("keyring has no keys")
	}
	if _, ok := kr.Keys[kr.ActiveKeyID]; !ok {
		return nil, errors.New("keyring active key is missing")
	}
	for id, k := range kr.Keys {
		if len(k) != 32 {
			return nil, fmt.Errorf("master key %q must be 32 bytes", id)
		}
	}
	ring, err := cryptox.NewMasterKeyRing(kr.ActiveKeyID, kr.Keys)
	if err != nil {
		return nil, errors.New("invalid master keyring")
	}
	keysets, err := cryptox.NewKeySetManager(ring, newStoreKeySetStore(st))
	if err != nil {
		return nil, errors.New("secret keysets unavailable")
	}
	return &Service{store: st, kr: kr, ring: ring, keysets: keysets}, nil
}

// RotateMasterKey adds newKey under newKeyID to the keyring, re-encrypts every
// secret row in place under a database advisory lock, then switches the active
// key. Reveal keeps working across old and new key versions while the rotation
// runs because the keyring retains both. It returns the number of rows
// re-encrypted. Key bytes are never logged.
func (s *Service) RotateMasterKey(ctx context.Context, newKeyID string, newKey []byte) (int, error) {
	if len(newKey) != 32 {
		return 0, errors.New("master key must be 32 bytes")
	}
	if newKeyID == "" {
		return 0, errors.New("master key id must not be empty")
	}
	if newKeyID == KeyIDV1 {
		return 0, errors.New("master key id v1 is reserved for the legacy key")
	}

	// Add the new key first without switching the active key, so reads of
	// already-rotated rows keep working while re-encryption is in progress.
	s.mu.Lock()
	if err := s.ring.AddKey(newKeyID, newKey); err != nil {
		s.mu.Unlock()
		return 0, errors.New("master key id invalid")
	}
	s.kr.Keys[newKeyID] = append([]byte(nil), newKey...)
	s.mu.Unlock()

	// Ensure the data keyset is loaded and cached before opening the database
	// advisory lock. On SQLite the lock holds the single write connection, so
	// keyset storage access must already be warm.
	aead, err := s.secretsAEAD(ctx)
	if err != nil {
		return 0, err
	}

	var rotated int
	err = s.store.WithAdvisoryLock(ctx, masterKeyRotationLockID, func(ctx context.Context, rot store.SecretRotator) error {
		rows, err := rot.ListSecrets(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			plain, err := s.openRowWithAEAD(ctx, row, aead)
			if err != nil {
				return fmt.Errorf("master key rotation: open secret %s: %w", row.UID, err)
			}
			ct, nonce, keyID, err := sealSecretWithAEAD(ctx, aead, secretAAD(row.TenantUID, row.Ref, row.Version), plain)
			if err != nil {
				return err
			}
			if err := rot.UpdateSecretCiphertext(ctx, row.UID, ct, nonce, keyID); err != nil {
				return err
			}
			rotated++
		}
		return nil
	})
	if err != nil {
		// Leave the active key unchanged; the partially rotated rows remain
		// readable because both keys are still in the keyring.
		return rotated, err
	}
	if err := s.keysets.RewrapAllTo(ctx, newKeyID); err != nil {
		return rotated, errors.New("master key rotation: keyset rewrap failed")
	}

	s.mu.Lock()
	if err := s.ring.Activate(newKeyID); err != nil {
		s.mu.Unlock()
		return rotated, errors.New("master key rotation: active key unavailable")
	}
	s.kr.ActiveKeyID = newKeyID
	s.mu.Unlock()
	return rotated, nil
}
