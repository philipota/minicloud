package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func scanPrincipal(row rowScanner) (domain.Principal, error) {
	var p domain.Principal
	var groups, created, updated string
	var disabled int
	if err := row.Scan(&p.UID, &p.Kind, &p.TenantUID, &p.Subject, &p.Email, &p.Name, &groups, &p.SecretHash, &disabled, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Principal{}, ErrNotFound
		}
		return domain.Principal{}, err
	}
	_ = json.Unmarshal([]byte(groups), &p.Groups)
	p.Disabled = disabled != 0
	p.CreatedAt = parseTS(created)
	p.UpdatedAt = parseTS(updated)
	return p, nil
}

const principalCols = `uid,kind,tenant_uid,subject,email,name,groups,secret_hash,disabled,created_at,updated_at`

func (s *Store) UpsertUserBySubject(ctx context.Context, tenantUID, subject, email, name string, groups []string) (domain.Principal, error) {
	existing, err := s.GetPrincipalBySubject(ctx, tenantUID, subject)
	now := nowUTC()
	groupsRaw, _ := json.Marshal(groups)
	if err == nil {
		_, uerr := s.db.ExecContext(ctx, `UPDATE principals SET email=?, name=?, groups=?, updated_at=? WHERE uid=?`, email, name, string(groupsRaw), ts(now), existing.UID)
		if uerr != nil {
			return domain.Principal{}, uerr
		}
		return s.GetPrincipal(ctx, existing.UID)
	}
	if !errors.Is(err, ErrNotFound) {
		return domain.Principal{}, err
	}
	uid, uerr := domain.NewUID()
	if uerr != nil {
		return domain.Principal{}, uerr
	}
	_, uerr = s.db.ExecContext(ctx, `INSERT INTO principals(uid,kind,tenant_uid,subject,email,name,groups,secret_hash,disabled,created_at,updated_at) VALUES (?,?,?,?,?,?,?,'',0,?,?)`,
		uid, "user", tenantUID, subject, email, name, string(groupsRaw), ts(now), ts(now))
	if uerr != nil {
		return domain.Principal{}, uerr
	}
	return s.GetPrincipal(ctx, uid)
}

func (s *Store) GetPrincipal(ctx context.Context, uid string) (domain.Principal, error) {
	return scanPrincipal(s.db.QueryRowContext(ctx, `SELECT `+principalCols+` FROM principals WHERE uid=?`, uid))
}

func (s *Store) GetPrincipalBySubject(ctx context.Context, tenantUID, subject string) (domain.Principal, error) {
	return scanPrincipal(s.db.QueryRowContext(ctx, `SELECT `+principalCols+` FROM principals WHERE tenant_uid=? AND kind='user' AND subject=?`, tenantUID, subject))
}

func (s *Store) GetServicePrincipalByName(ctx context.Context, tenantUID, name string) (domain.Principal, error) {
	return scanPrincipal(s.db.QueryRowContext(ctx, `SELECT `+principalCols+` FROM principals WHERE tenant_uid=? AND kind='service_principal' AND (uid=? OR name=?)`, tenantUID, name, name))
}

func (s *Store) ListPrincipals(ctx context.Context, tenantUID string) ([]domain.Principal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+principalCols+` FROM principals WHERE tenant_uid=? ORDER BY kind, name`, tenantUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Principal{}
	for rows.Next() {
		p, err := scanPrincipal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CreateServicePrincipal(ctx context.Context, p domain.Principal) error {
	now := nowUTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO principals(uid,kind,tenant_uid,subject,email,name,groups,secret_hash,disabled,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		p.UID, "service_principal", p.TenantUID, p.Subject, p.Email, p.Name, "[]", p.SecretHash, 0, ts(p.CreatedAt), ts(p.UpdatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) UpdatePrincipalSecretHash(ctx context.Context, uid, hash string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE principals SET secret_hash=?, updated_at=? WHERE uid=?`, hash, ts(nowUTC()), uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateRoleAssignment(ctx context.Context, a domain.RoleAssignment) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO role_assignments(uid,principal_uid,role,scope_type,scope_uid,tenant_uid) VALUES (?,?,?,?,?,?)`, a.UID, a.PrincipalUID, a.Role, a.ScopeType, a.ScopeUID, a.TenantUID)
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) ListRoleAssignmentsFor(ctx context.Context, principalUID string) ([]domain.RoleAssignment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,principal_uid,role,scope_type,scope_uid,tenant_uid FROM role_assignments WHERE principal_uid=?`, principalUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssignments(rows)
}

func (s *Store) ListRoleAssignments(ctx context.Context, tenantUID string) ([]domain.RoleAssignment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,principal_uid,role,scope_type,scope_uid,tenant_uid FROM role_assignments WHERE tenant_uid=? OR tenant_uid=''`, tenantUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssignments(rows)
}

func scanAssignments(rows *sql.Rows) ([]domain.RoleAssignment, error) {
	out := []domain.RoleAssignment{}
	for rows.Next() {
		var a domain.RoleAssignment
		if err := rows.Scan(&a.UID, &a.PrincipalUID, &a.Role, &a.ScopeType, &a.ScopeUID, &a.TenantUID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) DeleteRoleAssignment(ctx context.Context, uid string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM role_assignments WHERE uid=?`, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateToken(ctx context.Context, t domain.Token) error {
	if t.CreatedAt.IsZero() {
		t.CreatedAt = nowUTC()
	}
	revoked := ""
	if t.RevokedAt != nil {
		revoked = ts(*t.RevokedAt)
	}
	used := ""
	if t.LastUsedAt != nil {
		used = ts(*t.LastUsedAt)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO tokens(uid,principal_uid,token_hash,name,expires_at,revoked_at,last_used_at,created_at) VALUES (?,?,?,?,?,?,?,?)`,
		t.UID, t.PrincipalUID, t.TokenHash, t.Name, ts(t.ExpiresAt), revoked, used, ts(t.CreatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func scanToken(row rowScanner) (domain.Token, error) {
	var t domain.Token
	var expires, revoked, used, created string
	if err := row.Scan(&t.UID, &t.PrincipalUID, &t.TokenHash, &t.Name, &expires, &revoked, &used, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Token{}, ErrNotFound
		}
		return domain.Token{}, err
	}
	t.ExpiresAt = parseTS(expires)
	t.CreatedAt = parseTS(created)
	if revoked != "" {
		v := parseTS(revoked)
		t.RevokedAt = &v
	}
	if used != "" {
		v := parseTS(used)
		t.LastUsedAt = &v
	}
	return t, nil
}

func (s *Store) GetTokenByHash(ctx context.Context, hash string) (domain.Token, error) {
	return scanToken(s.db.QueryRowContext(ctx, `SELECT uid,principal_uid,token_hash,name,expires_at,revoked_at,last_used_at,created_at FROM tokens WHERE token_hash=?`, hash))
}

func (s *Store) RevokeToken(ctx context.Context, uid string) error {
	now := ts(nowUTC())
	res, err := s.db.ExecContext(ctx, `UPDATE tokens SET revoked_at=CASE WHEN revoked_at='' THEN ? ELSE revoked_at END WHERE uid=?`, now, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) TouchToken(ctx context.Context, uid string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE tokens SET last_used_at=? WHERE uid=?`, ts(nowUTC()), uid)
	return err
}

var _ = time.Now

func (s *Store) DeletePrincipal(ctx context.Context, uid string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM tokens WHERE principal_uid=?`, `DELETE FROM role_assignments WHERE principal_uid=?`, `DELETE FROM principals WHERE uid=?`} {
		if _, err := tx.ExecContext(ctx, q, uid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) FindUserBySubject(ctx context.Context, subject string) (domain.Principal, error) {
	return scanPrincipal(s.db.QueryRowContext(ctx, `SELECT `+principalCols+` FROM principals WHERE kind='user' AND subject=? ORDER BY created_at LIMIT 1`, subject))
}

func (s *Store) CreateManagedIdentity(ctx context.Context, tenantUID, resourceUID, resourceName, keyHash string) (domain.ManagedIdentity, domain.Principal, error) {
	principalUID, err := domain.NewUID()
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	clientID, err := domain.NewUID()
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	now := nowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO principals(uid,kind,tenant_uid,subject,email,name,groups,secret_hash,disabled,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,0,?,?)`,
		principalUID, "managed_identity", tenantUID, "resource:"+resourceUID, "", resourceName+"-identity", "[]", "", ts(now), ts(now)); err != nil {
		if isUnique(err) {
			return domain.ManagedIdentity{}, domain.Principal{}, ErrConflict
		}
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO managed_identities(principal_uid,tenant_uid,resource_uid,client_id,key_hash,created_at) VALUES (?,?,?,?,?,?)`,
		principalUID, tenantUID, resourceUID, clientID, keyHash, ts(now)); err != nil {
		if isUnique(err) {
			return domain.ManagedIdentity{}, domain.Principal{}, ErrConflict
		}
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	mi := domain.ManagedIdentity{PrincipalUID: principalUID, TenantUID: tenantUID, ResourceUID: resourceUID, ClientID: clientID, Type: "SystemAssigned", CreatedAt: now}
	p, err := s.GetPrincipal(ctx, principalUID)
	return mi, p, err
}

func (s *Store) GetManagedIdentityByResource(ctx context.Context, resourceUID string) (domain.ManagedIdentity, error) {
	var mi domain.ManagedIdentity
	var created string
	err := s.db.QueryRowContext(ctx, `SELECT principal_uid,tenant_uid,resource_uid,client_id,created_at FROM managed_identities WHERE resource_uid=?`, resourceUID).Scan(&mi.PrincipalUID, &mi.TenantUID, &mi.ResourceUID, &mi.ClientID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ManagedIdentity{}, ErrNotFound
	}
	if err != nil {
		return domain.ManagedIdentity{}, err
	}
	mi.Type = "SystemAssigned"
	mi.CreatedAt = parseTS(created)
	return mi, nil
}

func (s *Store) GetManagedIdentityAuth(ctx context.Context, resourceUID string) (domain.ManagedIdentity, string, domain.Principal, error) {
	var mi domain.ManagedIdentity
	var keyHash, created string
	err := s.db.QueryRowContext(ctx, `SELECT principal_uid,tenant_uid,resource_uid,client_id,key_hash,created_at FROM managed_identities WHERE resource_uid=?`, resourceUID).Scan(&mi.PrincipalUID, &mi.TenantUID, &mi.ResourceUID, &mi.ClientID, &keyHash, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ManagedIdentity{}, "", domain.Principal{}, ErrNotFound
	}
	if err != nil {
		return domain.ManagedIdentity{}, "", domain.Principal{}, err
	}
	mi.Type = "SystemAssigned"
	mi.CreatedAt = parseTS(created)
	p, err := s.GetPrincipal(ctx, mi.PrincipalUID)
	return mi, keyHash, p, err
}

func (s *Store) DeleteManagedIdentityByResource(ctx context.Context, resourceUID string) error {
	mi, err := s.GetManagedIdentityByResource(ctx, resourceUID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.DeletePrincipal(ctx, mi.PrincipalUID)
}
