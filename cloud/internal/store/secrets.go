package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func (s *Store) CreateSecret(ctx context.Context, sec domain.Secret) error {
	if sec.CreatedAt.IsZero() {
		sec.CreatedAt = nowUTC()
	}
	if sec.Version == 0 {
		sec.Version = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO secrets(uid,tenant_uid,scope_uid,ref,version,ciphertext,nonce,created_at) VALUES (?,?,?,?,?,?,?,?)`,
		sec.UID, sec.TenantUID, sec.ScopeUID, sec.Ref, sec.Version, sec.Ciphertext, sec.Nonce, ts(sec.CreatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) GetSecret(ctx context.Context, ref string) (domain.Secret, error) {
	return s.getSecretWhere(ctx, `ref=?`, ref)
}

func (s *Store) GetSecretForTenant(ctx context.Context, tenantUID, ref string) (domain.Secret, error) {
	return s.getSecretWhere(ctx, `tenant_uid=? AND ref=?`, tenantUID, ref)
}

func (s *Store) getSecretWhere(ctx context.Context, where string, args ...any) (domain.Secret, error) {
	var sec domain.Secret
	var created string
	err := s.db.QueryRowContext(ctx, `SELECT uid,tenant_uid,scope_uid,ref,version,ciphertext,nonce,created_at FROM secrets WHERE `+where, args...).Scan(&sec.UID, &sec.TenantUID, &sec.ScopeUID, &sec.Ref, &sec.Version, &sec.Ciphertext, &sec.Nonce, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Secret{}, ErrNotFound
	}
	if err != nil {
		return domain.Secret{}, err
	}
	sec.CreatedAt = parseTS(created)
	return sec, nil
}

func (s *Store) RotateSecret(ctx context.Context, ref string, ciphertext, nonce []byte) (domain.Secret, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE secrets SET ciphertext=?, nonce=?, version=version+1, created_at=? WHERE ref=?`, ciphertext, nonce, ts(nowUTC()), ref)
	if err != nil {
		return domain.Secret{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Secret{}, ErrNotFound
	}
	return s.GetSecret(ctx, ref)
}

func (s *Store) RotateSecretForTenant(ctx context.Context, tenantUID, ref string, ciphertext, nonce []byte) (domain.Secret, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE secrets SET ciphertext=?, nonce=?, version=version+1, created_at=? WHERE tenant_uid=? AND ref=?`, ciphertext, nonce, ts(nowUTC()), tenantUID, ref)
	if err != nil {
		return domain.Secret{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Secret{}, ErrNotFound
	}
	return s.GetSecretForTenant(ctx, tenantUID, ref)
}

func (s *Store) DeleteSecretForTenant(ctx context.Context, tenantUID, ref string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM secrets WHERE tenant_uid=? AND ref=?`, tenantUID, ref)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
