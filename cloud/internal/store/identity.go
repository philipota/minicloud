package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func scanPrincipal(row rowScanner) (domain.Principal, error) {
	var p domain.Principal
	var groups, created, updated string
	var disabled int
	if err := row.Scan(&p.UID, &p.Kind, &p.TenantUID, &p.Subject, &p.Email, &p.Name, &groups, &p.SecretHash, &p.SecurityStamp, &disabled, &created, &updated); err != nil {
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

const principalCols = `uid,kind,tenant_uid,subject,email,name,groups,secret_hash,security_stamp,disabled,created_at,updated_at`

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
	scopesRaw, _ := json.Marshal(t.Scopes)
	_, err := s.db.ExecContext(ctx, `INSERT INTO tokens(uid,principal_uid,token_hash,name,expires_at,revoked_at,last_used_at,created_at,client_id,scopes) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		t.UID, t.PrincipalUID, t.TokenHash, t.Name, ts(t.ExpiresAt), revoked, used, ts(t.CreatedAt), t.ClientID, string(scopesRaw))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func scanToken(row rowScanner) (domain.Token, error) {
	var t domain.Token
	var expires, revoked, used, created, scopes string
	if err := row.Scan(&t.UID, &t.PrincipalUID, &t.TokenHash, &t.Name, &expires, &revoked, &used, &created, &t.ClientID, &scopes); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Token{}, ErrNotFound
		}
		return domain.Token{}, err
	}
	_ = json.Unmarshal([]byte(scopes), &t.Scopes)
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
	return scanToken(s.db.QueryRowContext(ctx, `SELECT uid,principal_uid,token_hash,name,expires_at,revoked_at,last_used_at,created_at,client_id,scopes FROM tokens WHERE token_hash=?`, hash))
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
	principal, perr := s.GetPrincipal(ctx, uid)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM tokens WHERE principal_uid=?`, `DELETE FROM oauth_refresh_tokens WHERE principal_uid=?`, `DELETE FROM role_assignments WHERE principal_uid=?`, `DELETE FROM principals WHERE uid=?`} {
		if _, err := tx.ExecContext(ctx, q, uid); err != nil {
			return err
		}
	}
	if perr == nil && principal.Kind == "group" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM role_assignments WHERE tenant_uid=? AND principal_uid=?`, principal.TenantUID, principal.Name); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpdateUserProfile(ctx context.Context, uid, name, email string, disabled bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE principals SET name=?, email=?, disabled=?, updated_at=? WHERE uid=? AND kind='user'`,
		name, strings.ToLower(strings.TrimSpace(email)), boolInt(disabled), ts(nowUTC()), uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) FindUserByEmail(ctx context.Context, tenantUID, email string) (domain.Principal, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return domain.Principal{}, ErrNotFound
	}
	return scanPrincipal(s.db.QueryRowContext(ctx, `SELECT `+principalCols+` FROM principals WHERE tenant_uid=? AND kind='user' AND lower(email)=? ORDER BY created_at LIMIT 1`, tenantUID, email))
}

func (s *Store) SyncFederatedUserGroups(ctx context.Context, tenantUID, subject string, groups []string) (domain.Principal, error) {
	existing, err := s.GetPrincipalBySubject(ctx, tenantUID, subject)
	if err != nil {
		return domain.Principal{}, err
	}
	groupsRaw, _ := json.Marshal(groups)
	if _, err := s.db.ExecContext(ctx, `UPDATE principals SET groups=?, updated_at=? WHERE uid=?`, string(groupsRaw), ts(nowUTC()), existing.UID); err != nil {
		return domain.Principal{}, err
	}
	return s.GetPrincipal(ctx, existing.UID)
}

func (s *Store) EffectiveGroups(ctx context.Context, tenantUID, principalUID string) ([]string, error) {
	p, err := s.GetPrincipal(ctx, principalUID)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, g := range p.Groups {
		g = strings.TrimSpace(g)
		if g != "" {
			set[g] = true
		}
	}
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE grp(uid) AS (
		SELECT group_uid FROM group_members WHERE principal_uid=?
		UNION
		SELECT m.group_uid FROM group_members m JOIN grp g ON m.principal_uid=g.uid
	) SELECT p.name FROM principals p JOIN grp g ON g.uid=p.uid WHERE p.kind='group' AND p.tenant_uid=?`, principalUID, tenantUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if name = strings.TrimSpace(name); name != "" {
			set[name] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func (s *Store) BlockFederatedUser(ctx context.Context, tenantUID, subject, email string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO directory_blocks(tenant_uid,subject,email,blocked_at) VALUES (?,?,?,?)
		ON CONFLICT(tenant_uid,subject) DO UPDATE SET email=excluded.email, blocked_at=excluded.blocked_at`,
		tenantUID, subject, strings.ToLower(strings.TrimSpace(email)), ts(nowUTC()))
	return err
}

func (s *Store) IsUserBlocked(ctx context.Context, tenantUID, subject, email string) (bool, error) {
	if strings.TrimSpace(subject) == "" && strings.TrimSpace(email) == "" {
		return false, nil
	}
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM directory_blocks WHERE tenant_uid=? AND (subject=? OR lower(email)=?)`,
		tenantUID, subject, strings.ToLower(strings.TrimSpace(email))).Scan(&count)
	return count > 0, err
}

func (s *Store) UnblockUserByEmail(ctx context.Context, tenantUID, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM directory_blocks WHERE tenant_uid=? AND lower(email)=?`, tenantUID, email)
	return err
}

func (s *Store) backfillLocalUserGroups(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT uid, tenant_uid, groups FROM principals WHERE kind='user' AND secret_hash <> '' AND groups <> '' AND groups <> '[]'`)
	if err != nil {
		return err
	}
	type legacyUser struct{ uid, tenantUID, groups string }
	users := []legacyUser{}
	for rows.Next() {
		var u legacyUser
		if err := rows.Scan(&u.uid, &u.tenantUID, &u.groups); err != nil {
			_ = rows.Close()
			return err
		}
		users = append(users, u)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, u := range users {
		var names []string
		if err := json.Unmarshal([]byte(u.groups), &names); err != nil {
			continue
		}
		for _, raw := range names {
			name := strings.TrimSpace(raw)
			if !domain.ValidGroupName(name) {
				continue
			}
			group, err := s.GetGroupByName(ctx, u.tenantUID, name)
			if errors.Is(err, ErrNotFound) {
				group, err = s.CreateGroup(ctx, u.tenantUID, name)
			}
			if err != nil {
				return err
			}
			if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO group_members(group_uid,principal_uid,created_at) VALUES (?,?,?)`, group.UID, u.uid, ts(nowUTC())); err != nil {
				return err
			}
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE principals SET groups='[]', updated_at=? WHERE uid=?`, ts(nowUTC()), u.uid); err != nil {
			return err
		}
	}
	return nil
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

func (s *Store) CreateGroup(ctx context.Context, tenantUID, name string) (domain.Principal, error) {
	uid, err := domain.NewUID()
	if err != nil {
		return domain.Principal{}, err
	}
	now := ts(nowUTC())
	_, err = s.db.ExecContext(ctx, `INSERT INTO principals(uid,kind,tenant_uid,subject,email,name,groups,secret_hash,disabled,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,0,?,?)`,
		uid, "group", tenantUID, "group:"+name, "", name, "[]", "", now, now)
	if isUnique(err) {
		return domain.Principal{}, ErrConflict
	}
	if err != nil {
		return domain.Principal{}, err
	}
	return s.GetPrincipal(ctx, uid)
}

func (s *Store) ListGroups(ctx context.Context, tenantUID string) ([]domain.Principal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+principalCols+` FROM principals WHERE tenant_uid=? AND kind='group' ORDER BY name`, tenantUID)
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

func (s *Store) GetGroupByName(ctx context.Context, tenantUID, name string) (domain.Principal, error) {
	return scanPrincipal(s.db.QueryRowContext(ctx, `SELECT `+principalCols+` FROM principals WHERE tenant_uid=? AND kind='group' AND (uid=? OR name=?)`, tenantUID, name, name))
}

func (s *Store) AddGroupMember(ctx context.Context, groupUID, principalUID string) error {
	var kind string
	err := s.db.QueryRowContext(ctx, `SELECT kind FROM principals WHERE uid=?`, groupUID).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if kind != "group" {
		return errors.New("le principal cible n'est pas un groupe")
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM principals WHERE uid=?`, principalUID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}
	var descendant int
	if err := s.db.QueryRowContext(ctx, `WITH RECURSIVE d(uid) AS (
		SELECT ?
		UNION
		SELECT m.principal_uid FROM group_members m JOIN d ON m.group_uid=d.uid
	) SELECT COUNT(1) FROM d WHERE uid=?`, principalUID, groupUID).Scan(&descendant); err != nil {
		return err
	}
	if descendant > 0 {
		return ErrCycle
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO group_members(group_uid,principal_uid,created_at) VALUES (?,?,?)`, groupUID, principalUID, ts(nowUTC()))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) RemoveGroupMember(ctx context.Context, groupUID, principalUID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM group_members WHERE group_uid=? AND principal_uid=?`, groupUID, principalUID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListGroupMembers(ctx context.Context, groupUID string) ([]domain.Principal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.uid,p.kind,p.tenant_uid,p.subject,p.email,p.name,p.groups,p.secret_hash,p.security_stamp,p.disabled,p.created_at,p.updated_at FROM principals p JOIN group_members m ON m.principal_uid=p.uid WHERE m.group_uid=? ORDER BY p.name`, groupUID)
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

func (s *Store) ListGroupsForPrincipal(ctx context.Context, principalUID string) ([]domain.Principal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.uid,p.kind,p.tenant_uid,p.subject,p.email,p.name,p.groups,p.secret_hash,p.security_stamp,p.disabled,p.created_at,p.updated_at FROM principals p JOIN group_members m ON m.group_uid=p.uid WHERE m.principal_uid=? ORDER BY p.name`, principalUID)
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

func (s *Store) CreateRoleDefinition(ctx context.Context, def domain.RoleDefinition) error {
	raw, _ := json.Marshal(def.Permissions)
	now := ts(nowUTC())
	_, err := s.db.ExecContext(ctx, `INSERT INTO role_definitions(name,permissions,created_at,updated_at) VALUES (?,?,?,?)`, def.Name, string(raw), now, now)
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) ListRoleDefinitions(ctx context.Context) ([]domain.RoleDefinition, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name,permissions FROM role_definitions ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.RoleDefinition{}
	for rows.Next() {
		var d domain.RoleDefinition
		var raw string
		if err := rows.Scan(&d.Name, &raw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &d.Permissions)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) GetRoleDefinition(ctx context.Context, name string) (domain.RoleDefinition, error) {
	var d domain.RoleDefinition
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT name,permissions FROM role_definitions WHERE name=?`, name).Scan(&d.Name, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RoleDefinition{}, ErrNotFound
	}
	if err != nil {
		return domain.RoleDefinition{}, err
	}
	_ = json.Unmarshal([]byte(raw), &d.Permissions)
	return d, nil
}

func (s *Store) DeleteRoleDefinition(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM role_definitions WHERE name=?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) FindLocalUserByIdentifier(ctx context.Context, tenantUID, identifier string) (domain.Principal, error) {
	ref := strings.TrimSpace(strings.ToLower(identifier))
	if ref == "" {
		return domain.Principal{}, ErrNotFound
	}
	return scanPrincipal(s.db.QueryRowContext(ctx,
		`SELECT `+principalCols+` FROM principals WHERE tenant_uid=? AND kind='user' AND disabled=0 AND (lower(email)=? OR lower(subject)=? OR lower(name)=?) ORDER BY created_at LIMIT 1`,
		tenantUID, ref, ref, ref))
}

func (s *Store) ListManagedIdentities(ctx context.Context, tenantUID string) ([]domain.ManagedIdentity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT principal_uid,tenant_uid,resource_uid,client_id,created_at FROM managed_identities WHERE tenant_uid=? ORDER BY created_at`, tenantUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ManagedIdentity{}
	for rows.Next() {
		var mi domain.ManagedIdentity
		var created string
		if err := rows.Scan(&mi.PrincipalUID, &mi.TenantUID, &mi.ResourceUID, &mi.ClientID, &created); err != nil {
			return nil, err
		}
		mi.Type = "SystemAssigned"
		mi.CreatedAt = parseTS(created)
		out = append(out, mi)
	}
	return out, rows.Err()
}
