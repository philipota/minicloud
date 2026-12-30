package store

import (
	"context"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultsecretversion"
	"github.com/philipota/minicloud/internal/store/ent/secret"
)

// KeyVaultSecretVersion is the non-secret metadata of a canonical Key Vault
// secret version. Secret values are never stored here; they live encrypted in
// the central secrets table and are addressed by ref.
type KeyVaultSecretVersion struct {
	UID         string
	TenantUID   string
	VaultUID    string
	Name        string
	Version     string
	ContentType string
	Tags        map[string]string
	Enabled     bool
	Created     int64
	Updated     int64
	Nbf         *int64
	Exp         *int64
}

func keyVaultSecretVersionFromEnt(e *ent.KeyVaultSecretVersion) KeyVaultSecretVersion {
	return KeyVaultSecretVersion{
		UID:         e.UID,
		TenantUID:   e.TenantUID,
		VaultUID:    e.VaultUID,
		Name:        e.Name,
		Version:     e.Version,
		ContentType: e.ContentType,
		Tags:        e.Tags,
		Enabled:     e.Enabled,
		Created:     e.Created,
		Updated:     e.Updated,
		Nbf:         e.Nbf,
		Exp:         e.Exp,
	}
}

func (s *Store) CreateKeyVaultSecretVersion(ctx context.Context, v KeyVaultSecretVersion) error {
	if v.Tags == nil {
		v.Tags = map[string]string{}
	}
	_, err := s.client.KeyVaultSecretVersion.Create().
		SetUID(v.UID).SetTenantUID(v.TenantUID).SetVaultUID(v.VaultUID).
		SetName(v.Name).SetVersion(v.Version).SetContentType(v.ContentType).
		SetTags(v.Tags).SetEnabled(v.Enabled).SetCreated(v.Created).SetUpdated(v.Updated).
		SetNillableNbf(v.Nbf).SetNillableExp(v.Exp).Save(ctx)
	return mapConstraint(err)
}

// GetKeyVaultSecretVersion returns a specific version, or the latest version
// when version is empty.
func (s *Store) GetKeyVaultSecretVersion(ctx context.Context, tenantUID, vaultUID, name, version string) (KeyVaultSecretVersion, error) {
	q := s.client.KeyVaultSecretVersion.Query().
		Where(keyvaultsecretversion.TenantUIDEQ(tenantUID), keyvaultsecretversion.VaultUIDEQ(vaultUID), keyvaultsecretversion.NameEQ(name))
	if version != "" {
		q = q.Where(keyvaultsecretversion.VersionEQ(version))
	}
	row, err := q.Order(ent.Desc(keyvaultsecretversion.FieldID)).First(ctx)
	if err != nil {
		return KeyVaultSecretVersion{}, mapNotFound(err)
	}
	return keyVaultSecretVersionFromEnt(row), nil
}

// ListKeyVaultSecretVersions returns every version of a secret in insertion
// order (oldest first).
func (s *Store) ListKeyVaultSecretVersions(ctx context.Context, tenantUID, vaultUID, name string) ([]KeyVaultSecretVersion, error) {
	rows, err := s.client.KeyVaultSecretVersion.Query().
		Where(keyvaultsecretversion.TenantUIDEQ(tenantUID), keyvaultsecretversion.VaultUIDEQ(vaultUID), keyvaultsecretversion.NameEQ(name)).
		Order(keyvaultsecretversion.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyVaultSecretVersion, 0, len(rows))
	for _, row := range rows {
		out = append(out, keyVaultSecretVersionFromEnt(row))
	}
	return out, nil
}

// ListKeyVaultSecrets returns the latest version metadata for every secret name
// in a vault, ordered by name.
func (s *Store) ListKeyVaultSecrets(ctx context.Context, tenantUID, vaultUID string) ([]KeyVaultSecretVersion, error) {
	rows, err := s.client.KeyVaultSecretVersion.Query().
		Where(keyvaultsecretversion.TenantUIDEQ(tenantUID), keyvaultsecretversion.VaultUIDEQ(vaultUID)).
		Order(keyvaultsecretversion.ByName(), ent.Desc(keyvaultsecretversion.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]KeyVaultSecretVersion, 0, len(rows))
	for _, row := range rows {
		if seen[row.Name] {
			continue
		}
		seen[row.Name] = true
		out = append(out, keyVaultSecretVersionFromEnt(row))
	}
	return out, nil
}

// UpdateKeyVaultSecretVersion updates a version's non-secret metadata in place.
func (s *Store) UpdateKeyVaultSecretVersion(ctx context.Context, tenantUID, vaultUID, name, version, contentType string, tags map[string]string, enabled bool, updated int64, nbf, exp *int64) error {
	if tags == nil {
		tags = map[string]string{}
	}
	n, err := s.client.KeyVaultSecretVersion.Update().
		Where(keyvaultsecretversion.TenantUIDEQ(tenantUID), keyvaultsecretversion.VaultUIDEQ(vaultUID),
			keyvaultsecretversion.NameEQ(name), keyvaultsecretversion.VersionEQ(version)).
		SetContentType(contentType).SetTags(tags).SetEnabled(enabled).SetUpdated(updated).
		SetNillableNbf(nbf).SetNillableExp(exp).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteKeyVaultSecretVersion deletes a specific version, or all versions when
// version is empty. Deleting an absent version is a no-op.
func (s *Store) DeleteKeyVaultSecretVersion(ctx context.Context, tenantUID, vaultUID, name, version string) error {
	q := s.client.KeyVaultSecretVersion.Delete().
		Where(keyvaultsecretversion.TenantUIDEQ(tenantUID), keyvaultsecretversion.VaultUIDEQ(vaultUID), keyvaultsecretversion.NameEQ(name))
	if version != "" {
		q = q.Where(keyvaultsecretversion.VersionEQ(version))
	}
	_, err := q.Exec(ctx)
	return err
}

// DeleteKeyVaultSecretsForVault removes all secret version metadata for a vault.
func (s *Store) DeleteKeyVaultSecretsForVault(ctx context.Context, tenantUID, vaultUID string) error {
	_, err := s.client.KeyVaultSecretVersion.Delete().
		Where(keyvaultsecretversion.TenantUIDEQ(tenantUID), keyvaultsecretversion.VaultUIDEQ(vaultUID)).Exec(ctx)
	return err
}

// PutKeyVaultSecretAtomic writes an encrypted versioned secret row, an optional
// current-version ref row (create or rotate) and the secret version metadata in
// a single transaction. If any write fails the whole operation rolls back, so a
// crash between the value and metadata writes can never leave an orphaned value
// or an invisible version.
func (s *Store) PutKeyVaultSecretAtomic(ctx context.Context, versioned domain.Secret, current *domain.Secret, currentExists bool, meta KeyVaultSecretVersion) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := createSecretTx(ctx, tx, versioned); err != nil {
		return err
	}
	if current != nil {
		if currentExists {
			if err := rotateSecretTx(ctx, tx, *current); err != nil {
				return err
			}
		} else {
			if err := createSecretTx(ctx, tx, *current); err != nil {
				return err
			}
		}
	}
	if meta.Tags == nil {
		meta.Tags = map[string]string{}
	}
	if _, err := tx.KeyVaultSecretVersion.Create().
		SetUID(meta.UID).SetTenantUID(meta.TenantUID).SetVaultUID(meta.VaultUID).
		SetName(meta.Name).SetVersion(meta.Version).SetContentType(meta.ContentType).
		SetTags(meta.Tags).SetEnabled(meta.Enabled).SetCreated(meta.Created).SetUpdated(meta.Updated).
		SetNillableNbf(meta.Nbf).SetNillableExp(meta.Exp).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	return tx.Commit()
}

func createSecretTx(ctx context.Context, tx *ent.Tx, sec domain.Secret) error {
	if sec.CreatedAt.IsZero() {
		sec.CreatedAt = nowUTC()
	}
	if sec.Version == 0 {
		sec.Version = 1
	}
	_, err := tx.Secret.Create().
		SetUID(sec.UID).SetTenantUID(sec.TenantUID).SetScopeUID(sec.ScopeUID).SetRef(sec.Ref).
		SetVersion(sec.Version).SetKeyID(sec.KeyID).SetCiphertext(sec.Ciphertext).SetNonce(sec.Nonce).SetCreatedAt(sec.CreatedAt).Save(ctx)
	return mapConstraint(err)
}

func rotateSecretTx(ctx context.Context, tx *ent.Tx, sec domain.Secret) error {
	n, err := tx.Secret.Update().Where(secret.TenantUIDEQ(sec.TenantUID), secret.RefEQ(sec.Ref)).
		SetCiphertext(sec.Ciphertext).SetNonce(sec.Nonce).SetKeyID(sec.KeyID).SetVersion(sec.Version).SetCreatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
