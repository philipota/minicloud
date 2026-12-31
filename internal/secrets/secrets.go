package secrets

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	aeadsubtle "github.com/tink-crypto/tink-go/v2/aead/subtle"

	"github.com/philipota/minicloud/internal/cryptox"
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
	store   *store.Store
	kr      *Keyring
	ring    *cryptox.MasterKeyRing
	keysets *cryptox.KeySetManager
	mu      sync.RWMutex

	unifiedMu sync.RWMutex
	unified   UnifiedStore
}

const secretsKeySetName = "secrets"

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
	subtle, err := aeadsubtle.NewAESGCM(key)
	if err != nil {
		return nil, nil, errors.New("cipher unavailable")
	}
	combined, err := subtle.Encrypt(plaintext, aad)
	if err != nil || len(combined) < aeadsubtle.AESGCMIVSize {
		return nil, nil, errors.New("encryption failed")
	}
	return append([]byte(nil), combined[aeadsubtle.AESGCMIVSize:]...),
		append([]byte(nil), combined[:aeadsubtle.AESGCMIVSize]...), nil
}

func openWithKey(key, ciphertext, nonce, aad []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	if len(nonce) != aeadsubtle.AESGCMIVSize {
		return nil, errors.New("invalid secret nonce")
	}
	subtle, err := aeadsubtle.NewAESGCM(key)
	if err != nil {
		return nil, errors.New("cipher unavailable")
	}
	combined := make([]byte, 0, len(nonce)+len(ciphertext))
	combined = append(combined, nonce...)
	combined = append(combined, ciphertext...)
	plain, err := subtle.Decrypt(combined, aad)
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

func (s *Service) secretsAEAD(ctx context.Context) (cryptox.AEAD, error) {
	if s == nil || s.keysets == nil {
		return nil, errors.New("secret encryption unavailable")
	}
	aead, err := s.keysets.AEAD(ctx, secretsKeySetName)
	if err != nil {
		return nil, errors.New("secret encryption unavailable")
	}
	return aead, nil
}

func (s *Service) sealSecretTink(ctx context.Context, aad, plaintext []byte) (ciphertext, nonce []byte, keyID string, err error) {
	aead, err := s.secretsAEAD(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	return sealSecretWithAEAD(ctx, aead, aad, plaintext)
}

func sealSecretWithAEAD(ctx context.Context, aead cryptox.AEAD, aad, plaintext []byte) (ciphertext, nonce []byte, keyID string, err error) {
	env, err := aead.Seal(ctx, plaintext, aad)
	if err != nil {
		return nil, nil, "", errors.New("secret encryption failed")
	}
	raw, err := env.MarshalBinary()
	if err != nil {
		return nil, nil, "", errors.New("secret encryption failed")
	}
	return raw, []byte{}, secretsKeySetName, nil
}

func mapCryptOpenError(err error) error {
	if errors.Is(err, cryptox.ErrUnknownKey) {
		return ErrUnknownKey
	}
	return fmt.Errorf("secret authentication failed: %w", cryptox.ErrAuthentication)
}

// openRowWithAEAD decrypts a stored secret. Tink envelopes (mc-enc:v2) and
// legacy raw AES-GCM rows are both opened through the cryptox facade, keeping
// the historical AAD rules: pre-keyring rows (empty key id) use no AAD, while
// keyring rows bind tenant, ref and version.
func (s *Service) openRowWithAEAD(ctx context.Context, sec domain.Secret, aead cryptox.AEAD) ([]byte, error) {
	aad := secretAAD(sec.TenantUID, sec.Ref, sec.Version)
	if sec.KeyID == "" {
		aad = nil
	}
	if cryptox.IsEnvelope(sec.Ciphertext) {
		env, err := cryptox.ParseEnvelope(sec.Ciphertext)
		if err != nil {
			return nil, mapCryptOpenError(cryptox.ErrInvalidEnvelope)
		}
		if env.Version == cryptox.EnvelopeVersionTink {
			aad = secretAAD(sec.TenantUID, sec.Ref, sec.Version)
		}
		plain, err := aead.Open(ctx, env, aad)
		if err != nil {
			return nil, mapCryptOpenError(err)
		}
		return plain, nil
	}
	keyID := sec.KeyID
	if keyID == "" {
		keyID = KeyIDV1
	}
	env := cryptox.NewLegacyEnvelope(keyID, sec.Nonce, sec.Ciphertext)
	plain, err := aead.Open(ctx, env, aad)
	if err != nil {
		return nil, mapCryptOpenError(err)
	}
	return plain, nil
}

// openRow decrypts a stored secret using whichever envelope format the row
// carries (legacy raw AES-GCM or Tink v2).
func (s *Service) openRow(ctx context.Context, sec domain.Secret) ([]byte, error) {
	aead, err := s.secretsAEAD(ctx)
	if err != nil {
		return nil, err
	}
	return s.openRowWithAEAD(ctx, sec, aead)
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
	ciphertext, nonce, keyID, err := s.sealSecretTink(ctx, secretAAD(tenantUID, ref, version), plaintext)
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
	return s.openRow(ctx, sec)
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
	return s.openRow(ctx, sec)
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
	ciphertext, nonce, keyID, err := s.sealSecretTink(ctx, secretAAD(tenantUID, ref, newVersion), plaintext)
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
	ciphertext, nonce, keyID, err := s.sealSecretTink(ctx, secretAAD(tenantUID, ref, 1), plaintext)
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
	ciphertext, nonce, keyID, err := s.sealSecretTink(ctx, secretAAD(tenantUID, ref, newVersion), plaintext)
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

// PrepareMigration warms (and creates if absent) the Tink keyset used for new
// secret rows. Callers run it before opening an exclusive migration lock so no
// keyset storage access happens while the write connection is held.
func (s *Service) PrepareMigration(ctx context.Context) error {
	_, err := s.secretsAEAD(ctx)
	return err
}

// OpenLegacyRow decrypts a raw legacy AES-GCM row or a legacy mc-enc:v1
// envelope without creating or touching any Tink keyset. It is used by the
// resumable migration command and dry-run.
func (s *Service) OpenLegacyRow(sec domain.Secret) ([]byte, error) {
	if s == nil || s.ring == nil {
		return nil, errors.New("secret encryption unavailable")
	}
	aad := secretAAD(sec.TenantUID, sec.Ref, sec.Version)
	if sec.KeyID == "" {
		aad = nil
	}
	var env cryptox.Envelope
	if cryptox.IsEnvelope(sec.Ciphertext) {
		parsed, err := cryptox.ParseEnvelope(sec.Ciphertext)
		if err != nil || parsed.Version != cryptox.EnvelopeVersionLegacy {
			return nil, mapCryptOpenError(cryptox.ErrInvalidEnvelope)
		}
		env = parsed
	} else {
		keyID := sec.KeyID
		if keyID == "" {
			keyID = KeyIDV1
		}
		env = cryptox.NewLegacyEnvelope(keyID, sec.Nonce, sec.Ciphertext)
	}
	plain, err := s.ring.OpenLegacy(env, aad)
	if err != nil {
		return nil, mapCryptOpenError(err)
	}
	return plain, nil
}

// SealRow encrypts plaintext with the Tink keyset for the row's existing
// tenant/ref/version AAD without persisting it.
func (s *Service) SealRow(ctx context.Context, sec domain.Secret, plaintext []byte) (ciphertext, nonce []byte, keyID string, err error) {
	return s.sealSecretTink(ctx, secretAAD(sec.TenantUID, sec.Ref, sec.Version), plaintext)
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
