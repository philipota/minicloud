package store

import (
	"context"
	"strconv"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/vaultset"
	"github.com/philipota/minicloud/internal/store/ent/vaultsetversion"
)

func vaultSetFromEnt(e *ent.VaultSet) domain.VaultSet {
	return domain.VaultSet{
		UID: e.UID, TenantUID: e.TenantUID, Name: e.Name, EntryCount: e.EntryCount,
		KeyVersion: e.KeyVersion, KeyFingerprint: e.KeyFingerprint, Version: e.Version,
		ETag: strconv.Itoa(e.Version), Ciphertext: e.Ciphertext, Nonce: e.Nonce,
		CreatedBy: e.CreatedBy, UpdatedBy: e.UpdatedBy, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func vaultVersionFromEnt(e *ent.VaultSetVersion) domain.VaultSetVersion {
	return domain.VaultSetVersion{
		UID: e.UID, SetUID: e.VaultSetUID, TenantUID: e.TenantUID, Version: e.Version, Reason: e.Reason,
		Name: e.Name, KeyVersion: e.KeyVersion, KeyFingerprint: e.KeyFingerprint,
		EntryCount: e.EntryCount, Ciphertext: e.Ciphertext, Nonce: e.Nonce,
		CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt,
	}
}

func (s *Store) CreateVaultSet(ctx context.Context, set domain.VaultSet, version domain.VaultSetVersion) error {
	if set.CreatedAt.IsZero() {
		set.CreatedAt = nowUTC()
	}
	if set.UpdatedAt.IsZero() {
		set.UpdatedAt = set.CreatedAt
	}
	if version.CreatedAt.IsZero() {
		version.CreatedAt = set.CreatedAt
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.VaultSet.Create().
		SetUID(set.UID).SetTenantUID(set.TenantUID).SetName(set.Name).
		SetKeyVersion(set.KeyVersion).SetKeyFingerprint(set.KeyFingerprint).SetVersion(set.Version).
		SetEntryCount(set.EntryCount).SetCiphertext(set.Ciphertext).SetNonce(set.Nonce).
		SetCreatedBy(set.CreatedBy).SetUpdatedBy(set.UpdatedBy).
		SetCreatedAt(set.CreatedAt).SetUpdatedAt(set.UpdatedAt).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	if _, err := tx.VaultSetVersion.Create().
		SetUID(version.UID).SetTenantUID(version.TenantUID).SetVaultSetUID(version.SetUID).
		SetVersion(version.Version).SetReason(version.Reason).SetName(version.Name).
		SetKeyVersion(version.KeyVersion).SetKeyFingerprint(version.KeyFingerprint).
		SetEntryCount(version.EntryCount).SetCiphertext(version.Ciphertext).SetNonce(version.Nonce).
		SetCreatedBy(version.CreatedBy).SetCreatedAt(version.CreatedAt).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	return tx.Commit()
}

// ListAllVaultSetsRaw returns every legacy vault set including its encrypted
// ciphertext/nonce fields so the unified KeyVault migration can decrypt and
// import it. It never exposes plaintext entries.
func (s *Store) ListAllVaultSetsRaw(ctx context.Context) ([]domain.VaultSet, error) {
	rows, err := s.client.VaultSet.Query().Order(ent.Asc(vaultset.FieldUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.VaultSet, 0, len(rows))
	for _, row := range rows {
		out = append(out, vaultSetFromEnt(row))
	}
	return out, nil
}

func (s *Store) GetVaultSet(ctx context.Context, tenantUID, uid string) (domain.VaultSet, error) {
	set, err := s.client.VaultSet.Query().Where(vaultset.TenantUIDEQ(tenantUID), vaultset.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return domain.VaultSet{}, mapNotFound(err)
	}
	return vaultSetFromEnt(set), nil
}

func (s *Store) ListVaultSets(ctx context.Context, tenantUID string) ([]domain.VaultSet, error) {
	rows, err := s.client.VaultSet.Query().Where(vaultset.TenantUIDEQ(tenantUID)).
		Order(ent.Desc(vaultset.FieldUpdatedAt), ent.Asc(vaultset.FieldUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.VaultSet, 0, len(rows))
	for _, row := range rows {
		set := vaultSetFromEnt(row)
		set.Ciphertext, set.Nonce = nil, nil
		out = append(out, set)
	}
	return out, nil
}

func (s *Store) UpdateVaultSet(ctx context.Context, expectedVersion int, set domain.VaultSet, version domain.VaultSetVersion) error {
	if set.UpdatedAt.IsZero() {
		set.UpdatedAt = nowUTC()
	}
	if version.CreatedAt.IsZero() {
		version.CreatedAt = set.UpdatedAt
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := tx.VaultSet.Query().Where(vaultset.TenantUIDEQ(set.TenantUID), vaultset.UIDEQ(set.UID)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	if expectedVersion > 0 && current.Version != expectedVersion {
		return ErrStaleGeneration
	}
	if _, err := current.Update().
		SetName(set.Name).SetKeyVersion(set.KeyVersion).SetKeyFingerprint(set.KeyFingerprint).
		SetVersion(set.Version).SetEntryCount(set.EntryCount).SetCiphertext(set.Ciphertext).
		SetNonce(set.Nonce).SetUpdatedBy(set.UpdatedBy).SetUpdatedAt(set.UpdatedAt).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	if _, err := tx.VaultSetVersion.Create().
		SetUID(version.UID).SetTenantUID(version.TenantUID).SetVaultSetUID(version.SetUID).
		SetVersion(version.Version).SetReason(version.Reason).SetName(version.Name).
		SetKeyVersion(version.KeyVersion).SetKeyFingerprint(version.KeyFingerprint).
		SetEntryCount(version.EntryCount).SetCiphertext(version.Ciphertext).SetNonce(version.Nonce).
		SetCreatedBy(version.CreatedBy).SetCreatedAt(version.CreatedAt).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	return tx.Commit()
}

func (s *Store) DeleteVaultSet(ctx context.Context, tenantUID, uid string, expectedVersion int) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := tx.VaultSet.Query().Where(vaultset.TenantUIDEQ(tenantUID), vaultset.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	if expectedVersion > 0 && current.Version != expectedVersion {
		return ErrStaleGeneration
	}
	if _, err := tx.VaultSetVersion.Delete().Where(vaultsetversion.VaultSetUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if err := tx.VaultSet.DeleteOneID(current.ID).Exec(ctx); err != nil {
		return mapNotFound(err)
	}
	return tx.Commit()
}

func (s *Store) ListVaultSetVersions(ctx context.Context, tenantUID, setUID string) ([]domain.VaultSetVersion, error) {
	if _, err := s.GetVaultSet(ctx, tenantUID, setUID); err != nil {
		return nil, err
	}
	rows, err := s.client.VaultSetVersion.Query().Where(
		vaultsetversion.TenantUIDEQ(tenantUID), vaultsetversion.VaultSetUIDEQ(setUID),
	).Order(ent.Desc(vaultsetversion.FieldVersion)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.VaultSetVersion, 0, len(rows))
	for _, row := range rows {
		v := vaultVersionFromEnt(row)
		v.Ciphertext, v.Nonce = nil, nil
		out = append(out, v)
	}
	return out, nil
}
