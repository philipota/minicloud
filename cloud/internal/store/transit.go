package store

import (
	"context"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/transitkey"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/transitkeyversion"
)

func transitKeyFromEnt(e *ent.TransitKey) domain.TransitKey {
	return domain.TransitKey{
		UID: e.UID, TenantUID: e.TenantUID, Name: e.Name, Type: e.Type,
		Derived: e.Derived, Convergent: e.Convergent,
		LatestVersion: e.LatestVersion, MinEncryptionVersion: e.MinEncryptionVersion,
		CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func transitVersionFromEnt(e *ent.TransitKeyVersion) domain.TransitKeyVersion {
	return domain.TransitKeyVersion{
		TenantUID: e.TenantUID, KeyUID: e.KeyUID, Version: e.Version,
		KeyFingerprint: e.KeyFingerprint, Ciphertext: e.Ciphertext, Nonce: e.Nonce, CreatedAt: e.CreatedAt,
	}
}

func (s *Store) CreateTransitKey(ctx context.Context, key domain.TransitKey, version domain.TransitKeyVersion) error {
	if key.CreatedAt.IsZero() {
		key.CreatedAt = nowUTC()
	}
	if key.UpdatedAt.IsZero() {
		key.UpdatedAt = key.CreatedAt
	}
	if version.CreatedAt.IsZero() {
		version.CreatedAt = key.CreatedAt
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.TransitKey.Create().
		SetUID(key.UID).SetTenantUID(key.TenantUID).SetName(key.Name).SetType(key.Type).
		SetDerived(key.Derived).SetConvergent(key.Convergent).
		SetLatestVersion(key.LatestVersion).SetMinEncryptionVersion(key.MinEncryptionVersion).
		SetCreatedBy(key.CreatedBy).SetCreatedAt(key.CreatedAt).SetUpdatedAt(key.UpdatedAt).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	if _, err := tx.TransitKeyVersion.Create().
		SetTenantUID(version.TenantUID).SetKeyUID(version.KeyUID).SetVersion(version.Version).
		SetKeyFingerprint(version.KeyFingerprint).SetCiphertext(version.Ciphertext).SetNonce(version.Nonce).
		SetCreatedAt(version.CreatedAt).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	return tx.Commit()
}

func (s *Store) GetTransitKey(ctx context.Context, tenantUID, name string) (domain.TransitKey, error) {
	key, err := s.client.TransitKey.Query().Where(transitkey.TenantUIDEQ(tenantUID), transitkey.NameEQ(name)).Only(ctx)
	if err != nil {
		return domain.TransitKey{}, mapNotFound(err)
	}
	return transitKeyFromEnt(key), nil
}

func (s *Store) ListTransitKeys(ctx context.Context, tenantUID string) ([]domain.TransitKey, error) {
	rows, err := s.client.TransitKey.Query().Where(transitkey.TenantUIDEQ(tenantUID)).Order(transitkey.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.TransitKey, 0, len(rows))
	for _, row := range rows {
		out = append(out, transitKeyFromEnt(row))
	}
	return out, nil
}

func (s *Store) GetTransitKeyVersion(ctx context.Context, tenantUID, keyUID string, version int) (domain.TransitKeyVersion, error) {
	v, err := s.client.TransitKeyVersion.Query().Where(
		transitkeyversion.TenantUIDEQ(tenantUID), transitkeyversion.KeyUIDEQ(keyUID), transitkeyversion.VersionEQ(version),
	).Only(ctx)
	if err != nil {
		return domain.TransitKeyVersion{}, mapNotFound(err)
	}
	return transitVersionFromEnt(v), nil
}

func (s *Store) ListTransitKeyVersions(ctx context.Context, tenantUID, keyUID string) ([]domain.TransitKeyVersion, error) {
	rows, err := s.client.TransitKeyVersion.Query().Where(
		transitkeyversion.TenantUIDEQ(tenantUID), transitkeyversion.KeyUIDEQ(keyUID),
	).Order(ent.Desc(transitkeyversion.FieldVersion)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.TransitKeyVersion, 0, len(rows))
	for _, row := range rows {
		v := transitVersionFromEnt(row)
		v.Ciphertext, v.Nonce = nil, nil
		out = append(out, v)
	}
	return out, nil
}

func (s *Store) RotateTransitKey(ctx context.Context, expectedLatest int, key domain.TransitKey, version domain.TransitKeyVersion) error {
	if key.UpdatedAt.IsZero() {
		key.UpdatedAt = nowUTC()
	}
	if version.CreatedAt.IsZero() {
		version.CreatedAt = key.UpdatedAt
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := tx.TransitKey.Query().Where(transitkey.TenantUIDEQ(key.TenantUID), transitkey.UIDEQ(key.UID)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	if expectedLatest > 0 && current.LatestVersion != expectedLatest {
		return ErrStaleGeneration
	}
	if _, err := current.Update().
		SetLatestVersion(key.LatestVersion).SetMinEncryptionVersion(key.MinEncryptionVersion).
		SetUpdatedAt(key.UpdatedAt).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	if _, err := tx.TransitKeyVersion.Create().
		SetTenantUID(version.TenantUID).SetKeyUID(version.KeyUID).SetVersion(version.Version).
		SetKeyFingerprint(version.KeyFingerprint).SetCiphertext(version.Ciphertext).SetNonce(version.Nonce).
		SetCreatedAt(version.CreatedAt).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	return tx.Commit()
}

func (s *Store) DeleteTransitKey(ctx context.Context, tenantUID, name string) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	key, err := tx.TransitKey.Query().Where(transitkey.TenantUIDEQ(tenantUID), transitkey.NameEQ(name)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	if _, err := tx.TransitKeyVersion.Delete().Where(transitkeyversion.KeyUIDEQ(key.UID)).Exec(ctx); err != nil {
		return err
	}
	if err := tx.TransitKey.DeleteOneID(key.ID).Exec(ctx); err != nil {
		return mapNotFound(err)
	}
	return tx.Commit()
}
