package secrets

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

// UnifiedStore is the optional KeyVault-backed storage layer used by
// secrets.Service. When configured, high-level Put/Reveal/Rotate/Delete calls
// route through the unified KeyVault repository so every ref is versioned and
// tracked by the canonical vault model. The encryption primitives and *Direct
// methods always operate on the central encrypted rows.
type UnifiedStore interface {
	PutSecretRef(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error)
	RevealSecretRef(ctx context.Context, tenantUID, ref string) ([]byte, error)
	RotateSecretRef(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error)
	DeleteSecretRef(ctx context.Context, tenantUID, ref string) error
}

// Service encrypts secret values with a versioned master-key keyring and binds
// each ciphertext to its tenant, ref and version via AAD so a record cannot be
// replayed under another identity.
type Service struct {
	store *store.Store
	kr    *Keyring
	mu    sync.RWMutex

	unifiedMu sync.RWMutex
	unified   UnifiedStore
}

// SetUnifiedStore wires the canonical KeyVault repository as the storage layer
// for high-level secret operations. Passing nil restores direct central-row
// behavior.
func (s *Service) SetUnifiedStore(u UnifiedStore) {
	if s == nil {
		return
	}
	s.unifiedMu.Lock()
	s.unified = u
	s.unifiedMu.Unlock()
}

func (s *Service) unifiedStore() UnifiedStore {
	if s == nil {
		return nil
	}
	s.unifiedMu.RLock()
	u := s.unified
	s.unifiedMu.RUnlock()
	return u
}

func LoadOrCreateKey(path string) ([]byte, error) {
	if raw, err := os.ReadFile(path); err == nil {
		if len(raw) != 32 {
			return nil, errors.New("master key must be 32 bytes")
		}
		st, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if st.Mode().Perm()&0o077 != 0 {
			return nil, errors.New("master key permissions must be 0600")
		}
		return raw, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, key, 0o600); err != nil {
		return nil, err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return nil, err
	}
	return key, nil
}

// NewService keeps the single-key constructor for existing callers: it wraps the
// key in a keyring whose only key is "v1".
func NewService(st *store.Store, masterKey []byte) (*Service, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	kr := &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: append([]byte(nil), masterKey...)}}
	return NewServiceWithKeyring(st, kr)
}

// secretAAD binds a ciphertext to its tenant, ref and version.
func secretAAD(tenantUID, ref string, version int) []byte {
	return []byte(tenantUID + "|" + ref + "|" + strconv.Itoa(version))
}

func sealWithKey(key, plaintext, aad []byte) (ciphertext, nonce []byte, err error) {
	if len(key) != 32 {
		return nil, nil, errors.New("master key must be 32 bytes")
	}
	var k [32]byte
	copy(k[:], key)
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	return gcm.Seal(nil, nonce, plaintext, aad), nonce, nil
}

func openWithKey(key, ciphertext, nonce, aad []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	var k [32]byte
	copy(k[:], key)
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("invalid secret nonce")
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, errors.New("secret authentication failed")
	}
	return plain, nil
}

func (s *Service) activeKey() (string, []byte) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	keyID := s.kr.ActiveKeyID
	// Return a defensive copy so callers can never mutate (or accidentally
	// alias) the keyring's internal key bytes.
	return keyID, append([]byte(nil), s.kr.Keys[keyID]...)
}

func (s *Service) keyFor(keyID string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key, ok := s.kr.Keys[keyID]
	if !ok || len(key) != 32 {
		return nil, ErrUnknownKey
	}
	return key, nil
}

// openRow decrypts a stored secret using the key version recorded on the row and
// the AAD derived from its tenant, ref and version. Legacy rows (empty key id)
// are decrypted with the v1 key and no AAD.
func (s *Service) openRow(sec domain.Secret) ([]byte, error) {
	if sec.KeyID == "" {
		key, err := s.keyFor(KeyIDV1)
		if err != nil {
			return nil, err
		}
		return openWithKey(key, sec.Ciphertext, sec.Nonce, nil)
	}
	key, err := s.keyFor(sec.KeyID)
	if err != nil {
		return nil, err
	}
	return openWithKey(key, sec.Ciphertext, sec.Nonce, secretAAD(sec.TenantUID, sec.Ref, sec.Version))
}

func (s *Service) Put(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error) {
	if u := s.unifiedStore(); u != nil {
		return u.PutSecretRef(ctx, tenantUID, scopeUID, ref, plaintext)
	}
	return s.PutDirect(ctx, tenantUID, scopeUID, ref, plaintext)
}

// PutDirect writes a central encrypted row without routing through the
// unified KeyVault repository. It is used by the repository itself.
func (s *Service) PutDirect(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error) {
	uid, err := domain.NewUID()
	if err != nil {
		return domain.Secret{}, err
	}
	const version = 1
	keyID, key := s.activeKey()
	ciphertext, nonce, err := sealWithKey(key, plaintext, secretAAD(tenantUID, ref, version))
	if err != nil {
		return domain.Secret{}, err
	}
	sec := domain.Secret{UID: uid, TenantUID: tenantUID, ScopeUID: scopeUID, Ref: ref, Version: version, KeyID: keyID, Ciphertext: ciphertext, Nonce: nonce, CreatedAt: time.Now().UTC()}
	if err := s.store.CreateSecret(ctx, sec); err != nil {
		return domain.Secret{}, err
	}
	return sec, nil
}

func (s *Service) Reveal(ctx context.Context, tenantUID, ref string) ([]byte, error) {
	if u := s.unifiedStore(); u != nil {
		return u.RevealSecretRef(ctx, tenantUID, ref)
	}
	return s.RevealDirect(ctx, tenantUID, ref)
}

// RevealDirect reads a central encrypted row directly.
func (s *Service) RevealDirect(ctx context.Context, tenantUID, ref string) ([]byte, error) {
	sec, err := s.store.GetSecretForTenant(ctx, tenantUID, ref)
	if err != nil {
		return nil, err
	}
	return s.openRow(sec)
}

// RevealVersion returns the plaintext of a provider-generated secret only when
// its stored integer version matches the requested version; otherwise it returns
// a not-found error so a stale pinned version never silently resolves to the
// current value. KeyVault versioned refs (baseRef+"@"+version) are distinct
// stored rows resolved by Reveal and are unaffected. A non-integer version is
// treated as not-found.
func (s *Service) RevealVersion(ctx context.Context, tenantUID, ref, version string) ([]byte, error) {
	n, err := strconv.Atoi(strings.TrimSpace(version))
	if err != nil || n < 1 {
		return nil, store.ErrNotFound
	}
	sec, err := s.store.GetSecretForTenant(ctx, tenantUID, ref)
	if err != nil {
		return nil, err
	}
	if sec.Version != n {
		return nil, store.ErrNotFound
	}
	return s.openRow(sec)
}

func (s *Service) Rotate(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error) {
	if u := s.unifiedStore(); u != nil {
		return u.RotateSecretRef(ctx, tenantUID, ref, plaintext)
	}
	return s.RotateDirect(ctx, tenantUID, ref, plaintext)
}

// RotateDirect rotates a central encrypted row directly.
func (s *Service) RotateDirect(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error) {
	existing, err := s.store.GetSecretForTenant(ctx, tenantUID, ref)
	if err != nil {
		return domain.Secret{}, err
	}
	newVersion := existing.Version + 1
	keyID, key := s.activeKey()
	ciphertext, nonce, err := sealWithKey(key, plaintext, secretAAD(tenantUID, ref, newVersion))
	if err != nil {
		return domain.Secret{}, err
	}
	sec, err := s.store.RotateSecretForTenant(ctx, tenantUID, ref, ciphertext, nonce, keyID, newVersion)
	if err != nil {
		return domain.Secret{}, fmt.Errorf("rotate secret: %w", err)
	}
	return sec, nil
}

func (s *Service) Delete(ctx context.Context, tenantUID, ref string) error {
	if u := s.unifiedStore(); u != nil {
		return u.DeleteSecretRef(ctx, tenantUID, ref)
	}
	return s.DeleteDirect(ctx, tenantUID, ref)
}

// DeleteDirect deletes a central encrypted row directly.
func (s *Service) DeleteDirect(ctx context.Context, tenantUID, ref string) error {
	if err := s.store.DeleteSecretForTenant(ctx, tenantUID, ref); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// SealSecret encrypts plaintext for ref (with AAD bound to tenant/ref/version 1)
// and returns the row without storing it. The caller is responsible for
// persisting it, typically as part of an atomic multi-row transaction.
func (s *Service) SealSecret(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error) {
	uid, err := domain.NewUID()
	if err != nil {
		return domain.Secret{}, err
	}
	keyID, key := s.activeKey()
	ciphertext, nonce, err := sealWithKey(key, plaintext, secretAAD(tenantUID, ref, 1))
	if err != nil {
		return domain.Secret{}, err
	}
	return domain.Secret{UID: uid, TenantUID: tenantUID, ScopeUID: scopeUID, Ref: ref, Version: 1, KeyID: keyID, Ciphertext: ciphertext, Nonce: nonce, CreatedAt: time.Now().UTC()}, nil
}

// RotateSecretSeal reads the existing row for ref and encrypts plaintext as its
// next version, returning the updated row without storing it. The caller is
// responsible for persisting it, typically as part of an atomic multi-row
// transaction.
func (s *Service) RotateSecretSeal(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error) {
	existing, err := s.store.GetSecretForTenant(ctx, tenantUID, ref)
	if err != nil {
		return domain.Secret{}, err
	}
	newVersion := existing.Version + 1
	keyID, key := s.activeKey()
	ciphertext, nonce, err := sealWithKey(key, plaintext, secretAAD(tenantUID, ref, newVersion))
	if err != nil {
		return domain.Secret{}, err
	}
	existing.Ciphertext = ciphertext
	existing.Nonce = nonce
	existing.KeyID = keyID
	existing.Version = newVersion
	existing.CreatedAt = time.Now().UTC()
	return existing, nil
}

// Seal chiffre des données arbitraires avec la clé maîtresse (AES-256-GCM),
// sans AAD. Rétrocompatible avec le format pré-keyring.
func Seal(masterKey, plaintext []byte) (ciphertext, nonce []byte, err error) {
	return sealWithKey(masterKey, plaintext, nil)
}

// Open déchiffre des données scellées par Seal, sans AAD.
func Open(masterKey, ciphertext, nonce []byte) ([]byte, error) {
	return openWithKey(masterKey, ciphertext, nonce, nil)
}
