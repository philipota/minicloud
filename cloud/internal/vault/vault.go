package vault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha3"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

var (
	ErrInvalid        = errors.New("données de coffre invalides")
	ErrAuthentication = errors.New("authentification du coffre échouée")
)

const (
	maxNameRunes   = 128
	maxEntryKey    = 128
	maxEntries     = 512
	maxValueBytes  = 64 << 10
	maxEntriesJSON = 1 << 20
)

type Service struct {
	store     *store.Store
	masterKey [32]byte
}

func NewService(st *store.Store, masterKey []byte) (*Service, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	var key [32]byte
	copy(key[:], masterKey)
	return &Service{store: st, masterKey: key}, nil
}

func validateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes || strings.ContainsAny(name, "\x00\r\n\t") {
		return "", fmt.Errorf("%w: nom invalide", ErrInvalid)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: nom invalide", ErrInvalid)
		}
	}
	return name, nil
}

func normalizeEntries(entries map[string]string) (map[string]string, error) {
	if entries == nil {
		return nil, nil
	}
	if len(entries) > maxEntries {
		return nil, fmt.Errorf("%w: trop d'entrées", ErrInvalid)
	}
	out := make(map[string]string, len(entries))
	total := 0
	for rawKey, value := range entries {
		if strings.ContainsAny(rawKey, "\x00\r\n\t") {
			return nil, fmt.Errorf("%w: clé d'entrée invalide", ErrInvalid)
		}
		key := strings.TrimSpace(rawKey)
		if key == "" || len(key) > maxEntryKey {
			return nil, fmt.Errorf("%w: clé d'entrée invalide", ErrInvalid)
		}
		for _, r := range key {
			if r < 0x20 || r == 0x7f {
				return nil, fmt.Errorf("%w: clé d'entrée invalide", ErrInvalid)
			}
		}
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("%w: clé d'entrée dupliquée: %s", ErrInvalid, key)
		}
		if len(value) > maxValueBytes {
			return nil, fmt.Errorf("%w: valeur trop longue pour %s", ErrInvalid, key)
		}
		total += len(key) + len(value)
		if total > maxEntriesJSON {
			return nil, fmt.Errorf("%w: coffre trop volumineux", ErrInvalid)
		}
		out[key] = value
	}
	return out, nil
}

func deriveSetKey(masterKey [32]byte, tenantUID, setUID string, keyVersion int) ([]byte, error) {
	info := fmt.Sprintf("set/%s/%s/v%d", tenantUID, setUID, keyVersion)
	return hkdf.Key(sha3.New256, masterKey[:], []byte("minicloud-vault/v1"), info, 32)
}

func keyFingerprint(key []byte) string {
	sum := sha3.Sum256(key)
	return hex.EncodeToString(sum[:16])
}

func setAAD(tenantUID, setUID, name string, keyVersion int, fingerprint string) []byte {
	return []byte(fmt.Sprintf("minicloud-vault:v1|tenant=%s|set=%s|name=%s|keyVersion=%d|keyFingerprint=%s", tenantUID, setUID, name, keyVersion, fingerprint))
}

func (s *Service) sealEntries(tenantUID, setUID, name string, keyVersion int, entries map[string]string) (ciphertext, nonce []byte, fingerprint string, err error) {
	normalized, err := normalizeEntries(entries)
	if err != nil {
		return nil, nil, "", err
	}
	if normalized == nil {
		normalized = map[string]string{}
	}
	key, err := deriveSetKey(s.masterKey, tenantUID, setUID, keyVersion)
	if err != nil {
		return nil, nil, "", err
	}
	defer clear(key)
	fingerprint = keyFingerprint(key)
	plaintext, err := json.Marshal(normalized)
	if err != nil {
		return nil, nil, "", err
	}
	defer clear(plaintext)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, "", err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, "", err
	}
	ciphertext = gcm.Seal(nil, nonce, plaintext, setAAD(tenantUID, setUID, name, keyVersion, fingerprint))
	return ciphertext, nonce, fingerprint, nil
}

func (s *Service) openEntries(set domain.VaultSet) (map[string]string, error) {
	key, err := deriveSetKey(s.masterKey, set.TenantUID, set.UID, set.KeyVersion)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	if keyFingerprint(key) != set.KeyFingerprint {
		return nil, fmt.Errorf("%w: empreinte de clé incompatible", ErrAuthentication)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(set.Nonce) != gcm.NonceSize() {
		return nil, fmt.Errorf("%w: nonce invalide", ErrAuthentication)
	}
	plaintext, err := gcm.Open(nil, set.Nonce, set.Ciphertext, setAAD(set.TenantUID, set.UID, set.Name, set.KeyVersion, set.KeyFingerprint))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAuthentication, err)
	}
	defer clear(plaintext)
	var entries map[string]string
	if err := json.Unmarshal(plaintext, &entries); err != nil {
		return nil, fmt.Errorf("%w: contenu invalide", ErrAuthentication)
	}
	if entries == nil {
		entries = map[string]string{}
	}
	return entries, nil
}

func versionRecord(set domain.VaultSet, reason string) domain.VaultSetVersion {
	return domain.VaultSetVersion{
		UID:            mustUID(),
		SetUID:         set.UID,
		TenantUID:      set.TenantUID,
		Version:        set.Version,
		Reason:         reason,
		Name:           set.Name,
		KeyVersion:     set.KeyVersion,
		KeyFingerprint: set.KeyFingerprint,
		EntryCount:     set.EntryCount,
		Ciphertext:     set.Ciphertext,
		Nonce:          set.Nonce,
		CreatedBy:      set.UpdatedBy,
		CreatedAt:      set.UpdatedAt,
	}
}

func mustUID() string {
	uid, _ := domain.NewUID()
	return uid
}

func (s *Service) Create(ctx context.Context, tenantUID, actor, name string, entries map[string]string) (domain.VaultSet, error) {
	name, err := validateName(name)
	if err != nil {
		return domain.VaultSet{}, err
	}
	entries, err = normalizeEntries(entries)
	if err != nil {
		return domain.VaultSet{}, err
	}
	if entries == nil {
		entries = map[string]string{}
	}
	uid, err := domain.NewUID()
	if err != nil {
		return domain.VaultSet{}, err
	}
	ciphertext, nonce, fingerprint, err := s.sealEntries(tenantUID, uid, name, 1, entries)
	if err != nil {
		return domain.VaultSet{}, err
	}
	now := nowUTC()
	set := domain.VaultSet{
		UID: uid, TenantUID: tenantUID, Name: name, EntryCount: len(entries), KeyVersion: 1,
		KeyFingerprint: fingerprint, Version: 1, Ciphertext: ciphertext, Nonce: nonce,
		CreatedBy: actor, UpdatedBy: actor, CreatedAt: now, UpdatedAt: now,
	}
	set.ETag = "1"
	if err := s.store.CreateVaultSet(ctx, set, versionRecord(set, "create")); err != nil {
		return domain.VaultSet{}, err
	}
	set.Ciphertext, set.Nonce = nil, nil
	return set, nil
}

func (s *Service) List(ctx context.Context, tenantUID string) ([]domain.VaultSet, error) {
	return s.store.ListVaultSets(ctx, tenantUID)
}

func (s *Service) Get(ctx context.Context, tenantUID, uid string) (domain.VaultSet, error) {
	set, err := s.store.GetVaultSet(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSet{}, err
	}
	set.Ciphertext, set.Nonce = nil, nil
	return set, nil
}

func (s *Service) Reveal(ctx context.Context, tenantUID, uid string) (domain.VaultSetWithEntries, error) {
	set, err := s.store.GetVaultSet(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSetWithEntries{}, err
	}
	entries, err := s.openEntries(set)
	if err != nil {
		return domain.VaultSetWithEntries{}, err
	}
	set.Ciphertext, set.Nonce = nil, nil
	return domain.VaultSetWithEntries{VaultSet: set, Entries: entries}, nil
}

func (s *Service) Update(ctx context.Context, tenantUID, actor, uid, name string, entries map[string]string, expectedVersion int) (domain.VaultSet, error) {
	current, err := s.store.GetVaultSet(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSet{}, err
	}
	if expectedVersion > 0 && current.Version != expectedVersion {
		return domain.VaultSet{}, store.ErrStaleGeneration
	}
	if name == "" {
		name = current.Name
	}
	name, err = validateName(name)
	if err != nil {
		return domain.VaultSet{}, err
	}
	var nextEntries map[string]string
	if entries == nil {
		nextEntries, err = s.openEntries(current)
		if err != nil {
			return domain.VaultSet{}, err
		}
	} else {
		nextEntries, err = normalizeEntries(entries)
		if err != nil {
			return domain.VaultSet{}, err
		}
	}
	ciphertext, nonce, fingerprint, err := s.sealEntries(tenantUID, uid, name, current.KeyVersion, nextEntries)
	if err != nil {
		return domain.VaultSet{}, err
	}
	next := current
	next.Name = name
	next.EntryCount = len(nextEntries)
	next.KeyFingerprint = fingerprint
	next.Ciphertext, next.Nonce = ciphertext, nonce
	next.Version = current.Version + 1
	next.UpdatedBy = actor
	next.UpdatedAt = nowUTC()
	next.ETag = fmt.Sprintf("%d", next.Version)
	storeExpected := expectedVersion
	if storeExpected <= 0 {
		storeExpected = current.Version
	}
	if err := s.store.UpdateVaultSet(ctx, storeExpected, next, versionRecord(next, "update")); err != nil {
		return domain.VaultSet{}, err
	}
	next.Ciphertext, next.Nonce = nil, nil
	return next, nil
}

func (s *Service) Rotate(ctx context.Context, tenantUID, actor, uid string, expectedVersion int) (domain.VaultSet, error) {
	current, err := s.store.GetVaultSet(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSet{}, err
	}
	if expectedVersion > 0 && current.Version != expectedVersion {
		return domain.VaultSet{}, store.ErrStaleGeneration
	}
	entries, err := s.openEntries(current)
	if err != nil {
		return domain.VaultSet{}, err
	}
	nextKeyVersion := current.KeyVersion + 1
	ciphertext, nonce, fingerprint, err := s.sealEntries(tenantUID, uid, current.Name, nextKeyVersion, entries)
	if err != nil {
		return domain.VaultSet{}, err
	}
	next := current
	next.KeyVersion = nextKeyVersion
	next.KeyFingerprint = fingerprint
	next.EntryCount = len(entries)
	next.Ciphertext, next.Nonce = ciphertext, nonce
	next.Version = current.Version + 1
	next.UpdatedBy = actor
	next.UpdatedAt = nowUTC()
	next.ETag = fmt.Sprintf("%d", next.Version)
	storeExpected := expectedVersion
	if storeExpected <= 0 {
		storeExpected = current.Version
	}
	if err := s.store.UpdateVaultSet(ctx, storeExpected, next, versionRecord(next, "rotate")); err != nil {
		return domain.VaultSet{}, err
	}
	next.Ciphertext, next.Nonce = nil, nil
	return next, nil
}

func (s *Service) Delete(ctx context.Context, tenantUID, uid string, expectedVersion int) error {
	if expectedVersion <= 0 {
		current, err := s.store.GetVaultSet(ctx, tenantUID, uid)
		if err != nil {
			return err
		}
		expectedVersion = current.Version
	}
	return s.store.DeleteVaultSet(ctx, tenantUID, uid, expectedVersion)
}

func (s *Service) ListVersions(ctx context.Context, tenantUID, uid string) ([]domain.VaultSetVersion, error) {
	return s.store.ListVaultSetVersions(ctx, tenantUID, uid)
}

func nowUTC() time.Time { return time.Now().UTC() }
