package store

import (
	"context"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultkeyversion"
)

// KeyVaultKeyVersion is the non-secret metadata of a canonical Key Vault key
// version. Private/symmetric key material is never stored here; it is sealed by
// secrets.Service under a key:// ref in the central secrets table.
type KeyVaultKeyVersion struct {
	UID        string
	TenantUID  string
	VaultUID   string
	Name       string
	Version    string
	Kty        string
	KeySize    int
	Curve      string
	KeyOps     []string
	PublicN    string
	PublicE    string
	PublicCrv  string
	PublicX    string
	PublicY    string
	Enabled    bool
	Exportable bool
	Created    int64
	Updated    int64
	Nbf        *int64
	Exp        *int64
	Tags       map[string]string
}

func keyVaultKeyVersionFromEnt(e *ent.KeyVaultKeyVersion) KeyVaultKeyVersion {
	return KeyVaultKeyVersion{
		UID:        e.UID,
		TenantUID:  e.TenantUID,
		VaultUID:   e.VaultUID,
		Name:       e.Name,
		Version:    e.Version,
		Kty:        e.Kty,
		KeySize:    e.KeySize,
		Curve:      e.Curve,
		KeyOps:     e.KeyOps,
		PublicN:    e.PublicN,
		PublicE:    e.PublicE,
		PublicCrv:  e.PublicCrv,
		PublicX:    e.PublicX,
		PublicY:    e.PublicY,
		Enabled:    e.Enabled,
		Exportable: e.Exportable,
		Created:    e.Created,
		Updated:    e.Updated,
		Nbf:        e.Nbf,
		Exp:        e.Exp,
		Tags:       e.Tags,
	}
}

// CreateKeyVaultKeyVersion inserts a key version metadata row.
func (s *Store) CreateKeyVaultKeyVersion(ctx context.Context, v KeyVaultKeyVersion) error {
	if v.Tags == nil {
		v.Tags = map[string]string{}
	}
	if v.KeyOps == nil {
		v.KeyOps = []string{}
	}
	_, err := s.client.KeyVaultKeyVersion.Create().
		SetUID(v.UID).SetTenantUID(v.TenantUID).SetVaultUID(v.VaultUID).
		SetName(v.Name).SetVersion(v.Version).SetKty(v.Kty).SetKeySize(v.KeySize).
		SetCurve(v.Curve).SetKeyOps(v.KeyOps).SetPublicN(v.PublicN).SetPublicE(v.PublicE).
		SetPublicCrv(v.PublicCrv).SetPublicX(v.PublicX).SetPublicY(v.PublicY).
		SetEnabled(v.Enabled).SetExportable(v.Exportable).SetCreated(v.Created).SetUpdated(v.Updated).
		SetNillableNbf(v.Nbf).SetNillableExp(v.Exp).SetTags(v.Tags).Save(ctx)
	return mapConstraint(err)
}

// GetKeyVaultKeyVersion returns a specific key version, or the latest version
// when version is empty.
func (s *Store) GetKeyVaultKeyVersion(ctx context.Context, tenantUID, vaultUID, name, version string) (KeyVaultKeyVersion, error) {
	q := s.client.KeyVaultKeyVersion.Query().
		Where(keyvaultkeyversion.TenantUIDEQ(tenantUID), keyvaultkeyversion.VaultUIDEQ(vaultUID), keyvaultkeyversion.NameEQ(name))
	if version != "" {
		q = q.Where(keyvaultkeyversion.VersionEQ(version))
	}
	row, err := q.Order(ent.Desc(keyvaultkeyversion.FieldID)).First(ctx)
	if err != nil {
		return KeyVaultKeyVersion{}, mapNotFound(err)
	}
	return keyVaultKeyVersionFromEnt(row), nil
}

// ListKeyVaultKeyVersions returns every version of a key in insertion order
// (oldest first).
func (s *Store) ListKeyVaultKeyVersions(ctx context.Context, tenantUID, vaultUID, name string) ([]KeyVaultKeyVersion, error) {
	rows, err := s.client.KeyVaultKeyVersion.Query().
		Where(keyvaultkeyversion.TenantUIDEQ(tenantUID), keyvaultkeyversion.VaultUIDEQ(vaultUID), keyvaultkeyversion.NameEQ(name)).
		Order(keyvaultkeyversion.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyVaultKeyVersion, 0, len(rows))
	for _, row := range rows {
		out = append(out, keyVaultKeyVersionFromEnt(row))
	}
	return out, nil
}

// ListKeyVaultKeys returns the latest version metadata for every key name in a
// vault, ordered by name.
func (s *Store) ListKeyVaultKeys(ctx context.Context, tenantUID, vaultUID string) ([]KeyVaultKeyVersion, error) {
	rows, err := s.client.KeyVaultKeyVersion.Query().
		Where(keyvaultkeyversion.TenantUIDEQ(tenantUID), keyvaultkeyversion.VaultUIDEQ(vaultUID)).
		Order(keyvaultkeyversion.ByName(), ent.Desc(keyvaultkeyversion.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]KeyVaultKeyVersion, 0, len(rows))
	for _, row := range rows {
		if seen[row.Name] {
			continue
		}
		seen[row.Name] = true
		out = append(out, keyVaultKeyVersionFromEnt(row))
	}
	return out, nil
}

// UpdateKeyVaultKeyVersion updates a key version's non-secret metadata in place.
func (s *Store) UpdateKeyVaultKeyVersion(ctx context.Context, tenantUID, vaultUID, name, version string, keyOps []string, tags map[string]string, enabled, exportable bool, updated int64, nbf, exp *int64) error {
	if tags == nil {
		tags = map[string]string{}
	}
	if keyOps == nil {
		keyOps = []string{}
	}
	n, err := s.client.KeyVaultKeyVersion.Update().
		Where(keyvaultkeyversion.TenantUIDEQ(tenantUID), keyvaultkeyversion.VaultUIDEQ(vaultUID),
			keyvaultkeyversion.NameEQ(name), keyvaultkeyversion.VersionEQ(version)).
		SetKeyOps(keyOps).SetTags(tags).SetEnabled(enabled).SetExportable(exportable).SetUpdated(updated).
		SetNillableNbf(nbf).SetNillableExp(exp).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteKeyVaultKeyVersion deletes a specific key version, or all versions when
// version is empty. Deleting an absent version is a no-op.
func (s *Store) DeleteKeyVaultKeyVersion(ctx context.Context, tenantUID, vaultUID, name, version string) error {
	q := s.client.KeyVaultKeyVersion.Delete().
		Where(keyvaultkeyversion.TenantUIDEQ(tenantUID), keyvaultkeyversion.VaultUIDEQ(vaultUID), keyvaultkeyversion.NameEQ(name))
	if version != "" {
		q = q.Where(keyvaultkeyversion.VersionEQ(version))
	}
	_, err := q.Exec(ctx)
	return err
}

// DeleteKeyVaultKeysForVault removes all key version metadata for a vault.
func (s *Store) DeleteKeyVaultKeysForVault(ctx context.Context, tenantUID, vaultUID string) error {
	_, err := s.client.KeyVaultKeyVersion.Delete().
		Where(keyvaultkeyversion.TenantUIDEQ(tenantUID), keyvaultkeyversion.VaultUIDEQ(vaultUID)).Exec(ctx)
	return err
}

// PutKeyVaultKeyAtomic writes the sealed key-material secret row and the key
// version metadata in a single transaction so a crash between the two writes
// can never leave orphaned material or an invisible key version.
func (s *Store) PutKeyVaultKeyAtomic(ctx context.Context, material domain.Secret, meta KeyVaultKeyVersion) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := createSecretTx(ctx, tx, material); err != nil {
		return err
	}
	if meta.Tags == nil {
		meta.Tags = map[string]string{}
	}
	if meta.KeyOps == nil {
		meta.KeyOps = []string{}
	}
	if _, err := tx.KeyVaultKeyVersion.Create().
		SetUID(meta.UID).SetTenantUID(meta.TenantUID).SetVaultUID(meta.VaultUID).
		SetName(meta.Name).SetVersion(meta.Version).SetKty(meta.Kty).SetKeySize(meta.KeySize).
		SetCurve(meta.Curve).SetKeyOps(meta.KeyOps).SetPublicN(meta.PublicN).SetPublicE(meta.PublicE).
		SetPublicCrv(meta.PublicCrv).SetPublicX(meta.PublicX).SetPublicY(meta.PublicY).
		SetEnabled(meta.Enabled).SetExportable(meta.Exportable).SetCreated(meta.Created).SetUpdated(meta.Updated).
		SetNillableNbf(meta.Nbf).SetNillableExp(meta.Exp).SetTags(meta.Tags).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	return tx.Commit()
}
