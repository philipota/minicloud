package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func scanTransitKey(scanner interface{ Scan(...any) error }) (domain.TransitKey, error) {
	var key domain.TransitKey
	var derived, convergent int
	var created, updated string
	err := scanner.Scan(&key.UID, &key.TenantUID, &key.Name, &key.Type, &derived, &convergent, &key.LatestVersion, &key.MinEncryptionVersion, &key.CreatedBy, &created, &updated)
	if err != nil {
		return domain.TransitKey{}, err
	}
	key.Derived = derived != 0
	key.Convergent = convergent != 0
	key.CreatedAt = parseTS(created)
	key.UpdatedAt = parseTS(updated)
	return key, nil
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `INSERT INTO transit_keys(uid,tenant_uid,name,type,derived,convergent,latest_version,min_encryption_version,created_by,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		key.UID, key.TenantUID, key.Name, key.Type, boolInt(key.Derived), boolInt(key.Convergent), key.LatestVersion, key.MinEncryptionVersion, key.CreatedBy, ts(key.CreatedAt), ts(key.UpdatedAt))
	if err != nil {
		if isUnique(err) {
			return ErrConflict
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO transit_key_versions(tenant_uid,key_uid,version,key_fingerprint,ciphertext,nonce,created_at) VALUES (?,?,?,?,?,?,?)`,
		version.TenantUID, version.KeyUID, version.Version, version.KeyFingerprint, version.Ciphertext, version.Nonce, ts(version.CreatedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetTransitKey(ctx context.Context, tenantUID, name string) (domain.TransitKey, error) {
	key, err := scanTransitKey(s.db.QueryRowContext(ctx, `SELECT uid,tenant_uid,name,type,derived,convergent,latest_version,min_encryption_version,created_by,created_at,updated_at FROM transit_keys WHERE tenant_uid=? AND name=?`, tenantUID, name))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TransitKey{}, ErrNotFound
	}
	return key, err
}

func (s *Store) ListTransitKeys(ctx context.Context, tenantUID string) ([]domain.TransitKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,tenant_uid,name,type,derived,convergent,latest_version,min_encryption_version,created_by,created_at,updated_at FROM transit_keys WHERE tenant_uid=? ORDER BY name`, tenantUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.TransitKey{}
	for rows.Next() {
		key, err := scanTransitKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, rows.Err()
}

func (s *Store) GetTransitKeyVersion(ctx context.Context, tenantUID, keyUID string, version int) (domain.TransitKeyVersion, error) {
	var out domain.TransitKeyVersion
	var created string
	err := s.db.QueryRowContext(ctx, `SELECT tenant_uid,key_uid,version,key_fingerprint,ciphertext,nonce,created_at FROM transit_key_versions WHERE tenant_uid=? AND key_uid=? AND version=?`, tenantUID, keyUID, version).
		Scan(&out.TenantUID, &out.KeyUID, &out.Version, &out.KeyFingerprint, &out.Ciphertext, &out.Nonce, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TransitKeyVersion{}, ErrNotFound
	}
	if err != nil {
		return domain.TransitKeyVersion{}, err
	}
	out.CreatedAt = parseTS(created)
	return out, nil
}

func (s *Store) ListTransitKeyVersions(ctx context.Context, tenantUID, keyUID string) ([]domain.TransitKeyVersion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT tenant_uid,key_uid,version,key_fingerprint,ciphertext,nonce,created_at FROM transit_key_versions WHERE tenant_uid=? AND key_uid=? ORDER BY version DESC`, tenantUID, keyUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.TransitKeyVersion{}
	for rows.Next() {
		var v domain.TransitKeyVersion
		var created string
		if err := rows.Scan(&v.TenantUID, &v.KeyUID, &v.Version, &v.KeyFingerprint, &v.Ciphertext, &v.Nonce, &created); err != nil {
			return nil, err
		}
		v.Ciphertext, v.Nonce = nil, nil
		v.CreatedAt = parseTS(created)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) RotateTransitKey(ctx context.Context, expectedLatest int, key domain.TransitKey, version domain.TransitKeyVersion) error {
	if key.UpdatedAt.IsZero() {
		key.UpdatedAt = nowUTC()
	}
	if version.CreatedAt.IsZero() {
		version.CreatedAt = key.UpdatedAt
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	query := `UPDATE transit_keys SET latest_version=?, min_encryption_version=?, updated_at=? WHERE tenant_uid=? AND uid=?`
	args := []any{key.LatestVersion, key.MinEncryptionVersion, ts(key.UpdatedAt), key.TenantUID, key.UID}
	if expectedLatest > 0 {
		query += ` AND latest_version=?`
		args = append(args, expectedLatest)
	}
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		getErr := tx.QueryRowContext(ctx, `SELECT 1 FROM transit_keys WHERE tenant_uid=? AND uid=?`, key.TenantUID, key.UID).Scan(&exists)
		if errors.Is(getErr, sql.ErrNoRows) {
			return ErrNotFound
		}
		return ErrStaleGeneration
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO transit_key_versions(tenant_uid,key_uid,version,key_fingerprint,ciphertext,nonce,created_at) VALUES (?,?,?,?,?,?,?)`,
		version.TenantUID, version.KeyUID, version.Version, version.KeyFingerprint, version.Ciphertext, version.Nonce, ts(version.CreatedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteTransitKey(ctx context.Context, tenantUID, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM transit_keys WHERE tenant_uid=? AND name=?`, tenantUID, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
