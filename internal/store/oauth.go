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
	"github.com/philipota/minicloud/internal/store/ent/principal"
)

func oauthClientFromEnt(e *ent.OAuthClient) domain.OAuthClient {
	return domain.OAuthClient{
		TenantUID: e.TenantUID, ClientID: e.ClientID, Name: e.Name, Public: e.Public,
		ServicePrincipalID: e.PrincipalUID,
		SecretHash:         e.SecretHash, ClientCertificate: e.ClientCertificate, RedirectURIs: e.RedirectUris, Scopes: e.Scopes,
		Trusted: e.Trusted, RequiredPermission: e.RequiredPermission, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func oauthRefreshFromEnt(e *ent.OAuthRefreshToken) domain.OAuthRefreshToken {
	return domain.OAuthRefreshToken{
		TokenHash: e.TokenHash, TenantUID: e.TenantUID, PrincipalUID: e.PrincipalUID,
		ClientID: e.ClientID, Scopes: e.Scopes, ExpiresAt: e.ExpiresAt,
		RevokedAt: e.RevokedAt, CreatedAt: e.CreatedAt,
	}
}

const GitManagedClientID = "minicloud-git"
const MeetManagedClientID = "minicloud-meet"
const DriveManagedClientID = "minicloud-drive"
const ChatManagedClientID = "minicloud-chat"
const BrokerManagedClientID = "minicloud-broker"

// EnsureGitClient returns the managed confidential OIDC application used by
// the shared MiniCloud Git SaaS bridge. Default application roles are seeded
// without overwriting existing roles or mappings.
func (s *Store) EnsureGitClient(ctx context.Context, tenantUID string) (domain.OAuthClient, error) {
	if c, err := s.GetOAuthClient(ctx, tenantUID, GitManagedClientID); err == nil {
		if err := s.seedGitAppRoles(ctx, tenantUID); err != nil {
			return domain.OAuthClient{}, err
		}
		c.SecretHash = ""
		return c, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.OAuthClient{}, err
	}
	now := nowUTC()
	principalUID, err := s.createLinkedServicePrincipal(ctx, tenantUID, GitManagedClientID)
	if err != nil {
		if !errors.Is(err, ErrConflict) {
			return domain.OAuthClient{}, err
		}
		principalUID, err = s.EnsureOAuthClientServicePrincipal(ctx, tenantUID, GitManagedClientID)
		if err != nil {
			return domain.OAuthClient{}, err
		}
	}
	if _, err := s.client.OAuthClient.Create().
		SetTenantUID(tenantUID).SetClientID(GitManagedClientID).SetName("MiniCloud Git").
		SetPublic(false).SetPrincipalUID(principalUID).SetSecretHash("").SetClientCertificate("").
		SetRedirectUris([]string{}).SetScopes([]string{"openid", "profile", "email", "groups"}).
		SetTrusted(true).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		if !entIsConstraint(err) {
			return domain.OAuthClient{}, err
		}
	}
	if err := s.seedGitAppRoles(ctx, tenantUID); err != nil {
		return domain.OAuthClient{}, err
	}
	created, err := s.GetOAuthClient(ctx, tenantUID, GitManagedClientID)
	if err != nil {
		return domain.OAuthClient{}, err
	}
	created.SecretHash = ""
	return created, nil
}

func (s *Store) seedGitAppRoles(ctx context.Context, tenantUID string) error {
	for _, role := range []domain.AppRole{
		{Role: "read", Description: "Lecture des dépôts MiniCloud Git"},
		{Role: "write", Description: "Écriture des dépôts MiniCloud Git"},
		{Role: "admin", Description: "Administration Git du tenant"},
	} {
		if err := s.CreateAppRole(ctx, tenantUID, GitManagedClientID, role.Role, role.Description); err != nil && !errors.Is(err, ErrConflict) {
			return err
		}
	}
	return nil
}

// EnsureDriveClient returns the managed confidential OIDC application used by
// the shared MiniCloud Drive (Sync-in) SaaS bridge. Default application roles
// are seeded without overwriting existing roles or mappings.
func (s *Store) EnsureDriveClient(ctx context.Context, tenantUID string) (domain.OAuthClient, error) {
	if c, err := s.GetOAuthClient(ctx, tenantUID, DriveManagedClientID); err == nil {
		if err := s.seedDriveAppRoles(ctx, tenantUID); err != nil {
			return domain.OAuthClient{}, err
		}
		c.SecretHash = ""
		return c, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.OAuthClient{}, err
	}
	now := nowUTC()
	principalUID, err := s.createLinkedServicePrincipal(ctx, tenantUID, DriveManagedClientID)
	if err != nil {
		if !errors.Is(err, ErrConflict) {
			return domain.OAuthClient{}, err
		}
		principalUID, err = s.EnsureOAuthClientServicePrincipal(ctx, tenantUID, DriveManagedClientID)
		if err != nil {
			return domain.OAuthClient{}, err
		}
	}
	if _, err := s.client.OAuthClient.Create().
		SetTenantUID(tenantUID).SetClientID(DriveManagedClientID).SetName("MiniCloud Drive").
		SetPublic(false).SetPrincipalUID(principalUID).SetSecretHash("").SetClientCertificate("").
		SetRedirectUris([]string{}).SetScopes([]string{"openid", "profile", "email", "groups"}).
		SetTrusted(true).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		if !entIsConstraint(err) {
			return domain.OAuthClient{}, err
		}
	}
	if err := s.seedDriveAppRoles(ctx, tenantUID); err != nil {
		return domain.OAuthClient{}, err
	}
	created, err := s.GetOAuthClient(ctx, tenantUID, DriveManagedClientID)
	if err != nil {
		return domain.OAuthClient{}, err
	}
	created.SecretHash = ""
	return created, nil
}

func (s *Store) seedDriveAppRoles(ctx context.Context, tenantUID string) error {
	for _, role := range []domain.AppRole{
		{Role: "read", Description: "Lecture des fichiers MiniCloud Drive"},
		{Role: "write", Description: "Écriture des fichiers MiniCloud Drive"},
		{Role: "admin", Description: "Administration Drive du tenant"},
	} {
		if err := s.CreateAppRole(ctx, tenantUID, DriveManagedClientID, role.Role, role.Description); err != nil && !errors.Is(err, ErrConflict) {
			return err
		}
	}
	return nil
}

// EnsureMeetClient returns the managed public OIDC application used by the
// MiniCloud Meet SSO adapter (authorization code + PKCE).
func (s *Store) EnsureMeetClient(ctx context.Context, tenantUID, redirectURI string) (domain.OAuthClient, error) {
	redirectURI = strings.TrimSpace(redirectURI)
	if c, err := s.GetOAuthClient(ctx, tenantUID, MeetManagedClientID); err == nil {
		needsUpdate := !c.Public || !c.Trusted
		if redirectURI != "" && (len(c.RedirectURIs) != 1 || strings.TrimSpace(c.RedirectURIs[0]) != redirectURI) {
			c.RedirectURIs = []string{redirectURI}
			needsUpdate = true
		}
		if needsUpdate {
			c.Public = true
			c.Trusted = true
			c.SecretHash = ""
			c.Scopes = []string{"openid", "profile", "email", "groups"}
			if err := s.UpdateOAuthClient(ctx, tenantUID, MeetManagedClientID, c); err != nil {
				return domain.OAuthClient{}, err
			}
		}
		c.SecretHash = ""
		return c, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.OAuthClient{}, err
	}
	redirects := []string{}
	if redirectURI != "" {
		redirects = []string{redirectURI}
	}
	now := nowUTC()
	if _, err := s.client.OAuthClient.Create().
		SetTenantUID(tenantUID).SetClientID(MeetManagedClientID).SetName("MiniCloud Meet").
		SetPublic(true).SetPrincipalUID("").SetSecretHash("").SetClientCertificate("").
		SetRedirectUris(redirects).SetScopes([]string{"openid", "profile", "email", "groups"}).
		SetTrusted(true).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		if entIsConstraint(err) {
			return s.EnsureMeetClient(ctx, tenantUID, redirectURI)
		}
		return domain.OAuthClient{}, err
	}
	created, err := s.GetOAuthClient(ctx, tenantUID, MeetManagedClientID)
	if err != nil {
		return domain.OAuthClient{}, err
	}
	created.SecretHash = ""
	return created, nil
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
		SetPrincipalUID(c.ServicePrincipalID).SetSecretHash(c.SecretHash).SetClientCertificate(c.ClientCertificate).SetRedirectUris(c.RedirectURIs).SetScopes(c.Scopes).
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

// ensureInternalRoleClient creates (idempotently) an internal OAuth client row
// used to store application roles and group mappings for non-OIDC shared
// services (Chat and Message Broker). It is not a public login application.
func (s *Store) ensureInternalRoleClient(ctx context.Context, tenantUID, clientID, name string) (domain.OAuthClient, error) {
	if c, err := s.GetOAuthClient(ctx, tenantUID, clientID); err == nil {
		c.SecretHash = ""
		return c, nil
	} else if !errors.Is(err, ErrNotFound) {
		return domain.OAuthClient{}, err
	}
	now := nowUTC()
	_, err := s.client.OAuthClient.Create().
		SetTenantUID(tenantUID).SetClientID(clientID).SetName(name).
		SetPublic(true).SetPrincipalUID("").SetSecretHash("").SetClientCertificate("").
		SetRedirectUris([]string{}).SetScopes([]string{"openid", "profile", "email", "groups"}).
		SetTrusted(true).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if entIsConstraint(err) {
		c, getErr := s.GetOAuthClient(ctx, tenantUID, clientID)
		if getErr != nil {
			return domain.OAuthClient{}, getErr
		}
		c.SecretHash = ""
		return c, nil
	}
	if err != nil {
		return domain.OAuthClient{}, err
	}
	c, err := s.GetOAuthClient(ctx, tenantUID, clientID)
	if err != nil {
		return domain.OAuthClient{}, err
	}
	c.SecretHash = ""
	return c, nil
}

// EnsureChatClient returns the managed application used to store Chat
// application roles (user/admin) mapped from directory groups.
func (s *Store) EnsureChatClient(ctx context.Context, tenantUID string) (domain.OAuthClient, error) {
	return s.ensureInternalRoleClient(ctx, tenantUID, ChatManagedClientID, "MiniCloud Chat")
}

// EnsureBrokerClient returns the managed application used to store Message
// Broker application roles (user/admin) mapped from directory groups.
func (s *Store) EnsureBrokerClient(ctx context.Context, tenantUID string) (domain.OAuthClient, error) {
	return s.ensureInternalRoleClient(ctx, tenantUID, BrokerManagedClientID, "MiniCloud Message Broker")
}

// EnsureDBStudioClient returns the managed confidential OIDC client used by
// the external LibreDB Studio. The client defaults to the "user" role for any
// active tenant user; group mappings can add "admin".
func (s *Store) EnsureDBStudioClient(ctx context.Context, tenantUID, secretHash, redirectURI string) (domain.OAuthClient, error) {
	const clientID = "minicloud-dbstudio"
	for {
		if err := ctx.Err(); err != nil {
			return domain.OAuthClient{}, err
		}
		c, err := s.GetOAuthClient(ctx, tenantUID, clientID)
		if err == nil {
			return s.ensureExistingDBStudioClient(ctx, c, secretHash, redirectURI)
		}
		if !errors.Is(err, ErrNotFound) {
			return domain.OAuthClient{}, err
		}
		if err := s.createDBStudioClient(ctx, tenantUID, secretHash, redirectURI); err == nil {
			created, getErr := s.GetOAuthClient(ctx, tenantUID, clientID)
			if getErr != nil {
				return domain.OAuthClient{}, getErr
			}
			created.SecretHash = ""
			return created, nil
		} else if !errors.Is(err, ErrConflict) {
			return domain.OAuthClient{}, err
		}
	}
}

func (s *Store) ensureExistingDBStudioClient(ctx context.Context, c domain.OAuthClient, secretHash, redirectURI string) (domain.OAuthClient, error) {
	if !c.Public && strings.TrimSpace(c.ServicePrincipalID) == "" {
		principalUID, err := s.EnsureOAuthClientServicePrincipal(ctx, c.TenantUID, c.ClientID)
		if err != nil {
			return domain.OAuthClient{}, err
		}
		c.ServicePrincipalID = principalUID
	}
	needsUpdate := false
	if !c.Trusted {
		c.Trusted = true
		needsUpdate = true
	}
	if target := strings.TrimSpace(redirectURI); target != "" && (len(c.RedirectURIs) != 1 || strings.TrimSpace(c.RedirectURIs[0]) != target) {
		c.RedirectURIs = []string{target}
		needsUpdate = true
	}
	if needsUpdate {
		if err := s.UpdateOAuthClient(ctx, c.TenantUID, c.ClientID, c); err != nil {
			return domain.OAuthClient{}, err
		}
	}
	if strings.TrimSpace(secretHash) != "" && c.SecretHash == "" {
		if err := s.UpdateOAuthClientSecret(ctx, c.TenantUID, c.ClientID, secretHash); err != nil {
			return domain.OAuthClient{}, err
		}
		c.SecretHash = secretHash
	}
	c.SecretHash = ""
	return c, nil
}

func (s *Store) createDBStudioClient(ctx context.Context, tenantUID, secretHash, redirectURI string) error {
	const clientID = "minicloud-dbstudio"
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	exists, err := tx.OAuthClient.Query().
		Where(oauthclient.TenantUIDEQ(tenantUID), oauthclient.ClientIDEQ(clientID)).
		Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return ErrConflict
	}
	now := nowUTC()
	principalUID, err := domain.NewUID()
	if err != nil {
		return err
	}
	if _, err := tx.Principal.Create().
		SetUID(principalUID).SetKind("service_principal").SetTenantUID(tenantUID).
		SetSubject("app:" + clientID).SetEmail("").SetName("app:" + clientID).
		SetGroups([]string{}).SetSecretHash("").SetSecurityStamp("").SetDisabled(false).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	redirectURIs := []string{}
	if target := strings.TrimSpace(redirectURI); target != "" {
		redirectURIs = []string{target}
	}
	if _, err := tx.OAuthClient.Create().
		SetTenantUID(tenantUID).SetClientID(clientID).SetName("MiniCloud Database Studio").
		SetPublic(false).SetPrincipalUID(principalUID).SetSecretHash(secretHash).SetClientCertificate("").
		SetRedirectUris(redirectURIs).SetScopes([]string{"openid", "profile", "email"}).SetTrusted(true).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		return mapConstraint(err)
	}
	return tx.Commit()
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
		SetPrincipalUID(c.ServicePrincipalID).SetSecretHash(c.SecretHash).SetClientCertificate(c.ClientCertificate).SetRedirectUris(c.RedirectURIs).SetScopes(c.Scopes).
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

func (s *Store) createLinkedServicePrincipal(ctx context.Context, tenantUID, clientID string) (string, error) {
	uid, err := domain.NewUID()
	if err != nil {
		return "", err
	}
	if err := s.CreateServicePrincipal(ctx, domain.Principal{
		UID: uid, Kind: "service_principal", TenantUID: tenantUID,
		Subject: "app:" + clientID, Name: "app:" + clientID,
	}); err != nil {
		return "", err
	}
	return uid, nil
}

func (s *Store) CreateOAuthClient(ctx context.Context, c domain.OAuthClient) error {
	now := nowUTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = now
	}
	principalUID := ""
	if !c.Public {
		principalUID = c.ServicePrincipalID
		if principalUID == "" {
			var err error
			principalUID, err = s.createLinkedServicePrincipal(ctx, c.TenantUID, c.ClientID)
			if err != nil {
				return mapConstraint(err)
			}
		}
	}
	_, err := s.client.OAuthClient.Create().
		SetTenantUID(c.TenantUID).SetClientID(c.ClientID).SetName(c.Name).SetPublic(c.Public).SetPrincipalUID(principalUID).
		SetSecretHash(c.SecretHash).SetClientCertificate(c.ClientCertificate).SetRedirectUris(c.RedirectURIs).SetScopes(c.Scopes).
		SetTrusted(c.Trusted).SetRequiredPermission(c.RequiredPermission).SetCreatedAt(c.CreatedAt).SetUpdatedAt(c.UpdatedAt).Save(ctx)
	if err != nil && principalUID != "" {
		_ = s.DeletePrincipal(ctx, principalUID)
	}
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
	rows, err := s.client.OAuthClient.Query().Where(oauthclient.TenantUIDEQ(tenantUID)).Order(oauthclient.ByName(), oauthclient.ByClientID()).All(ctx)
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
	if clientID == "minicloud-portal" || clientID == "minicloud-cli" || clientID == "minicloud-dbstudio" || clientID == "minicloud-git" || clientID == "minicloud-drive" || clientID == MeetManagedClientID || clientID == ChatManagedClientID || clientID == BrokerManagedClientID {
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
	principalUID := client.PrincipalUID
	if err := tx.OAuthClient.DeleteOneID(client.ID).Exec(ctx); err != nil {
		return mapNotFound(err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if principalUID != "" {
		if err := s.DeletePrincipal(ctx, principalUID); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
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

// SetManagedClientSecret stores the secret hash for a managed OIDC application,
// updating it only when it differs. It keeps the identity OAuth client's secret
// in sync with the KeyVault-projected value consumed by the external service.
func (s *Store) SetManagedClientSecret(ctx context.Context, tenantUID, clientID, hash string) error {
	c, err := s.GetOAuthClient(ctx, tenantUID, clientID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(c.SecretHash) != "" && strings.TrimSpace(c.SecretHash) == strings.TrimSpace(hash) {
		return nil
	}
	return s.UpdateOAuthClientSecret(ctx, tenantUID, clientID, hash)
}

func (s *Store) UpdateOAuthClient(ctx context.Context, tenantUID, clientID string, c domain.OAuthClient) error {
	existing, err := s.GetOAuthClient(ctx, tenantUID, clientID)
	if err != nil {
		return err
	}
	principalUID := existing.ServicePrincipalID
	removePrincipal := ""
	if !c.Public && principalUID == "" {
		principalUID, err = s.findOrCreateLinkedServicePrincipal(ctx, tenantUID, clientID)
		if err != nil {
			return mapConstraint(err)
		}
	} else if c.Public && principalUID != "" {
		removePrincipal = principalUID
		principalUID = ""
	}
	n, err := s.client.OAuthClient.Update().Where(oauthclient.TenantUIDEQ(tenantUID), oauthclient.ClientIDEQ(clientID)).
		SetName(c.Name).SetPublic(c.Public).SetPrincipalUID(principalUID).SetSecretHash(c.SecretHash).SetClientCertificate(c.ClientCertificate).
		SetRedirectUris(c.RedirectURIs).SetScopes(c.Scopes).SetTrusted(c.Trusted).SetRequiredPermission(c.RequiredPermission).
		SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return mapConstraint(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if removePrincipal != "" {
		if err := s.DeletePrincipal(ctx, removePrincipal); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// findOrCreateLinkedServicePrincipal resolves the service principal linked to
// a confidential OAuth application, reusing a legacy unlinked principal when
// present or creating one for a public -> confidential transition.
func (s *Store) findOrCreateLinkedServicePrincipal(ctx context.Context, tenantUID, clientID string) (string, error) {
	lookup := func() (string, error) {
		existing, err := s.client.Principal.Query().Where(
			principal.TenantUIDEQ(tenantUID), principal.KindEQ("service_principal"),
			principal.Or(principal.NameEQ("app:"+clientID), principal.SubjectEQ("app:"+clientID)),
		).First(ctx)
		if err != nil {
			return "", err
		}
		return existing.UID, nil
	}
	uid, err := lookup()
	if err == nil {
		return uid, nil
	}
	if !entIsNotFound(err) {
		return "", err
	}
	uid, err = s.createLinkedServicePrincipal(ctx, tenantUID, clientID)
	if err == nil {
		return uid, nil
	}
	if errors.Is(err, ErrConflict) {
		if existingUID, lookupErr := lookup(); lookupErr == nil {
			return existingUID, nil
		}
	}
	return "", err
}

// EnsureOAuthClientServicePrincipal returns the stable service principal UID
// linked to a confidential OAuth application, creating it lazily for legacy
// rows created before the link existed.
func (s *Store) EnsureOAuthClientServicePrincipal(ctx context.Context, tenantUID, clientID string) (string, error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		client, err := s.GetOAuthClient(ctx, tenantUID, clientID)
		if err != nil {
			return "", err
		}
		if client.Public {
			return "", errors.New("application publique sans service principal")
		}
		if strings.TrimSpace(client.ServicePrincipalID) != "" {
			return client.ServicePrincipalID, nil
		}
		uid, err := s.linkOAuthClientServicePrincipal(ctx, tenantUID, clientID)
		if err == nil {
			return uid, nil
		}
		if !errors.Is(err, ErrConflict) {
			return "", err
		}
	}
}

func (s *Store) linkOAuthClientServicePrincipal(ctx context.Context, tenantUID, clientID string) (string, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	client, err := tx.OAuthClient.Query().
		Where(oauthclient.TenantUIDEQ(tenantUID), oauthclient.ClientIDEQ(clientID)).
		Only(ctx)
	if err != nil {
		return "", mapNotFound(err)
	}
	if client.Public {
		return "", errors.New("application publique sans service principal")
	}
	if strings.TrimSpace(client.PrincipalUID) != "" {
		return "", ErrConflict
	}
	now := nowUTC()
	principalUID := ""
	existing, err := tx.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("service_principal"),
		principal.Or(principal.NameEQ("app:"+clientID), principal.SubjectEQ("app:"+clientID)),
	).First(ctx)
	if err == nil {
		principalUID = existing.UID
	} else if !entIsNotFound(err) {
		return "", err
	} else {
		principalUID, err = domain.NewUID()
		if err != nil {
			return "", err
		}
		if _, err := tx.Principal.Create().
			SetUID(principalUID).SetKind("service_principal").SetTenantUID(tenantUID).
			SetSubject("app:" + clientID).SetEmail("").SetName("app:" + clientID).
			SetGroups([]string{}).SetSecretHash("").SetSecurityStamp("").SetDisabled(false).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
			return "", mapConstraint(err)
		}
	}
	n, err := tx.OAuthClient.Update().
		Where(oauthclient.TenantUIDEQ(tenantUID), oauthclient.ClientIDEQ(clientID), oauthclient.PrincipalUIDEQ("")).
		SetPrincipalUID(principalUID).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return "", mapConstraint(err)
	}
	if n == 0 {
		return "", ErrConflict
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return principalUID, nil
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

// RevokeRefreshTokensForClient revokes every refresh token issued to an OAuth
// application in a tenant. Used when the application's scopes or trust
// configuration changes so reduced permissions cannot be bypassed by an
// older refresh token.
func (s *Store) RevokeRefreshTokensForClient(ctx context.Context, tenantUID, clientID string) error {
	_, err := s.client.OAuthRefreshToken.Update().Where(
		oauthrefreshtoken.TenantUIDEQ(tenantUID), oauthrefreshtoken.ClientIDEQ(clientID),
		oauthrefreshtoken.RevokedAtIsNil(),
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
	roles := map[string]bool{}
	if clientID == "minicloud-dbstudio" && strings.TrimSpace(tenantUID) != "" {
		roles["user"] = true
	}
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
	if len(clean) > 0 {
		rows, err := s.client.OAuthAppRoleMapping.Query().Where(
			oauthapprolemapping.TenantUIDEQ(tenantUID), oauthapprolemapping.ClientIDEQ(clientID),
			oauthapprolemapping.GroupNameIn(clean...),
		).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			roles[row.Role] = true
		}
	}
	out := make([]string, 0, len(roles))
	for role := range roles {
		out = append(out, role)
	}
	sort.Strings(out)
	return out, nil
}
