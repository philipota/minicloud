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
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

type Service struct {
	store *store.Store
	key   [32]byte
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

func NewService(st *store.Store, masterKey []byte) (*Service, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	var key [32]byte
	copy(key[:], masterKey)
	return &Service{store: st, key: key}, nil
}

func (s *Service) seal(plaintext []byte) (ciphertext, nonce []byte, err error) {
	block, err := aes.NewCipher(s.key[:])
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
	return gcm.Seal(nil, nonce, plaintext, nil), nonce, nil
}

func (s *Service) open(ciphertext, nonce []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.key[:])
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
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errors.New("secret authentication failed")
	}
	return plain, nil
}

func (s *Service) Put(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error) {
	uid, err := domain.NewUID()
	if err != nil {
		return domain.Secret{}, err
	}
	ciphertext, nonce, err := s.seal(plaintext)
	if err != nil {
		return domain.Secret{}, err
	}
	sec := domain.Secret{UID: uid, TenantUID: tenantUID, ScopeUID: scopeUID, Ref: ref, Version: 1, Ciphertext: ciphertext, Nonce: nonce, CreatedAt: time.Now().UTC()}
	if err := s.store.CreateSecret(ctx, sec); err != nil {
		return domain.Secret{}, err
	}
	return sec, nil
}

func (s *Service) Reveal(ctx context.Context, tenantUID, ref string) ([]byte, error) {
	sec, err := s.store.GetSecretForTenant(ctx, tenantUID, ref)
	if err != nil {
		return nil, err
	}
	return s.open(sec.Ciphertext, sec.Nonce)
}

func (s *Service) Rotate(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error) {
	ciphertext, nonce, err := s.seal(plaintext)
	if err != nil {
		return domain.Secret{}, err
	}
	sec, err := s.store.RotateSecretForTenant(ctx, tenantUID, ref, ciphertext, nonce)
	if err != nil {
		return domain.Secret{}, fmt.Errorf("rotate secret: %w", err)
	}
	return sec, nil
}

func (s *Service) Delete(ctx context.Context, tenantUID, ref string) error {
	if err := s.store.DeleteSecretForTenant(ctx, tenantUID, ref); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// Seal chiffre des données arbitraires avec la clé maîtresse (AES-256-GCM).
func Seal(masterKey, plaintext []byte) (ciphertext, nonce []byte, err error) {
	if len(masterKey) != 32 {
		return nil, nil, errors.New("master key must be 32 bytes")
	}
	var key [32]byte
	copy(key[:], masterKey)
	svc := &Service{key: key}
	return svc.seal(plaintext)
}

// Open déchiffre des données scellées par Seal.
func Open(masterKey, ciphertext, nonce []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	var key [32]byte
	copy(key[:], masterKey)
	svc := &Service{key: key}
	return svc.open(ciphertext, nonce)
}
