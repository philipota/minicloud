package store

import (
	"context"

	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultcertificateversion"
)

// KeyVaultCertificateVersion is the metadata of a canonical Key Vault
// certificate version. It carries only the public certificate DER; a private
// key is never stored here.
type KeyVaultCertificateVersion struct {
	UID         string
	TenantUID   string
	VaultUID    string
	Name        string
	Version     string
	Cer         []byte
	ContentType string
	Kid         string
	Sid         string
	Enabled     bool
	Created     int64
	Updated     int64
	Nbf         *int64
	Exp         *int64
	Tags        map[string]string
	Policy      []byte
}

func keyVaultCertificateVersionFromEnt(e *ent.KeyVaultCertificateVersion) KeyVaultCertificateVersion {
	return KeyVaultCertificateVersion{
		UID:         e.UID,
		TenantUID:   e.TenantUID,
		VaultUID:    e.VaultUID,
		Name:        e.Name,
		Version:     e.Version,
		Cer:         e.Cer,
		ContentType: e.ContentType,
		Kid:         e.Kid,
		Sid:         e.Sid,
		Enabled:     e.Enabled,
		Created:     e.Created,
		Updated:     e.Updated,
		Nbf:         e.Nbf,
		Exp:         e.Exp,
		Tags:        e.Tags,
		Policy:      e.Policy,
	}
}

// CreateKeyVaultCertificateVersion inserts a certificate version metadata row.
func (s *Store) CreateKeyVaultCertificateVersion(ctx context.Context, v KeyVaultCertificateVersion) error {
	if v.Tags == nil {
		v.Tags = map[string]string{}
	}
	_, err := s.client.KeyVaultCertificateVersion.Create().
		SetUID(v.UID).SetTenantUID(v.TenantUID).SetVaultUID(v.VaultUID).
		SetName(v.Name).SetVersion(v.Version).SetCer(v.Cer).SetContentType(v.ContentType).
		SetKid(v.Kid).SetSid(v.Sid).SetEnabled(v.Enabled).SetCreated(v.Created).SetUpdated(v.Updated).
		SetNillableNbf(v.Nbf).SetNillableExp(v.Exp).SetTags(v.Tags).SetPolicy(v.Policy).Save(ctx)
	return mapConstraint(err)
}

// GetKeyVaultCertificateVersion returns a specific certificate version, or the
// latest version when version is empty.
func (s *Store) GetKeyVaultCertificateVersion(ctx context.Context, tenantUID, vaultUID, name, version string) (KeyVaultCertificateVersion, error) {
	q := s.client.KeyVaultCertificateVersion.Query().
		Where(keyvaultcertificateversion.TenantUIDEQ(tenantUID), keyvaultcertificateversion.VaultUIDEQ(vaultUID), keyvaultcertificateversion.NameEQ(name))
	if version != "" {
		q = q.Where(keyvaultcertificateversion.VersionEQ(version))
	}
	row, err := q.Order(ent.Desc(keyvaultcertificateversion.FieldID)).First(ctx)
	if err != nil {
		return KeyVaultCertificateVersion{}, mapNotFound(err)
	}
	return keyVaultCertificateVersionFromEnt(row), nil
}

// ListKeyVaultCertificateVersions returns every version of a certificate in
// insertion order (oldest first).
func (s *Store) ListKeyVaultCertificateVersions(ctx context.Context, tenantUID, vaultUID, name string) ([]KeyVaultCertificateVersion, error) {
	rows, err := s.client.KeyVaultCertificateVersion.Query().
		Where(keyvaultcertificateversion.TenantUIDEQ(tenantUID), keyvaultcertificateversion.VaultUIDEQ(vaultUID), keyvaultcertificateversion.NameEQ(name)).
		Order(keyvaultcertificateversion.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyVaultCertificateVersion, 0, len(rows))
	for _, row := range rows {
		out = append(out, keyVaultCertificateVersionFromEnt(row))
	}
	return out, nil
}

// ListKeyVaultCertificates returns the latest version metadata for every
// certificate name in a vault, ordered by name.
func (s *Store) ListKeyVaultCertificates(ctx context.Context, tenantUID, vaultUID string) ([]KeyVaultCertificateVersion, error) {
	rows, err := s.client.KeyVaultCertificateVersion.Query().
		Where(keyvaultcertificateversion.TenantUIDEQ(tenantUID), keyvaultcertificateversion.VaultUIDEQ(vaultUID)).
		Order(keyvaultcertificateversion.ByName(), ent.Desc(keyvaultcertificateversion.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]KeyVaultCertificateVersion, 0, len(rows))
	for _, row := range rows {
		if seen[row.Name] {
			continue
		}
		seen[row.Name] = true
		out = append(out, keyVaultCertificateVersionFromEnt(row))
	}
	return out, nil
}

// UpdateKeyVaultCertificateVersion updates a certificate version's non-secret
// metadata in place.
func (s *Store) UpdateKeyVaultCertificateVersion(ctx context.Context, tenantUID, vaultUID, name, version string, tags map[string]string, enabled bool, updated int64, nbf, exp *int64) error {
	if tags == nil {
		tags = map[string]string{}
	}
	n, err := s.client.KeyVaultCertificateVersion.Update().
		Where(keyvaultcertificateversion.TenantUIDEQ(tenantUID), keyvaultcertificateversion.VaultUIDEQ(vaultUID),
			keyvaultcertificateversion.NameEQ(name), keyvaultcertificateversion.VersionEQ(version)).
		SetTags(tags).SetEnabled(enabled).SetUpdated(updated).
		SetNillableNbf(nbf).SetNillableExp(exp).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteKeyVaultCertificateVersion deletes a specific certificate version, or
// all versions when version is empty. Deleting an absent version is a no-op.
func (s *Store) DeleteKeyVaultCertificateVersion(ctx context.Context, tenantUID, vaultUID, name, version string) error {
	q := s.client.KeyVaultCertificateVersion.Delete().
		Where(keyvaultcertificateversion.TenantUIDEQ(tenantUID), keyvaultcertificateversion.VaultUIDEQ(vaultUID), keyvaultcertificateversion.NameEQ(name))
	if version != "" {
		q = q.Where(keyvaultcertificateversion.VersionEQ(version))
	}
	_, err := q.Exec(ctx)
	return err
}

// DeleteKeyVaultCertificatesForVault removes all certificate version metadata
// for a vault.
func (s *Store) DeleteKeyVaultCertificatesForVault(ctx context.Context, tenantUID, vaultUID string) error {
	_, err := s.client.KeyVaultCertificateVersion.Delete().
		Where(keyvaultcertificateversion.TenantUIDEQ(tenantUID), keyvaultcertificateversion.VaultUIDEQ(vaultUID)).Exec(ctx)
	return err
}
