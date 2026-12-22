package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func scanOAuthClient(row rowScanner) (domain.OAuthClient, error) {
	var c domain.OAuthClient
	var public, trusted int
	var uris, scopes, created, updated string
	if err := row.Scan(&c.TenantUID, &c.ClientID, &c.Name, &public, &c.SecretHash, &uris, &scopes, &trusted, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.OAuthClient{}, ErrNotFound
		}
		return domain.OAuthClient{}, err
	}
	c.Public = public != 0
	c.Trusted = trusted != 0
	_ = json.Unmarshal([]byte(uris), &c.RedirectURIs)
	_ = json.Unmarshal([]byte(scopes), &c.Scopes)
	c.CreatedAt = parseTS(created)
	c.UpdatedAt = parseTS(updated)
	return c, nil
}

const oauthClientCols = `tenant_uid,client_id,name,public,secret_hash,redirect_uris,scopes,trusted,created_at,updated_at`

func (s *Store) EnsurePortalClient(ctx context.Context, tenantUID string) (domain.OAuthClient, error) {
	if c, err := s.GetOAuthClient(ctx, tenantUID, "minicloud-portal"); err == nil {
		return c, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.OAuthClient{}, err
	}
	now := nowUTC()
	c := domain.OAuthClient{
		TenantUID: tenantUID, ClientID: "minicloud-portal", Name: "MiniCloud Portal", Public: true, Trusted: true,
		RedirectURIs: []string{"/auth/callback"},
		Scopes:       []string{"openid", "profile", "email", "groups", "offline_access", "api://minicloud/all", "api://minicloud/.default"},
		CreatedAt:    now, UpdatedAt: now,
	}
	uris, _ := json.Marshal(c.RedirectURIs)
	scopes, _ := json.Marshal(c.Scopes)
	_, err := s.db.ExecContext(ctx, `INSERT INTO oauth_clients(tenant_uid,client_id,name,public,secret_hash,redirect_uris,scopes,trusted,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		c.TenantUID, c.ClientID, c.Name, boolInt(c.Public), c.SecretHash, string(uris), string(scopes), boolInt(c.Trusted), ts(now), ts(now))
	if isUnique(err) {
		return s.GetOAuthClient(ctx, tenantUID, "minicloud-portal")
	}
	if err != nil {
		return domain.OAuthClient{}, err
	}
	c.SecretHash = ""
	return c, nil
}

func (s *Store) EnsureCLIClient(ctx context.Context, tenantUID string) (domain.OAuthClient, error) {
	if c, err := s.GetOAuthClient(ctx, tenantUID, "minicloud-cli"); err == nil {
		return c, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.OAuthClient{}, err
	}
	now := nowUTC()
	c := domain.OAuthClient{
		TenantUID: tenantUID, ClientID: "minicloud-cli", Name: "MiniCloud CLI", Public: true, Trusted: true,
		RedirectURIs: []string{"http://127.0.0.1:53682/callback"},
		Scopes:       []string{"openid", "profile", "email", "groups", "offline_access", "api://minicloud/all", "api://minicloud/.default"},
		CreatedAt:    now, UpdatedAt: now,
	}
	uris, _ := json.Marshal(c.RedirectURIs)
	scopes, _ := json.Marshal(c.Scopes)
	_, err := s.db.ExecContext(ctx, `INSERT INTO oauth_clients(tenant_uid,client_id,name,public,secret_hash,redirect_uris,scopes,trusted,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		c.TenantUID, c.ClientID, c.Name, boolInt(c.Public), c.SecretHash, string(uris), string(scopes), boolInt(c.Trusted), ts(now), ts(now))
	if isUnique(err) {
		return s.GetOAuthClient(ctx, tenantUID, "minicloud-cli")
	}
	if err != nil {
		return domain.OAuthClient{}, err
	}
	c.SecretHash = ""
	return c, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *Store) CreateOAuthClient(ctx context.Context, c domain.OAuthClient) error {
	now := nowUTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = now
	}
	uris, _ := json.Marshal(c.RedirectURIs)
	scopes, _ := json.Marshal(c.Scopes)
	_, err := s.db.ExecContext(ctx, `INSERT INTO oauth_clients(tenant_uid,client_id,name,public,secret_hash,redirect_uris,scopes,trusted,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		c.TenantUID, c.ClientID, c.Name, boolInt(c.Public), c.SecretHash, string(uris), string(scopes), boolInt(c.Trusted), ts(c.CreatedAt), ts(c.UpdatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) GetOAuthClient(ctx context.Context, tenantUID, clientID string) (domain.OAuthClient, error) {
	return scanOAuthClient(s.db.QueryRowContext(ctx, `SELECT `+oauthClientCols+` FROM oauth_clients WHERE tenant_uid=? AND client_id=?`, tenantUID, clientID))
}

func (s *Store) ListOAuthClients(ctx context.Context, tenantUID string) ([]domain.OAuthClient, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+oauthClientCols+` FROM oauth_clients WHERE tenant_uid=? ORDER BY name`, tenantUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.OAuthClient{}
	for rows.Next() {
		c, err := scanOAuthClient(rows)
		if err != nil {
			return nil, err
		}
		c.SecretHash = ""
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) DeleteOAuthClient(ctx context.Context, tenantUID, clientID string) error {
	if clientID == "minicloud-portal" || clientID == "minicloud-cli" {
		return ErrConflict
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM oauth_clients WHERE tenant_uid=? AND client_id=?`, tenantUID, clientID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM oauth_consents WHERE tenant_uid=? AND client_id=?`, tenantUID, clientID)
	_, _ = s.db.ExecContext(ctx, `DELETE FROM oauth_refresh_tokens WHERE tenant_uid=? AND client_id=?`, tenantUID, clientID)
	return nil
}

func (s *Store) UpdateOAuthClientSecret(ctx context.Context, tenantUID, clientID, hash string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE oauth_clients SET secret_hash=?, updated_at=? WHERE tenant_uid=? AND client_id=?`, hash, ts(nowUTC()), tenantUID, clientID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetOAuthConsent(ctx context.Context, tenantUID, principalUID, clientID string) ([]string, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT scopes FROM oauth_consents WHERE tenant_uid=? AND principal_uid=? AND client_id=?`, tenantUID, principalUID, clientID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var scopes []string
	_ = json.Unmarshal([]byte(raw), &scopes)
	return scopes, nil
}

func (s *Store) SaveOAuthConsent(ctx context.Context, tenantUID, principalUID, clientID string, scopes []string) error {
	raw, _ := json.Marshal(scopes)
	now := ts(nowUTC())
	_, err := s.db.ExecContext(ctx, `INSERT INTO oauth_consents(tenant_uid,principal_uid,client_id,scopes,created_at,updated_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT(tenant_uid,principal_uid,client_id) DO UPDATE SET scopes=excluded.scopes, updated_at=excluded.updated_at`,
		tenantUID, principalUID, clientID, string(raw), now, now)
	return err
}

func (s *Store) CreateOAuthRefreshToken(ctx context.Context, token domain.OAuthRefreshToken) error {
	raw, _ := json.Marshal(token.Scopes)
	now := nowUTC()
	if token.CreatedAt.IsZero() {
		token.CreatedAt = now
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO oauth_refresh_tokens(token_hash,tenant_uid,principal_uid,client_id,scopes,expires_at,revoked_at,created_at) VALUES (?,?,?,?,?,?,'',?)`,
		token.TokenHash, token.TenantUID, token.PrincipalUID, token.ClientID, string(raw), ts(token.ExpiresAt), ts(token.CreatedAt))
	return err
}

func (s *Store) GetOAuthRefreshToken(ctx context.Context, tokenHash string) (domain.OAuthRefreshToken, error) {
	var t domain.OAuthRefreshToken
	var scopes, expires, revoked, created string
	err := s.db.QueryRowContext(ctx, `SELECT token_hash,tenant_uid,principal_uid,client_id,scopes,expires_at,revoked_at,created_at FROM oauth_refresh_tokens WHERE token_hash=?`, tokenHash).
		Scan(&t.TokenHash, &t.TenantUID, &t.PrincipalUID, &t.ClientID, &scopes, &expires, &revoked, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.OAuthRefreshToken{}, ErrNotFound
	}
	if err != nil {
		return domain.OAuthRefreshToken{}, err
	}
	_ = json.Unmarshal([]byte(scopes), &t.Scopes)
	t.ExpiresAt = parseTS(expires)
	t.CreatedAt = parseTS(created)
	if revoked != "" {
		v := parseTS(revoked)
		t.RevokedAt = &v
	}
	return t, nil
}

func (s *Store) RevokeOAuthRefreshToken(ctx context.Context, tokenHash string) error {
	now := ts(nowUTC())
	_, err := s.db.ExecContext(ctx, `UPDATE oauth_refresh_tokens SET revoked_at=CASE WHEN revoked_at='' THEN ? ELSE revoked_at END WHERE token_hash=?`, now, tokenHash)
	return err
}

func (s *Store) RevokeAllRefreshTokensForClient(ctx context.Context, tenantUID, principalUID, clientID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE oauth_refresh_tokens SET revoked_at=? WHERE tenant_uid=? AND principal_uid=? AND client_id=? AND revoked_at=''`, ts(nowUTC()), tenantUID, principalUID, clientID)
	return err
}

func hasAllScopes(granted, requested []string) bool {
	set := map[string]bool{}
	for _, s := range granted {
		set[strings.TrimSpace(s)] = true
	}
	for _, req := range requested {
		if !set[strings.TrimSpace(req)] {
			return false
		}
	}
	return true
}

var _ = time.Second

func (s *Store) CreateAppRole(ctx context.Context, tenantUID, clientID, role, description string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO oauth_app_roles(tenant_uid,client_id,role,description,created_at) VALUES (?,?,?,?,?)`,
		tenantUID, clientID, role, description, ts(nowUTC()))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) ListAppRoles(ctx context.Context, tenantUID, clientID string) ([]domain.AppRole, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT role,description FROM oauth_app_roles WHERE tenant_uid=? AND client_id=? ORDER BY role`, tenantUID, clientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AppRole{}
	for rows.Next() {
		var r domain.AppRole
		if err := rows.Scan(&r.Role, &r.Description); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DeleteAppRole(ctx context.Context, tenantUID, clientID, role string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM oauth_app_roles WHERE tenant_uid=? AND client_id=? AND role=?`, tenantUID, clientID, role)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateAppRoleMapping(ctx context.Context, tenantUID, clientID, group, role string) error {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM oauth_app_roles WHERE tenant_uid=? AND client_id=? AND role=?`, tenantUID, clientID, role).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO oauth_app_role_mappings(tenant_uid,client_id,group_name,role,created_at) VALUES (?,?,?,?,?)`,
		tenantUID, clientID, group, role, ts(nowUTC()))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) ListAppRoleMappings(ctx context.Context, tenantUID, clientID string) ([]domain.AppRoleMapping, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT group_name,role FROM oauth_app_role_mappings WHERE tenant_uid=? AND client_id=? ORDER BY group_name,role`, tenantUID, clientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AppRoleMapping{}
	for rows.Next() {
		var m domain.AppRoleMapping
		if err := rows.Scan(&m.Group, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) DeleteAppRoleMapping(ctx context.Context, tenantUID, clientID, group, role string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM oauth_app_role_mappings WHERE tenant_uid=? AND client_id=? AND group_name=? AND role=?`, tenantUID, clientID, group, role)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AppRolesForGroups(ctx context.Context, tenantUID, clientID string, groups []string) ([]string, error) {
	if len(groups) == 0 {
		return []string{}, nil
	}
	groupSet := map[string]bool{}
	placeholders := make([]string, 0, len(groups))
	args := []any{tenantUID, clientID}
	for _, raw := range groups {
		g := strings.TrimSpace(raw)
		if g == "" || groupSet[g] {
			continue
		}
		groupSet[g] = true
		placeholders = append(placeholders, "?")
		args = append(args, g)
	}
	if len(placeholders) == 0 {
		return []string{}, nil
	}
	query := `SELECT DISTINCT role FROM oauth_app_role_mappings WHERE tenant_uid=? AND client_id=? AND group_name IN (` + strings.Join(placeholders, ",") + `) ORDER BY role`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			return nil, err
		}
		out = append(out, role)
	}
	return out, rows.Err()
}
