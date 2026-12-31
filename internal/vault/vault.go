package vault

import (
	"context"
	"crypto/hkdf"
	"crypto/sha3"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	aeadsubtle "github.com/tink-crypto/tink-go/v2/aead/subtle"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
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

// Service is the compatibility facade for /api/v1/tenants/{tenant}/vault/sets.
// It is backed by the unified KeyVault repository: each set is a platform
// vault and each entry is a versioned KeyVault secret. No values are stored a
// second time in the legacy vault_sets tables.
type Service struct {
	store  *store.Store
	repo   *keyvault.DBRepository
	sec    *secrets.Service
	master [32]byte

	reportMu   sync.RWMutex
	lastReport keyvault.VaultSetMigrationReport
}

func NewService(st *store.Store, masterKey []byte) (*Service, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	sec, err := secrets.NewService(st, masterKey)
	if err != nil {
		return nil, err
	}
	var key [32]byte
	copy(key[:], masterKey)
	repo := keyvault.NewDBRepository(st, sec)
	svc := &Service{store: st, repo: repo, sec: sec, master: key}
	if err := svc.Migrate(context.Background()); err != nil {
		return nil, err
	}
	return svc, nil
}

// Migrate runs the idempotent legacy vault_sets -> unified KeyVault migration.
func (s *Service) Migrate(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	report, err := keyvault.MigrateVaultSetsToKeyVault(ctx, s.repo, s.master[:])
	if err != nil {
		return err
	}
	s.reportMu.Lock()
	s.lastReport = report
	s.reportMu.Unlock()
	log.Printf("keyvault: vault set migration: %s", report.String())
	if len(report.Conflicts) > 0 {
		log.Printf("keyvault: vault set migration conflicts (sanitized): %v", report.Conflicts)
	}
	return nil
}

// ConfigureKeyVaultRepository wires this service's legacy vault master key
// into a shared KeyVault repository so Azure data-plane mutations keep
// migrated legacy vault_sets rows in sync.
func (s *Service) ConfigureKeyVaultRepository(repo *keyvault.DBRepository) {
	if s != nil && repo != nil {
		repo.SetLegacyVaultKey(s.master[:])
	}
}

// MigrationReport returns the last sanitized legacy vault-set migration report.
func (s *Service) MigrationReport() keyvault.VaultSetMigrationReport {
	if s == nil {
		return keyvault.VaultSetMigrationReport{}
	}
	s.reportMu.RLock()
	defer s.reportMu.RUnlock()
	return s.lastReport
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
	key, err := deriveSetKey(s.master, tenantUID, setUID, keyVersion)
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
	aead, err := aeadsubtle.NewAESGCM(key)
	if err != nil {
		return nil, nil, "", err
	}
	combined, err := aead.Encrypt(plaintext, setAAD(tenantUID, setUID, name, keyVersion, fingerprint))
	if err != nil || len(combined) < aeadsubtle.AESGCMIVSize {
		return nil, nil, "", errors.New("chiffrement du coffre échoué")
	}
	nonce = append([]byte(nil), combined[:aeadsubtle.AESGCMIVSize]...)
	ciphertext = append([]byte(nil), combined[aeadsubtle.AESGCMIVSize:]...)
	return ciphertext, nonce, fingerprint, nil
}

func (s *Service) openEntries(set domain.VaultSet) (map[string]string, error) {
	key, err := deriveSetKey(s.master, set.TenantUID, set.UID, set.KeyVersion)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	if keyFingerprint(key) != set.KeyFingerprint {
		return nil, fmt.Errorf("%w: empreinte de clé incompatible", ErrAuthentication)
	}
	if len(set.Nonce) != aeadsubtle.AESGCMIVSize {
		return nil, fmt.Errorf("%w: nonce invalide", ErrAuthentication)
	}
	aead, err := aeadsubtle.NewAESGCM(key)
	if err != nil {
		return nil, err
	}
	combined := make([]byte, 0, len(set.Nonce)+len(set.Ciphertext))
	combined = append(combined, set.Nonce...)
	combined = append(combined, set.Ciphertext...)
	plaintext, err := aead.Decrypt(combined, setAAD(set.TenantUID, set.UID, set.Name, set.KeyVersion, set.KeyFingerprint))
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

func newUID() string {
	uid, _ := domain.NewUID()
	return uid
}

// syncLegacyVaultSet dual-writes a migrated legacy vault_sets row so a
// rollback to the legacy reader still decrypts the latest entries. It is a
// no-op for platform vaults created directly through the unified facade (which
// intentionally have no legacy row).
func (s *Service) syncLegacyVaultSet(ctx context.Context, tenantUID, actor string, set domain.VaultSet, entries map[string]string, reason string) (string, bool, error) {
	current, err := s.store.GetVaultSet(ctx, tenantUID, set.UID)
	if errors.Is(err, store.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	ct, nonce, fp, err := s.sealEntries(tenantUID, set.UID, set.Name, set.KeyVersion, entries)
	if err != nil {
		return "", false, err
	}
	now := time.Now().UTC()
	next := current
	next.Name = set.Name
	next.EntryCount = len(entries)
	next.KeyVersion = set.KeyVersion
	next.KeyFingerprint = fp
	next.Ciphertext, next.Nonce = ct, nonce
	next.Version = set.Version
	next.ETag = strconv.Itoa(set.Version)
	next.UpdatedBy = actor
	next.UpdatedAt = now
	version := domain.VaultSetVersion{
		UID: newUID(), SetUID: set.UID, TenantUID: tenantUID, Version: set.Version,
		Reason: reason, Name: set.Name, KeyVersion: set.KeyVersion,
		KeyFingerprint: fp, EntryCount: len(entries), Ciphertext: ct, Nonce: nonce,
		CreatedBy: actor, CreatedAt: now,
	}
	if err := s.store.UpdateVaultSet(ctx, current.Version, next, version); err != nil {
		return "", false, err
	}
	return fp, true, nil
}

func (s *Service) alignUnifiedFingerprint(ctx context.Context, tenantUID, uid, fp string, set *domain.VaultSet) error {
	if fp == "" {
		return nil
	}
	stored, err := s.store.GetKeyVaultVault(ctx, tenantUID, uid)
	if err != nil {
		return err
	}
	if stored.KeyFingerprint != fp {
		stored.KeyFingerprint = fp
		if err := s.store.UpdateKeyVaultVault(ctx, stored, 0); err != nil {
			return err
		}
	}
	if set != nil {
		set.KeyFingerprint = fp
	}
	return nil
}

func validateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes || strings.ContainsAny(name, "\x00\r\n\t") || strings.HasPrefix(name, "internal:") {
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
	return s.repo.CreateVaultSet(ctx, tenantUID, actor, name, entries)
}

func (s *Service) List(ctx context.Context, tenantUID string) ([]domain.VaultSet, error) {
	return s.repo.ListVaultSets(ctx, tenantUID)
}

func (s *Service) Get(ctx context.Context, tenantUID, uid string) (domain.VaultSet, error) {
	return s.repo.GetVaultSet(ctx, tenantUID, uid)
}

func (s *Service) Reveal(ctx context.Context, tenantUID, uid string) (domain.VaultSetWithEntries, error) {
	rec, err := s.repo.GetVaultByUID(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSetWithEntries{}, err
	}
	if strings.Contains(rec.Source, ":conflict") {
		legacy, lerr := s.store.GetVaultSet(ctx, tenantUID, uid)
		if lerr != nil {
			return domain.VaultSetWithEntries{}, fmt.Errorf("%w: coffre en conflit de migration", ErrAuthentication)
		}
		entries, derr := s.openEntries(legacy)
		if derr != nil {
			return domain.VaultSetWithEntries{}, derr
		}
		set, serr := s.repo.GetVaultSet(ctx, tenantUID, uid)
		if serr != nil {
			return domain.VaultSetWithEntries{}, serr
		}
		return domain.VaultSetWithEntries{VaultSet: set, Entries: entries}, nil
	}
	return s.repo.RevealVaultSet(ctx, tenantUID, uid)
}

func (s *Service) Update(ctx context.Context, tenantUID, actor, uid, name string, entries map[string]string, expectedVersion int) (domain.VaultSet, error) {
	if name != "" {
		validated, err := validateName(name)
		if err != nil {
			return domain.VaultSet{}, err
		}
		name = validated
	}
	if entries != nil {
		normalized, err := normalizeEntries(entries)
		if err != nil {
			return domain.VaultSet{}, err
		}
		entries = normalized
	}
	updated, err := s.repo.UpdateVaultSet(ctx, tenantUID, actor, uid, name, entries, expectedVersion)
	if err != nil {
		return domain.VaultSet{}, err
	}
	legacyEntries := entries
	if legacyEntries == nil {
		rev, rerr := s.repo.RevealVaultSet(ctx, tenantUID, uid)
		if rerr != nil {
			return domain.VaultSet{}, rerr
		}
		legacyEntries = rev.Entries
	}
	fp, synced, serr := s.syncLegacyVaultSet(ctx, tenantUID, actor, updated, legacyEntries, "update")
	if serr != nil {
		return domain.VaultSet{}, serr
	}
	if synced {
		if err := s.alignUnifiedFingerprint(ctx, tenantUID, uid, fp, &updated); err != nil {
			return domain.VaultSet{}, err
		}
	}
	return updated, nil
}

func (s *Service) Rotate(ctx context.Context, tenantUID, actor, uid string, expectedVersion int) (domain.VaultSet, error) {
	rotated, err := s.repo.RotateVaultSet(ctx, tenantUID, actor, uid, expectedVersion)
	if err != nil {
		return domain.VaultSet{}, err
	}
	rev, rerr := s.repo.RevealVaultSet(ctx, tenantUID, uid)
	if rerr != nil {
		return domain.VaultSet{}, rerr
	}
	fp, synced, serr := s.syncLegacyVaultSet(ctx, tenantUID, actor, rotated, rev.Entries, "rotate")
	if serr != nil {
		return domain.VaultSet{}, serr
	}
	if synced {
		if err := s.alignUnifiedFingerprint(ctx, tenantUID, uid, fp, &rotated); err != nil {
			return domain.VaultSet{}, err
		}
	}
	return rotated, nil
}

func (s *Service) Delete(ctx context.Context, tenantUID, uid string, expectedVersion int) error {
	return s.repo.DeleteVaultSet(ctx, tenantUID, uid, expectedVersion)
}

func (s *Service) ListVersions(ctx context.Context, tenantUID, uid string) ([]domain.VaultSetVersion, error) {
	return s.repo.ListVaultSetVersions(ctx, tenantUID, uid)
}
