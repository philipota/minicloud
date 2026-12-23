package store

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/oauthapprole"
	"github.com/philipota/minicloud/internal/store/ent/oauthapprolemapping"
	"github.com/philipota/minicloud/internal/store/ent/oauthclient"
	"github.com/philipota/minicloud/internal/store/ent/oauthconsent"
	"github.com/philipota/minicloud/internal/store/ent/oauthrefreshtoken"
)

func oauthClientFromEnt(e *ent.OAuthClient) domain.OAuthClient {
	return domain.OAuthClient{
		TenantUID: e.TenantUID, ClientID: e.ClientID, Name: e.Name, Public: e.Public,
		SecretHash: e.SecretHash, ClientCertificate: e.ClientCertificate, RedirectURIs: e.RedirectUris, Scopes: e.Scopes,
		Trusted: e.Trusted, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func oauthRefreshFromEnt(e *ent.OAuthRefreshToken) domain.OAuthRefreshToken {
	return domain.OAuthRefreshToken{
		TokenHash: e.TokenHash, TenantUID: e.TenantUID, PrincipalUID: e.PrincipalUID,
		ClientID: e.ClientID, Scopes: e.Scopes, ExpiresAt: e.ExpiresAt,
		RevokedAt: e.RevokedAt, CreatedAt: e.CreatedAt,
	}
}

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
	_, err := s.client.OAuthClient.Create().
		SetTenantUID(c.TenantUID).SetClientID(c.ClientID).SetName(c.Name).SetPublic(c.Public).
		SetSecretHash(c.SecretHash).SetClientCertificate(c.ClientCertificate).SetRedirectUris(c.RedirectURIs).SetScopes(c.Scopes).
		SetTrusted(c.Trusted).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if entIsConstraint(err) {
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
	_, err := s.client.OAuthClient.Create().
		SetTenantUID(c.TenantUID).SetClientID(c.ClientID).SetName(c.Name).SetPublic(c.Public).
		SetSecretHash(c.SecretHash).SetClientCertificate(c.ClientCertificate).SetRedirectUris(c.RedirectURIs).SetScopes(c.Scopes).
		SetTrusted(c.Trusted).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if entIsConstraint(err) {
		return s.GetOAuthClient(ctx, tenantUID, "minicloud-cli")
	}
	if err != nil {
		return domain.OAuthClient{}, err
	}
	c.SecretHash = ""
	return c, nil
}

func entIsConstraint(err error) bool {
	return ent.IsConstraintError(err)
}

func (s *Store) CreateOAuthClient(ctx context.Context, c domain.OAuthClient) error {
	now := nowUTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = now
	}
	_, err := s.client.OAuthClient.Create().
		SetTenantUID(c.TenantUID).SetClientID(c.ClientID).SetName(c.Name).SetPublic(c.Public).
		SetSecretHash(c.SecretHash).SetClientCertificate(c.ClientCertificate).SetRedirectUris(c.RedirectURIs).SetScopes(c.Scopes).
		SetTrusted(c.Trusted).SetCreatedAt(c.CreatedAt).SetUpdatedAt(c.UpdatedAt).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetOAuthClient(ctx context.Context, tenantUID, clientID string) (domain.OAuthClient, error) {
	c, err := s.client.OAuthClient.Query().Where(oauthclient.TenantUIDEQ(tenantUID), oauthclient.ClientIDEQ(clientID)).Only(ctx)
	if err != nil {
		return domain.OAuthClient{}, mapNotFound(err)
	}
	return oauthClientFromEnt(c), nil
}

func (s *Store) ListOAuthClients(ctx context.Context, tenantUID string) ([]domain.OAuthClient, error) {
	rows, err := s.client.OAuthClient.Query().Where(oauthclient.TenantUIDEQ(tenantUID)).Order(oauthclient.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.OAuthClient, 0, len(rows))
	for _, row := range rows {
		c := oauthClientFromEnt(row)
		c.SecretHash = ""
		out = append(out, c)
	}
	return out, nil
}

func (s *Store) DeleteOAuthClient(ctx context.Context, tenantUID, clientID string) error {
	if clientID == "minicloud-portal" || clientID == "minicloud-cli" {
		return ErrConflict
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	client, err := tx.OAuthClient.Query().Where(oauthclient.TenantUIDEQ(tenantUID), oauthclient.ClientIDEQ(clientID)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	if _, err := tx.OAuthAppRoleMapping.Delete().Where(
		oauthapprolemapping.TenantUIDEQ(tenantUID), oauthapprolemapping.ClientIDEQ(clientID),
	).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OAuthAppRole.Delete().Where(
		oauthapprole.TenantUIDEQ(tenantUID), oauthapprole.ClientIDEQ(clientID),
	).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OAuthConsent.Delete().Where(
		oauthconsent.TenantUIDEQ(tenantUID), oauthconsent.ClientIDEQ(clientID),
	).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OAuthRefreshToken.Delete().Where(
		oauthrefreshtoken.TenantUIDEQ(tenantUID), oauthrefreshtoken.ClientIDEQ(clientID),
	).Exec(ctx); err != nil {
		return err
	}
	if err := tx.OAuthClient.DeleteOneID(client.ID).Exec(ctx); err != nil {
		return mapNotFound(err)
	}
	return tx.Commit()
}

func (s *Store) UpdateOAuthClientSecret(ctx context.Context, tenantUID, clientID, hash string) error {
	n, err := s.client.OAuthClient.Update().Where(oauthclient.TenantUIDEQ(tenantUID), oauthclient.ClientIDEQ(clientID)).
		SetSecretHash(hash).SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateOAuthClient(ctx context.Context, tenantUID, clientID string, c domain.OAuthClient) error {
	n, err := s.client.OAuthClient.Update().Where(oauthclient.TenantUIDEQ(tenantUID), oauthclient.ClientIDEQ(clientID)).
		SetName(c.Name).SetPublic(c.Public).SetSecretHash(c.SecretHash).SetClientCertificate(c.ClientCertificate).
		SetRedirectUris(c.RedirectURIs).SetScopes(c.Scopes).SetTrusted(c.Trusted).
		SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return mapConstraint(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetOAuthConsent(ctx context.Context, tenantUID, principalUID, clientID string) ([]string, error) {
	c, err := s.client.OAuthConsent.Query().Where(
		oauthconsent.TenantUIDEQ(tenantUID), oauthconsent.PrincipalUIDEQ(principalUID), oauthconsent.ClientIDEQ(clientID),
	).Only(ctx)
	if err != nil {
		return nil, mapNotFound(err)
	}
	return c.Scopes, nil
}

func (s *Store) SaveOAuthConsent(ctx context.Context, tenantUID, principalUID, clientID string, scopes []string) error {
	now := nowUTC()
	existing, err := s.client.OAuthConsent.Query().Where(
		oauthconsent.TenantUIDEQ(tenantUID), oauthconsent.PrincipalUIDEQ(principalUID), oauthconsent.ClientIDEQ(clientID),
	).Only(ctx)
	if err != nil && !entIsNotFound(err) {
		return err
	}
	if existing == nil {
		_, err = s.client.OAuthConsent.Create().
			SetTenantUID(tenantUID).SetPrincipalUID(principalUID).SetClientID(clientID).
			SetScopes(scopes).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		return mapConstraint(err)
	}
	_, err = existing.Update().SetScopes(scopes).SetUpdatedAt(now).Save(ctx)
	return err
}

func (s *Store) CreateOAuthRefreshToken(ctx context.Context, token domain.OAuthRefreshToken) error {
	if token.CreatedAt.IsZero() {
		token.CreatedAt = nowUTC()
	}
	create := s.client.OAuthRefreshToken.Create().
		SetTokenHash(token.TokenHash).SetTenantUID(token.TenantUID).SetPrincipalUID(token.PrincipalUID).
		SetClientID(token.ClientID).SetScopes(token.Scopes).SetExpiresAt(token.ExpiresAt).SetCreatedAt(token.CreatedAt)
	if token.RevokedAt != nil {
		create.SetRevokedAt(*token.RevokedAt)
	}
	_, err := create.Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetOAuthRefreshToken(ctx context.Context, tokenHash string) (domain.OAuthRefreshToken, error) {
	t, err := s.client.OAuthRefreshToken.Query().Where(oauthrefreshtoken.TokenHashEQ(tokenHash)).Only(ctx)
	if err != nil {
		return domain.OAuthRefreshToken{}, mapNotFound(err)
	}
	return oauthRefreshFromEnt(t), nil
}

func (s *Store) RevokeOAuthRefreshToken(ctx context.Context, tokenHash string) error {
	_, err := s.client.OAuthRefreshToken.Update().
		Where(oauthrefreshtoken.TokenHashEQ(tokenHash), oauthrefreshtoken.RevokedAtIsNil()).
		SetRevokedAt(nowUTC()).Save(ctx)
	return err
}

func (s *Store) RevokeAllRefreshTokensForClient(ctx context.Context, tenantUID, principalUID, clientID string) error {
	_, err := s.client.OAuthRefreshToken.Update().Where(
		oauthrefreshtoken.TenantUIDEQ(tenantUID), oauthrefreshtoken.PrincipalUIDEQ(principalUID),
		oauthrefreshtoken.ClientIDEQ(clientID), oauthrefreshtoken.RevokedAtIsNil(),
	).SetRevokedAt(nowUTC()).Save(ctx)
	return err
}

func (s *Store) CreateAppRole(ctx context.Context, tenantUID, clientID, role, description string) error {
	_, err := s.client.OAuthAppRole.Create().
		SetTenantUID(tenantUID).SetClientID(clientID).SetRole(role).SetDescription(description).
		SetCreatedAt(nowUTC()).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) ListAppRoles(ctx context.Context, tenantUID, clientID string) ([]domain.AppRole, error) {
	rows, err := s.client.OAuthAppRole.Query().Where(
		oauthapprole.TenantUIDEQ(tenantUID), oauthapprole.ClientIDEQ(clientID),
	).Order(oauthapprole.ByRole()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.AppRole, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.AppRole{Role: row.Role, Description: row.Description})
	}
	return out, nil
}

func (s *Store) DeleteAppRole(ctx context.Context, tenantUID, clientID, role string) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := tx.OAuthAppRole.Delete().Where(
		oauthapprole.TenantUIDEQ(tenantUID), oauthapprole.ClientIDEQ(clientID), oauthapprole.RoleEQ(role),
	).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.OAuthAppRoleMapping.Delete().Where(
		oauthapprolemapping.TenantUIDEQ(tenantUID), oauthapprolemapping.ClientIDEQ(clientID), oauthapprolemapping.RoleEQ(role),
	).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreateAppRoleMapping(ctx context.Context, tenantUID, clientID, group, role string) error {
	count, err := s.client.OAuthAppRole.Query().Where(
		oauthapprole.TenantUIDEQ(tenantUID), oauthapprole.ClientIDEQ(clientID), oauthapprole.RoleEQ(role),
	).Count(ctx)
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	_, err = s.client.OAuthAppRoleMapping.Create().
		SetTenantUID(tenantUID).SetClientID(clientID).SetGroupName(group).SetRole(role).
		SetCreatedAt(nowUTC()).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) ListAppRoleMappings(ctx context.Context, tenantUID, clientID string) ([]domain.AppRoleMapping, error) {
	rows, err := s.client.OAuthAppRoleMapping.Query().Where(
		oauthapprolemapping.TenantUIDEQ(tenantUID), oauthapprolemapping.ClientIDEQ(clientID),
	).Order(oauthapprolemapping.ByGroupName(), oauthapprolemapping.ByRole()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.AppRoleMapping, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.AppRoleMapping{Group: row.GroupName, Role: row.Role})
	}
	return out, nil
}

func (s *Store) DeleteAppRoleMapping(ctx context.Context, tenantUID, clientID, group, role string) error {
	n, err := s.client.OAuthAppRoleMapping.Delete().Where(
		oauthapprolemapping.TenantUIDEQ(tenantUID), oauthapprolemapping.ClientIDEQ(clientID),
		oauthapprolemapping.GroupNameEQ(group), oauthapprolemapping.RoleEQ(role),
	).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AppRolesForGroups(ctx context.Context, tenantUID, clientID string, groups []string) ([]string, error) {
	set := map[string]bool{}
	clean := make([]string, 0, len(groups))
	for _, raw := range groups {
		g := strings.TrimSpace(raw)
		if g == "" || set[g] {
			continue
		}
		set[g] = true
		clean = append(clean, g)
	}
	if len(clean) == 0 {
		return []string{}, nil
	}
	rows, err := s.client.OAuthAppRoleMapping.Query().Where(
		oauthapprolemapping.TenantUIDEQ(tenantUID), oauthapprolemapping.ClientIDEQ(clientID),
		oauthapprolemapping.GroupNameIn(clean...),
	).All(ctx)
	if err != nil {
		return nil, err
	}
	roles := map[string]bool{}
	for _, row := range rows {
		roles[row.Role] = true
	}
	out := make([]string, 0, len(roles))
	for role := range roles {
		out = append(out, role)
	}
	sort.Strings(out)
	return out, nil
}
