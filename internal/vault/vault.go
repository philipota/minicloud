package vault

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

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
	_, err := keyvault.MigrateVaultSetsToKeyVault(ctx, s.repo, s.master[:])
	return err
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
	return s.repo.UpdateVaultSet(ctx, tenantUID, actor, uid, name, entries, expectedVersion)
}

func (s *Service) Rotate(ctx context.Context, tenantUID, actor, uid string, expectedVersion int) (domain.VaultSet, error) {
	return s.repo.RotateVaultSet(ctx, tenantUID, actor, uid, expectedVersion)
}

func (s *Service) Delete(ctx context.Context, tenantUID, uid string, expectedVersion int) error {
	return s.repo.DeleteVaultSet(ctx, tenantUID, uid, expectedVersion)
}

func (s *Service) ListVersions(ctx context.Context, tenantUID, uid string) ([]domain.VaultSetVersion, error) {
	return s.repo.ListVaultSetVersions(ctx, tenantUID, uid)
}
