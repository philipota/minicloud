package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func scanVaultSet(scanner interface{ Scan(...any) error }) (domain.VaultSet, error) {
	var set domain.VaultSet
	var created, updated string
	err := scanner.Scan(&set.UID, &set.TenantUID, &set.Name, &set.KeyVersion, &set.KeyFingerprint, &set.Version, &set.EntryCount, &set.Ciphertext, &set.Nonce, &set.CreatedBy, &set.UpdatedBy, &created, &updated)
	if err != nil {
		return domain.VaultSet{}, err
	}
	set.CreatedAt = parseTS(created)
	set.UpdatedAt = parseTS(updated)
	set.ETag = strconv.Itoa(set.Version)
	return set, nil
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO vault_sets(uid,tenant_uid,name,key_version,key_fingerprint,version,entry_count,ciphertext,nonce,created_by,updated_by,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		set.UID, set.TenantUID, set.Name, set.KeyVersion, set.KeyFingerprint, set.Version, set.EntryCount, set.Ciphertext, set.Nonce, set.CreatedBy, set.UpdatedBy, ts(set.CreatedAt), ts(set.UpdatedAt)); err != nil {
		if isUnique(err) {
			return ErrConflict
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO vault_set_versions(uid,tenant_uid,set_uid,version,reason,name,key_version,key_fingerprint,entry_count,ciphertext,nonce,created_by,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		version.UID, version.TenantUID, version.SetUID, version.Version, version.Reason, version.Name, version.KeyVersion, version.KeyFingerprint, version.EntryCount, version.Ciphertext, version.Nonce, version.CreatedBy, ts(version.CreatedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetVaultSet(ctx context.Context, tenantUID, uid string) (domain.VaultSet, error) {
	set, err := scanVaultSet(s.db.QueryRowContext(ctx, `SELECT uid,tenant_uid,name,key_version,key_fingerprint,version,entry_count,ciphertext,nonce,created_by,updated_by,created_at,updated_at FROM vault_sets WHERE tenant_uid=? AND uid=?`, tenantUID, uid))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.VaultSet{}, ErrNotFound
	}
	return set, err
}

func (s *Store) ListVaultSets(ctx context.Context, tenantUID string) ([]domain.VaultSet, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,tenant_uid,name,key_version,key_fingerprint,version,entry_count,ciphertext,nonce,created_by,updated_by,created_at,updated_at FROM vault_sets WHERE tenant_uid=? ORDER BY updated_at DESC, uid`, tenantUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.VaultSet{}
	for rows.Next() {
		set, err := scanVaultSet(rows)
		if err != nil {
			return nil, err
		}
		// List responses never carry ciphertext.
		set.Ciphertext, set.Nonce = nil, nil
		out = append(out, set)
	}
	return out, rows.Err()
}

func (s *Store) UpdateVaultSet(ctx context.Context, expectedVersion int, set domain.VaultSet, version domain.VaultSetVersion) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if set.UpdatedAt.IsZero() {
		set.UpdatedAt = nowUTC()
	}
	if version.CreatedAt.IsZero() {
		version.CreatedAt = set.UpdatedAt
	}
	query := `UPDATE vault_sets SET name=?, key_version=?, key_fingerprint=?, version=?, entry_count=?, ciphertext=?, nonce=?, updated_by=?, updated_at=? WHERE tenant_uid=? AND uid=?`
	args := []any{set.Name, set.KeyVersion, set.KeyFingerprint, set.Version, set.EntryCount, set.Ciphertext, set.Nonce, set.UpdatedBy, ts(set.UpdatedAt), set.TenantUID, set.UID}
	if expectedVersion > 0 {
		query += ` AND version=?`
		args = append(args, expectedVersion)
	}
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		getErr := tx.QueryRowContext(ctx, `SELECT 1 FROM vault_sets WHERE tenant_uid=? AND uid=?`, set.TenantUID, set.UID).Scan(&exists)
		if errors.Is(getErr, sql.ErrNoRows) {
			return ErrNotFound
		}
		return ErrStaleGeneration
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO vault_set_versions(uid,tenant_uid,set_uid,version,reason,name,key_version,key_fingerprint,entry_count,ciphertext,nonce,created_by,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		version.UID, version.TenantUID, version.SetUID, version.Version, version.Reason, version.Name, version.KeyVersion, version.KeyFingerprint, version.EntryCount, version.Ciphertext, version.Nonce, version.CreatedBy, ts(version.CreatedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteVaultSet(ctx context.Context, tenantUID, uid string, expectedVersion int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	query := `DELETE FROM vault_sets WHERE tenant_uid=? AND uid=?`
	args := []any{tenantUID, uid}
	if expectedVersion > 0 {
		query += ` AND version=?`
		args = append(args, expectedVersion)
	}
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		getErr := tx.QueryRowContext(ctx, `SELECT 1 FROM vault_sets WHERE tenant_uid=? AND uid=?`, tenantUID, uid).Scan(&exists)
		if errors.Is(getErr, sql.ErrNoRows) {
			return ErrNotFound
		}
		return ErrStaleGeneration
	}
	return tx.Commit()
}

func (s *Store) ListVaultSetVersions(ctx context.Context, tenantUID, setUID string) ([]domain.VaultSetVersion, error) {
	if _, err := s.GetVaultSet(ctx, tenantUID, setUID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT uid,set_uid,tenant_uid,version,reason,name,key_version,key_fingerprint,entry_count,ciphertext,nonce,created_by,created_at FROM vault_set_versions WHERE tenant_uid=? AND set_uid=? ORDER BY version DESC`, tenantUID, setUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.VaultSetVersion{}
	for rows.Next() {
		var v domain.VaultSetVersion
		var created string
		if err := rows.Scan(&v.UID, &v.SetUID, &v.TenantUID, &v.Version, &v.Reason, &v.Name, &v.KeyVersion, &v.KeyFingerprint, &v.EntryCount, &v.Ciphertext, &v.Nonce, &v.CreatedBy, &created); err != nil {
			return nil, err
		}
		v.CreatedAt = parseTS(created)
		v.Ciphertext, v.Nonce = nil, nil
		out = append(out, v)
	}
	return out, rows.Err()
}
