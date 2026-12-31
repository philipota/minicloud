package store

import (
	"context"
	"time"

	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultvault"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultvaultversion"
)

// KeyVaultVault is the non-secret metadata of a unified Key Vault. A vault is
// either backed by a security/keyvault resource, a platform vault derived from
// a legacy /vault/sets entry, or an internal vault that groups resource or
// platform secret refs.
type KeyVaultVault struct {
	UID            string
	TenantUID      string
	Name           string
	Kind           string
	Source         string
	BaseURL        string
	Version        int
	KeyVersion     int
	KeyFingerprint string
	CreatedBy      string
	UpdatedBy      string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// KeyVaultVaultVersion is one non-secret metadata revision of a vault.
type KeyVaultVaultVersion struct {
	UID            string
	TenantUID      string
	VaultUID       string
	Version        int
	Reason         string
	Name           string
	KeyVersion     int
	KeyFingerprint string
	EntryCount     int
	CreatedBy      string
	CreatedAt      time.Time
}

func keyVaultVaultFromEnt(e *ent.KeyVaultVault) KeyVaultVault {
	return KeyVaultVault{
		UID: e.UID, TenantUID: e.TenantUID, Name: e.Name, Kind: e.Kind, Source: e.Source,
		BaseURL: e.BaseURL, Version: e.Version, KeyVersion: e.KeyVersion,
		KeyFingerprint: e.KeyFingerprint, CreatedBy: e.CreatedBy, UpdatedBy: e.UpdatedBy,
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func keyVaultVaultVersionFromEnt(e *ent.KeyVaultVaultVersion) KeyVaultVaultVersion {
	return KeyVaultVaultVersion{
		UID: e.UID, TenantUID: e.TenantUID, VaultUID: e.VaultUID, Version: e.Version,
		Reason: e.Reason, Name: e.Name, KeyVersion: e.KeyVersion,
		KeyFingerprint: e.KeyFingerprint, EntryCount: e.EntryCount,
		CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt,
	}
}

// CreateKeyVaultVault inserts a unified vault metadata row.
func (s *Store) CreateKeyVaultVault(ctx context.Context, v KeyVaultVault) error {
	if v.Kind == "" {
		v.Kind = "resource"
	}
	if v.Version <= 0 {
		v.Version = 1
	}
	if v.KeyVersion <= 0 {
		v.KeyVersion = 1
	}
	if v.CreatedAt.IsZero() {
		v.CreatedAt = nowUTC()
	}
	if v.UpdatedAt.IsZero() {
		v.UpdatedAt = v.CreatedAt
	}
	_, err := s.client.KeyVaultVault.Create().
		SetUID(v.UID).SetTenantUID(v.TenantUID).SetName(v.Name).SetKind(v.Kind).
		SetSource(v.Source).SetBaseURL(v.BaseURL).SetVersion(v.Version).
		SetKeyVersion(v.KeyVersion).SetKeyFingerprint(v.KeyFingerprint).
		SetCreatedBy(v.CreatedBy).SetUpdatedBy(v.UpdatedBy).
		SetCreatedAt(v.CreatedAt).SetUpdatedAt(v.UpdatedAt).Save(ctx)
	return mapConstraint(err)
}

// GetKeyVaultVault returns a vault by tenant and UID.
func (s *Store) GetKeyVaultVault(ctx context.Context, tenantUID, uid string) (KeyVaultVault, error) {
	row, err := s.client.KeyVaultVault.Query().
		Where(keyvaultvault.TenantUIDEQ(tenantUID), keyvaultvault.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return KeyVaultVault{}, mapNotFound(err)
	}
	return keyVaultVaultFromEnt(row), nil
}

// ListKeyVaultVaults returns all vaults of a tenant ordered by most recently
// updated, then UID for deterministic listing.
func (s *Store) ListKeyVaultVaults(ctx context.Context, tenantUID string) ([]KeyVaultVault, error) {
	rows, err := s.client.KeyVaultVault.Query().
		Where(keyvaultvault.TenantUIDEQ(tenantUID)).
		Order(ent.Desc(keyvaultvault.FieldUpdatedAt), ent.Asc(keyvaultvault.FieldUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyVaultVault, 0, len(rows))
	for _, row := range rows {
		out = append(out, keyVaultVaultFromEnt(row))
	}
	return out, nil
}

// UpdateKeyVaultVault updates the mutable metadata of a vault. When
// expectedVersion is positive the current stored version must match it,
// otherwise ErrStaleGeneration is returned.
func (s *Store) UpdateKeyVaultVault(ctx context.Context, v KeyVaultVault, expectedVersion int) error {
	if v.UpdatedAt.IsZero() {
		v.UpdatedAt = nowUTC()
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := tx.KeyVaultVault.Query().
		Where(keyvaultvault.TenantUIDEQ(v.TenantUID), keyvaultvault.UIDEQ(v.UID)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	if expectedVersion > 0 && current.Version != expectedVersion {
		return ErrStaleGeneration
	}
	if _, err := current.Update().
		SetName(v.Name).SetKind(v.Kind).SetSource(v.Source).SetBaseURL(v.BaseURL).
		SetVersion(v.Version).SetKeyVersion(v.KeyVersion).SetKeyFingerprint(v.KeyFingerprint).
		SetUpdatedBy(v.UpdatedBy).SetUpdatedAt(v.UpdatedAt).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	return tx.Commit()
}

// DeleteKeyVaultVault removes a vault row and its metadata history. Callers
// remain responsible for removing secret/key/certificate metadata and values.
func (s *Store) DeleteKeyVaultVault(ctx context.Context, tenantUID, uid string) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.KeyVaultVaultVersion.Delete().
		Where(keyvaultvaultversion.TenantUIDEQ(tenantUID), keyvaultvaultversion.VaultUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	n, err := tx.KeyVaultVault.Delete().
		Where(keyvaultvault.TenantUIDEQ(tenantUID), keyvaultvault.UIDEQ(uid)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// CreateKeyVaultVaultVersion inserts one vault metadata history record.
func (s *Store) CreateKeyVaultVaultVersion(ctx context.Context, v KeyVaultVaultVersion) error {
	if v.CreatedAt.IsZero() {
		v.CreatedAt = nowUTC()
	}
	if v.KeyVersion <= 0 {
		v.KeyVersion = 1
	}
	if v.Version <= 0 {
		v.Version = 1
	}
	_, err := s.client.KeyVaultVaultVersion.Create().
		SetUID(v.UID).SetTenantUID(v.TenantUID).SetVaultUID(v.VaultUID).
		SetVersion(v.Version).SetReason(v.Reason).SetName(v.Name).
		SetKeyVersion(v.KeyVersion).SetKeyFingerprint(v.KeyFingerprint).
		SetEntryCount(v.EntryCount).SetCreatedBy(v.CreatedBy).
		SetCreatedAt(v.CreatedAt).Save(ctx)
	return mapConstraint(err)
}

// ListKeyVaultVaultVersions returns a vault's history, newest first.
func (s *Store) ListKeyVaultVaultVersions(ctx context.Context, tenantUID, vaultUID string) ([]KeyVaultVaultVersion, error) {
	rows, err := s.client.KeyVaultVaultVersion.Query().
		Where(keyvaultvaultversion.TenantUIDEQ(tenantUID), keyvaultvaultversion.VaultUIDEQ(vaultUID)).
		Order(ent.Desc(keyvaultvaultversion.FieldVersion)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyVaultVaultVersion, 0, len(rows))
	for _, row := range rows {
		out = append(out, keyVaultVaultVersionFromEnt(row))
	}
	return out, nil
}
