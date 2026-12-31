package store

import (
	"context"
	"time"

	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultcertificateversion"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultkeyversion"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultmigrationconflict"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultsecretversion"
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
	Namespace      string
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
		Namespace: e.Namespace, BaseURL: e.BaseURL, Version: e.Version, KeyVersion: e.KeyVersion,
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
		SetSource(v.Source).SetNamespace(v.Namespace).SetBaseURL(v.BaseURL).SetVersion(v.Version).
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

// GetKeyVaultVaultByName returns a vault by tenant and unique name.
func (s *Store) GetKeyVaultVaultByName(ctx context.Context, tenantUID, name string) (KeyVaultVault, error) {
	row, err := s.client.KeyVaultVault.Query().
		Where(keyvaultvault.TenantUIDEQ(tenantUID), keyvaultvault.NameEQ(name)).Only(ctx)
	if err != nil {
		return KeyVaultVault{}, mapNotFound(err)
	}
	return keyVaultVaultFromEnt(row), nil
}

// GetKeyVaultVaultByNamespace returns the internal vault owning a tenant-local
// secret:// namespace.
func (s *Store) GetKeyVaultVaultByNamespace(ctx context.Context, tenantUID, namespace string) (KeyVaultVault, error) {
	if namespace == "" {
		return KeyVaultVault{}, ErrNotFound
	}
	row, err := s.client.KeyVaultVault.Query().
		Where(keyvaultvault.TenantUIDEQ(tenantUID), keyvaultvault.NamespaceEQ(namespace)).Only(ctx)
	if err != nil {
		return KeyVaultVault{}, mapNotFound(err)
	}
	return keyVaultVaultFromEnt(row), nil
}

// ListAllKeyVaultVaults returns every vault across tenants (used by schema
// data migration).
func (s *Store) ListAllKeyVaultVaults(ctx context.Context) ([]KeyVaultVault, error) {
	rows, err := s.client.KeyVaultVault.Query().
		Order(ent.Asc(keyvaultvault.FieldTenantUID), ent.Asc(keyvaultvault.FieldUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyVaultVault, 0, len(rows))
	for _, row := range rows {
		out = append(out, keyVaultVaultFromEnt(row))
	}
	return out, nil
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
		SetName(v.Name).SetKind(v.Kind).SetSource(v.Source).SetNamespace(v.Namespace).SetBaseURL(v.BaseURL).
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

// UpdateKeyVaultSecretVersionsVaultUID rewrites the vault UID on secret version
// metadata rows during tenant-scoped internal vault migration.
func (s *Store) UpdateKeyVaultSecretVersionsVaultUID(ctx context.Context, tenantUID, oldUID, newUID string) error {
	_, err := s.client.KeyVaultSecretVersion.Update().
		Where(keyvaultsecretversion.TenantUIDEQ(tenantUID), keyvaultsecretversion.VaultUIDEQ(oldUID)).
		SetVaultUID(newUID).Save(ctx)
	return err
}

// UpdateKeyVaultKeyVersionsVaultUID rewrites the vault UID on key metadata rows.
func (s *Store) UpdateKeyVaultKeyVersionsVaultUID(ctx context.Context, tenantUID, oldUID, newUID string) error {
	_, err := s.client.KeyVaultKeyVersion.Update().
		Where(keyvaultkeyversion.TenantUIDEQ(tenantUID), keyvaultkeyversion.VaultUIDEQ(oldUID)).
		SetVaultUID(newUID).Save(ctx)
	return err
}

// UpdateKeyVaultCertificateVersionsVaultUID rewrites the vault UID on
// certificate metadata rows.
func (s *Store) UpdateKeyVaultCertificateVersionsVaultUID(ctx context.Context, tenantUID, oldUID, newUID string) error {
	_, err := s.client.KeyVaultCertificateVersion.Update().
		Where(keyvaultcertificateversion.TenantUIDEQ(tenantUID), keyvaultcertificateversion.VaultUIDEQ(oldUID)).
		SetVaultUID(newUID).Save(ctx)
	return err
}

// UpdateKeyVaultVaultVersionsVaultUID rewrites the vault UID on vault history.
func (s *Store) UpdateKeyVaultVaultVersionsVaultUID(ctx context.Context, tenantUID, oldUID, newUID string) error {
	_, err := s.client.KeyVaultVaultVersion.Update().
		Where(keyvaultvaultversion.TenantUIDEQ(tenantUID), keyvaultvaultversion.VaultUIDEQ(oldUID)).
		SetVaultUID(newUID).Save(ctx)
	return err
}

// KeyVaultMigrationConflict is a persisted, sanitized migration conflict
// identifier. It never contains secret values.
type KeyVaultMigrationConflict struct {
	UID        string
	TenantUID  string
	Scope      string
	Identifier string
	CreatedAt  time.Time
}

func keyVaultMigrationConflictFromEnt(e *ent.KeyVaultMigrationConflict) KeyVaultMigrationConflict {
	return KeyVaultMigrationConflict{UID: e.UID, TenantUID: e.TenantUID, Scope: e.Scope, Identifier: e.Identifier, CreatedAt: e.CreatedAt}
}

// ReplaceKeyVaultMigrationConflicts replaces the persisted conflict set for a
// migration scope with the supplied sanitized identifiers.
func (s *Store) ReplaceKeyVaultMigrationConflicts(ctx context.Context, scope string, conflicts []KeyVaultMigrationConflict) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.KeyVaultMigrationConflict.Delete().
		Where(keyvaultmigrationconflict.ScopeEQ(scope)).Exec(ctx); err != nil {
		return err
	}
	for _, conflict := range conflicts {
		if conflict.CreatedAt.IsZero() {
			conflict.CreatedAt = nowUTC()
		}
		if _, err := tx.KeyVaultMigrationConflict.Create().
			SetUID(conflict.UID).SetTenantUID(conflict.TenantUID).SetScope(conflict.Scope).
			SetIdentifier(conflict.Identifier).SetCreatedAt(conflict.CreatedAt).Save(ctx); err != nil {
			return mapConstraint(err)
		}
	}
	return tx.Commit()
}

// ListKeyVaultMigrationConflicts lists persisted conflicts, optionally filtered
// by tenant UID (empty returns all) and scope (empty returns all).
func (s *Store) ListKeyVaultMigrationConflicts(ctx context.Context, tenantUID, scope string) ([]KeyVaultMigrationConflict, error) {
	q := s.client.KeyVaultMigrationConflict.Query()
	if tenantUID != "" {
		q = q.Where(keyvaultmigrationconflict.TenantUIDEQ(tenantUID))
	}
	if scope != "" {
		q = q.Where(keyvaultmigrationconflict.ScopeEQ(scope))
	}
	rows, err := q.Order(ent.Asc(keyvaultmigrationconflict.FieldScope), ent.Asc(keyvaultmigrationconflict.FieldIdentifier)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyVaultMigrationConflict, 0, len(rows))
	for _, row := range rows {
		out = append(out, keyVaultMigrationConflictFromEnt(row))
	}
	return out, nil
}
