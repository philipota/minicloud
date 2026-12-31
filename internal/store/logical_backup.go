package store

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"os"
	"time"

	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/auditevent"
	"github.com/philipota/minicloud/internal/store/ent/authflow"
	"github.com/philipota/minicloud/internal/store/ent/controlkey"
	"github.com/philipota/minicloud/internal/store/ent/directoryblock"
	"github.com/philipota/minicloud/internal/store/ent/groupmember"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultcertificateversion"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultkeyversion"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultmigrationconflict"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultsecretversion"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultvault"
	"github.com/philipota/minicloud/internal/store/ent/keyvaultvaultversion"
	"github.com/philipota/minicloud/internal/store/ent/leaderlease"
	"github.com/philipota/minicloud/internal/store/ent/managedidentity"
	"github.com/philipota/minicloud/internal/store/ent/oauthapprole"
	"github.com/philipota/minicloud/internal/store/ent/oauthapprolemapping"
	"github.com/philipota/minicloud/internal/store/ent/oauthclient"
	"github.com/philipota/minicloud/internal/store/ent/oauthconsent"
	"github.com/philipota/minicloud/internal/store/ent/oauthrefreshtoken"
	"github.com/philipota/minicloud/internal/store/ent/operation"
	"github.com/philipota/minicloud/internal/store/ent/operationidempotency"
	"github.com/philipota/minicloud/internal/store/ent/passkeycredential"
	"github.com/philipota/minicloud/internal/store/ent/principal"
	"github.com/philipota/minicloud/internal/store/ent/principalmfa"
	"github.com/philipota/minicloud/internal/store/ent/project"
	"github.com/philipota/minicloud/internal/store/ent/ratelimitbucket"
	"github.com/philipota/minicloud/internal/store/ent/resource"
	"github.com/philipota/minicloud/internal/store/ent/resourcebackup"
	"github.com/philipota/minicloud/internal/store/ent/resourcegroup"
	"github.com/philipota/minicloud/internal/store/ent/resourcelock"
	"github.com/philipota/minicloud/internal/store/ent/roleassignment"
	"github.com/philipota/minicloud/internal/store/ent/roledefinition"
	"github.com/philipota/minicloud/internal/store/ent/secret"
	"github.com/philipota/minicloud/internal/store/ent/setting"
	"github.com/philipota/minicloud/internal/store/ent/setuptoken"
	"github.com/philipota/minicloud/internal/store/ent/subscription"
	"github.com/philipota/minicloud/internal/store/ent/tenant"
	"github.com/philipota/minicloud/internal/store/ent/token"
	"github.com/philipota/minicloud/internal/store/ent/transitkey"
	"github.com/philipota/minicloud/internal/store/ent/transitkeyversion"
	"github.com/philipota/minicloud/internal/store/ent/vaultset"
	"github.com/philipota/minicloud/internal/store/ent/vaultsetversion"
	"github.com/philipota/minicloud/internal/store/ent/websession"
)

// LogicalBackup est une sauvegarde portable indépendante du moteur SQL.
// Elle est utilisée pour les bases externes/managées et les snapshots de
// cycle de vie; SQLite continue d'utiliser son snapshot en ligne natif.
type LogicalBackup struct {
	Version                    int                               `json:"version"`
	CreatedAt                  time.Time                         `json:"createdAt"`
	Tenants                    []*ent.Tenant                     `json:"tenants"`
	Subscriptions              []*ent.Subscription               `json:"subscriptions"`
	Projects                   []*ent.Project                    `json:"projects"`
	ResourceGroups             []*ent.ResourceGroup              `json:"resourceGroups"`
	Resources                  []*ent.Resource                   `json:"resources"`
	ResourceBackups            []*ent.ResourceBackup             `json:"resourceBackups"`
	ResourceLocks              []*ent.ResourceLock               `json:"resourceLocks"`
	Principals                 []*ent.Principal                  `json:"principals"`
	RoleAssignments            []*ent.RoleAssignment             `json:"roleAssignments"`
	RoleDefinitions            []*ent.RoleDefinition             `json:"roleDefinitions"`
	Tokens                     []*ent.Token                      `json:"tokens"`
	PrincipalMFAs              []*ent.PrincipalMFA               `json:"principalMfas"`
	PasskeyCredentials         []*ent.PasskeyCredential          `json:"passkeyCredentials"`
	ManagedIdentities          []*ent.ManagedIdentity            `json:"managedIdentities"`
	GroupMembers               []*ent.GroupMember                `json:"groupMembers"`
	DirectoryBlocks            []*ent.DirectoryBlock             `json:"directoryBlocks"`
	OAuthClients               []*ent.OAuthClient                `json:"oauthClients"`
	OAuthConsents              []*ent.OAuthConsent               `json:"oauthConsents"`
	OAuthRefreshTokens         []*ent.OAuthRefreshToken          `json:"oauthRefreshTokens"`
	OAuthAppRoles              []*ent.OAuthAppRole               `json:"oauthAppRoles"`
	OAuthRoleMappings          []*ent.OAuthAppRoleMapping        `json:"oauthRoleMappings"`
	Settings                   []*ent.Setting                    `json:"settings"`
	Secrets                    []*ent.Secret                     `json:"secrets"`
	KeyVaultVaults             []*ent.KeyVaultVault              `json:"keyVaultVaults,omitempty"`
	KeyVaultVaultVersions      []*ent.KeyVaultVaultVersion       `json:"keyVaultVaultVersions,omitempty"`
	KeyVaultSecretVersions     []*ent.KeyVaultSecretVersion      `json:"keyVaultSecretVersions,omitempty"`
	KeyVaultKeyVersions        []*ent.KeyVaultKeyVersion         `json:"keyVaultKeyVersions,omitempty"`
	KeyVaultCertVersions       []*ent.KeyVaultCertificateVersion `json:"keyVaultCertificateVersions,omitempty"`
	KeyVaultMigrationConflicts []*ent.KeyVaultMigrationConflict  `json:"keyVaultMigrationConflicts,omitempty"`
	AuditEvents                []*ent.AuditEvent                 `json:"auditEvents"`
	Operations                 []*ent.Operation                  `json:"operations"`
	OperationIdempotencies     []*ent.OperationIdempotency       `json:"operationIdempotencies"`
	VaultSets                  []*ent.VaultSet                   `json:"vaultSets"`
	VaultVersions              []*ent.VaultSetVersion            `json:"vaultVersions"`
	TransitKeys                []*ent.TransitKey                 `json:"transitKeys"`
	TransitVersions            []*ent.TransitKeyVersion          `json:"transitVersions"`
	WebSessions                []*ent.WebSession                 `json:"webSessions"`
	AuthFlows                  []*ent.AuthFlow                   `json:"authFlows"`
	RateLimitBuckets           []*ent.RateLimitBucket            `json:"rateLimitBuckets"`
	LeaderLeases               []*ent.LeaderLease                `json:"leaderLeases"`
	SetupTokens                []*ent.SetupToken                 `json:"setupTokens"`
	ControlKeys                []*ent.ControlKey                 `json:"controlKeys"`
}

func (s *Store) ExportLogical(ctx context.Context) (*LogicalBackup, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	b := &LogicalBackup{Version: 1, CreatedAt: nowUTC()}
	if b.Tenants, err = tx.Tenant.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.Subscriptions, err = tx.Subscription.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.Projects, err = tx.Project.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.ResourceGroups, err = tx.ResourceGroup.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.Resources, err = tx.Resource.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.ResourceBackups, err = tx.ResourceBackup.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.ResourceLocks, err = tx.ResourceLock.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.Principals, err = tx.Principal.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.RoleAssignments, err = tx.RoleAssignment.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.RoleDefinitions, err = tx.RoleDefinition.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.Tokens, err = tx.Token.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.PrincipalMFAs, err = tx.PrincipalMFA.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.PasskeyCredentials, err = tx.PasskeyCredential.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.ManagedIdentities, err = tx.ManagedIdentity.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.GroupMembers, err = tx.GroupMember.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.DirectoryBlocks, err = tx.DirectoryBlock.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.OAuthClients, err = tx.OAuthClient.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.OAuthConsents, err = tx.OAuthConsent.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.OAuthRefreshTokens, err = tx.OAuthRefreshToken.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.OAuthAppRoles, err = tx.OAuthAppRole.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.OAuthRoleMappings, err = tx.OAuthAppRoleMapping.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.Settings, err = tx.Setting.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.Secrets, err = tx.Secret.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.KeyVaultVaults, err = tx.KeyVaultVault.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.KeyVaultVaultVersions, err = tx.KeyVaultVaultVersion.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.KeyVaultSecretVersions, err = tx.KeyVaultSecretVersion.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.KeyVaultKeyVersions, err = tx.KeyVaultKeyVersion.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.KeyVaultCertVersions, err = tx.KeyVaultCertificateVersion.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.KeyVaultMigrationConflicts, err = tx.KeyVaultMigrationConflict.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.AuditEvents, err = tx.AuditEvent.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.Operations, err = tx.Operation.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.OperationIdempotencies, err = tx.OperationIdempotency.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.VaultSets, err = tx.VaultSet.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.VaultVersions, err = tx.VaultSetVersion.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.TransitKeys, err = tx.TransitKey.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.TransitVersions, err = tx.TransitKeyVersion.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.WebSessions, err = tx.WebSession.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.AuthFlows, err = tx.AuthFlow.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.RateLimitBuckets, err = tx.RateLimitBucket.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.LeaderLeases, err = tx.LeaderLease.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.SetupTokens, err = tx.SetupToken.Query().All(ctx); err != nil {
		return nil, err
	}
	if b.ControlKeys, err = tx.ControlKey.Query().All(ctx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return b, nil
}

func (s *Store) ExportLogicalFile(ctx context.Context, dest string) error {
	b, err := s.ExportLogical(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

func (s *Store) ImportLogical(ctx context.Context, b *LogicalBackup) error {
	if b == nil {
		return fmt.Errorf("sauvegarde logique vide")
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := clearLogical(ctx, tx); err != nil {
		return err
	}
	for _, e := range b.Tenants {
		if _, err := tx.Tenant.Create().SetUID(e.UID).SetName(e.Name).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.Subscriptions {
		if _, err := tx.Subscription.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetName(e.Name).SetPlan(e.Plan).SetState(e.State).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.Projects {
		if _, err := tx.Project.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetSubscriptionUID(e.SubscriptionUID).SetSubscriptionName(e.SubscriptionName).SetName(e.Name).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.ResourceGroups {
		if _, err := tx.ResourceGroup.Create().SetUID(e.UID).SetProjectUID(e.ProjectUID).SetName(e.Name).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.Resources {
		c := tx.Resource.Create().SetUID(e.UID).SetResourceID(e.ResourceID).SetName(e.Name).SetProvider(e.Provider).SetType(e.Type).SetAPIVersion(e.APIVersion).
			SetTenantUID(e.TenantUID).SetProjectUID(e.ProjectUID).SetGroupUID(e.GroupUID).SetTenantName(e.TenantName).SetProjectName(e.ProjectName).SetGroupName(e.GroupName).
			SetLocation(e.Location).SetPlan(e.Plan).SetGeneration(e.Generation).SetStatus(e.Status).SetEtag(e.Etag).
			SetSubscriptionUID(e.SubscriptionUID).SetSubscriptionName(e.SubscriptionName).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt)
		if e.Tags != nil {
			c.SetTags(e.Tags)
		}
		if len(e.Spec) > 0 {
			c.SetSpec(jsontext.Value(e.Spec))
		}
		if e.Outputs != nil {
			c.SetOutputs(e.Outputs)
		}
		if e.SecretRefs != nil {
			c.SetSecretRefs(e.SecretRefs)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.ResourceBackups {
		if _, err := tx.ResourceBackup.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetProjectUID(e.ProjectUID).SetResourceUID(e.ResourceUID).SetOperationUID(e.OperationUID).SetPath(e.Path).SetSizeBytes(e.SizeBytes).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.ResourceLocks {
		if _, err := tx.ResourceLock.Create().SetUID(e.UID).SetScopeType(e.ScopeType).SetScopeUID(e.ScopeUID).SetName(e.Name).SetKind(e.Kind).SetCreatedBy(e.CreatedBy).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.Principals {
		c := tx.Principal.Create().SetUID(e.UID).SetKind(e.Kind).SetTenantUID(e.TenantUID).SetSubject(e.Subject).
			SetExternalIssuer(e.ExternalIssuer).SetExternalSubject(e.ExternalSubject).
			SetEmail(e.Email).SetName(e.Name).
			SetSecretHash(e.SecretHash).SetSecurityStamp(e.SecurityStamp).SetDisabled(e.Disabled).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt)
		if e.ExternalIdentityKey != nil {
			c.SetExternalIdentityKey(*e.ExternalIdentityKey)
		} else if e.ExternalIssuer != "" && e.ExternalSubject != "" {
			c.SetExternalIdentityKey(externalIdentityKey(e.TenantUID, e.ExternalIssuer, e.ExternalSubject))
		}
		if e.Groups != nil {
			c.SetGroups(e.Groups)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.RoleAssignments {
		if _, err := tx.RoleAssignment.Create().SetUID(e.UID).SetPrincipalUID(e.PrincipalUID).SetRole(e.Role).SetScopeType(e.ScopeType).SetScopeUID(e.ScopeUID).SetTenantUID(e.TenantUID).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.RoleDefinitions {
		c := tx.RoleDefinition.Create().SetTenantUID(e.TenantUID).SetName(e.Name).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt)
		if e.Permissions != nil {
			c.SetPermissions(e.Permissions)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.Tokens {
		c := tx.Token.Create().SetUID(e.UID).SetPrincipalUID(e.PrincipalUID).SetTokenHash(e.TokenHash).SetName(e.Name).SetClientID(e.ClientID).SetExpiresAt(e.ExpiresAt).SetCreatedAt(e.CreatedAt)
		if e.Scopes != nil {
			c.SetScopes(e.Scopes)
		}
		if e.RevokedAt != nil {
			c.SetRevokedAt(*e.RevokedAt)
		}
		if e.LastUsedAt != nil {
			c.SetLastUsedAt(*e.LastUsedAt)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.PrincipalMFAs {
		c := tx.PrincipalMFA.Create().SetPrincipalUID(e.PrincipalUID).SetTotpRef(e.TotpRef).SetConfirmed(e.Confirmed).SetLastUsedStep(e.LastUsedStep).SetRevision(e.Revision).SetExpiresAt(e.ExpiresAt).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt)
		if e.RecoveryHashes != nil {
			c.SetRecoveryHashes(e.RecoveryHashes)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.PasskeyCredentials {
		if _, err := tx.PasskeyCredential.Create().SetCredentialID(e.CredentialID).SetPrincipalUID(e.PrincipalUID).
			SetName(e.Name).SetCredentialJSON(e.CredentialJSON).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.ManagedIdentities {
		if _, err := tx.ManagedIdentity.Create().SetPrincipalUID(e.PrincipalUID).SetTenantUID(e.TenantUID).SetResourceUID(e.ResourceUID).SetClientID(e.ClientID).SetKeyHash(e.KeyHash).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.GroupMembers {
		if _, err := tx.GroupMember.Create().SetGroupUID(e.GroupUID).SetPrincipalUID(e.PrincipalUID).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.DirectoryBlocks {
		if _, err := tx.DirectoryBlock.Create().SetTenantUID(e.TenantUID).SetSubject(e.Subject).SetEmail(e.Email).SetBlockedAt(e.BlockedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.OAuthClients {
		c := tx.OAuthClient.Create().SetTenantUID(e.TenantUID).SetClientID(e.ClientID).SetName(e.Name).SetPublic(e.Public).SetSecretHash(e.SecretHash).SetTrusted(e.Trusted).SetRequiredPermission(e.RequiredPermission).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt)
		if e.RedirectUris != nil {
			c.SetRedirectUris(e.RedirectUris)
		}
		if e.Scopes != nil {
			c.SetScopes(e.Scopes)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.OAuthConsents {
		c := tx.OAuthConsent.Create().SetTenantUID(e.TenantUID).SetPrincipalUID(e.PrincipalUID).SetClientID(e.ClientID).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt)
		if e.Scopes != nil {
			c.SetScopes(e.Scopes)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.OAuthRefreshTokens {
		c := tx.OAuthRefreshToken.Create().SetTokenHash(e.TokenHash).SetTenantUID(e.TenantUID).SetPrincipalUID(e.PrincipalUID).SetClientID(e.ClientID).SetExpiresAt(e.ExpiresAt).SetCreatedAt(e.CreatedAt)
		if e.Scopes != nil {
			c.SetScopes(e.Scopes)
		}
		if e.RevokedAt != nil {
			c.SetRevokedAt(*e.RevokedAt)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.OAuthAppRoles {
		if _, err := tx.OAuthAppRole.Create().SetTenantUID(e.TenantUID).SetClientID(e.ClientID).SetRole(e.Role).SetDescription(e.Description).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.OAuthRoleMappings {
		if _, err := tx.OAuthAppRoleMapping.Create().SetTenantUID(e.TenantUID).SetClientID(e.ClientID).SetGroupName(e.GroupName).SetRole(e.Role).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.Settings {
		c := tx.Setting.Create().SetSection(e.Section).SetVersion(e.Version).SetUpdatedBy(e.UpdatedBy).SetUpdatedAt(e.UpdatedAt)
		if len(e.Value) > 0 {
			c.SetValue(jsontext.Value(e.Value))
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.Secrets {
		if _, err := tx.Secret.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetScopeUID(e.ScopeUID).SetRef(e.Ref).SetVersion(e.Version).SetKeyID(e.KeyID).SetCiphertext(e.Ciphertext).SetNonce(e.Nonce).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.KeyVaultVaults {
		c := tx.KeyVaultVault.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetName(e.Name).SetKind(e.Kind).SetSource(e.Source).SetNamespace(e.Namespace).SetBaseURL(e.BaseURL).SetVersion(e.Version).SetKeyVersion(e.KeyVersion).SetKeyFingerprint(e.KeyFingerprint).SetCreatedBy(e.CreatedBy).SetUpdatedBy(e.UpdatedBy).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt)
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.KeyVaultVaultVersions {
		if _, err := tx.KeyVaultVaultVersion.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetVaultUID(e.VaultUID).SetVersion(e.Version).SetReason(e.Reason).SetName(e.Name).SetKeyVersion(e.KeyVersion).SetKeyFingerprint(e.KeyFingerprint).SetEntryCount(e.EntryCount).SetCreatedBy(e.CreatedBy).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.KeyVaultSecretVersions {
		c := tx.KeyVaultSecretVersion.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetVaultUID(e.VaultUID).SetName(e.Name).SetVersion(e.Version).SetContentType(e.ContentType).SetEnabled(e.Enabled).SetCreated(e.Created).SetUpdated(e.Updated).SetNillableNbf(e.Nbf).SetNillableExp(e.Exp)
		if e.Tags != nil {
			c.SetTags(e.Tags)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.KeyVaultKeyVersions {
		c := tx.KeyVaultKeyVersion.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetVaultUID(e.VaultUID).SetName(e.Name).SetVersion(e.Version).SetKty(e.Kty).SetKeySize(e.KeySize).SetCurve(e.Curve).SetPublicN(e.PublicN).SetPublicE(e.PublicE).SetPublicCrv(e.PublicCrv).SetPublicX(e.PublicX).SetPublicY(e.PublicY).SetEnabled(e.Enabled).SetExportable(e.Exportable).SetCreated(e.Created).SetUpdated(e.Updated).SetNillableNbf(e.Nbf).SetNillableExp(e.Exp)
		if e.KeyOps != nil {
			c.SetKeyOps(e.KeyOps)
		}
		if e.Tags != nil {
			c.SetTags(e.Tags)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.KeyVaultCertVersions {
		c := tx.KeyVaultCertificateVersion.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetVaultUID(e.VaultUID).SetName(e.Name).SetVersion(e.Version).SetContentType(e.ContentType).SetKid(e.Kid).SetSid(e.Sid).SetEnabled(e.Enabled).SetCreated(e.Created).SetUpdated(e.Updated).SetNillableNbf(e.Nbf).SetNillableExp(e.Exp)
		if len(e.Cer) > 0 {
			c.SetCer(e.Cer)
		}
		if len(e.Policy) > 0 {
			c.SetPolicy(e.Policy)
		}
		if e.Tags != nil {
			c.SetTags(e.Tags)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.KeyVaultMigrationConflicts {
		if _, err := tx.KeyVaultMigrationConflict.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetScope(e.Scope).SetIdentifier(e.Identifier).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.AuditEvents {
		c := tx.AuditEvent.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetProjectUID(e.ProjectUID).SetActorUID(e.ActorUID).SetAction(e.Action).SetTargetUID(e.TargetUID).SetTargetKind(e.TargetKind).SetResult(e.Result).SetRequestID(e.RequestID).SetSourceIP(e.SourceIP).SetCreatedAt(e.CreatedAt)
		if e.Details != nil {
			c.SetDetails(e.Details)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.Operations {
		c := tx.Operation.Create().SetUID(e.UID).SetTargetUID(e.TargetUID).SetTargetKind(e.TargetKind).SetTargetID(e.TargetID).SetProjectUID(e.ProjectUID).SetKind(e.Kind).SetStatus(e.Status).SetTargetGeneration(e.TargetGeneration).SetProgress(e.Progress).SetError(e.Error).SetActor(e.Actor).SetRequestID(e.RequestID).SetIdempotencyKey(e.IdempotencyKey).SetLeaseOwner(e.LeaseOwner).SetCreatedAt(e.CreatedAt)
		if e.StartedAt != nil {
			c.SetStartedAt(*e.StartedAt)
		}
		if e.FinishedAt != nil {
			c.SetFinishedAt(*e.FinishedAt)
		}
		if e.LeaseExpiresAt != nil {
			c.SetLeaseExpiresAt(*e.LeaseExpiresAt)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.OperationIdempotencies {
		if _, err := tx.OperationIdempotency.Create().SetKeyHash(e.KeyHash).SetOperationUID(e.OperationUID).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.VaultSets {
		if _, err := tx.VaultSet.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetName(e.Name).SetKeyVersion(e.KeyVersion).SetKeyFingerprint(e.KeyFingerprint).SetVersion(e.Version).SetEntryCount(e.EntryCount).SetCiphertext(e.Ciphertext).SetNonce(e.Nonce).SetCreatedBy(e.CreatedBy).SetUpdatedBy(e.UpdatedBy).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.VaultVersions {
		if _, err := tx.VaultSetVersion.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetVaultSetUID(e.VaultSetUID).SetVersion(e.Version).SetReason(e.Reason).SetName(e.Name).SetKeyVersion(e.KeyVersion).SetKeyFingerprint(e.KeyFingerprint).SetEntryCount(e.EntryCount).SetCiphertext(e.Ciphertext).SetNonce(e.Nonce).SetCreatedBy(e.CreatedBy).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.TransitKeys {
		if _, err := tx.TransitKey.Create().SetUID(e.UID).SetTenantUID(e.TenantUID).SetName(e.Name).SetType(e.Type).SetDerived(e.Derived).SetConvergent(e.Convergent).SetLatestVersion(e.LatestVersion).SetMinEncryptionVersion(e.MinEncryptionVersion).SetCreatedBy(e.CreatedBy).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.TransitVersions {
		if _, err := tx.TransitKeyVersion.Create().SetTenantUID(e.TenantUID).SetKeyUID(e.KeyUID).SetVersion(e.Version).SetKeyFingerprint(e.KeyFingerprint).SetCiphertext(e.Ciphertext).SetNonce(e.Nonce).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.WebSessions {
		if _, err := tx.WebSession.Create().SetTokenHash(e.TokenHash).SetPrincipalPayload(e.PrincipalPayload).SetCsrfToken(e.CsrfToken).SetSecurityStamp(e.SecurityStamp).SetExpiresAt(e.ExpiresAt).SetLastSeen(e.LastSeen).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.AuthFlows {
		if _, err := tx.AuthFlow.Create().SetFlowKey(e.FlowKey).SetKind(e.Kind).SetPayload(e.Payload).SetExpiresAt(e.ExpiresAt).SetAttempts(e.Attempts).SetCreatedAt(e.CreatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.RateLimitBuckets {
		c := tx.RateLimitBucket.Create().SetBucketKey(e.BucketKey).SetScope(e.Scope).SetFirstAt(e.FirstAt).SetFailures(e.Failures).SetUpdatedAt(e.UpdatedAt)
		if e.BlockedUntil != nil {
			c.SetBlockedUntil(*e.BlockedUntil)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.LeaderLeases {
		if _, err := tx.LeaderLease.Create().SetName(e.Name).SetHolder(e.Holder).SetExpiresAt(e.ExpiresAt).SetUpdatedAt(e.UpdatedAt).Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.SetupTokens {
		slot := e.Slot
		if slot == "" {
			slot = "primary"
		}
		c := tx.SetupToken.Create().SetSlot(slot).SetTokenHash(e.TokenHash).SetCreatedAt(e.CreatedAt)
		if e.ConsumedAt != nil {
			c.SetConsumedAt(*e.ConsumedAt)
		}
		if _, err := c.Save(ctx); err != nil {
			return err
		}
	}
	for _, e := range b.ControlKeys {
		if _, err := tx.ControlKey.Create().SetName(e.Name).SetCiphertext(e.Ciphertext).SetNonce(e.Nonce).SetCreatedAt(e.CreatedAt).SetUpdatedAt(e.UpdatedAt).Save(ctx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func clearLogical(ctx context.Context, tx *ent.Tx) error {
	if _, err := tx.Resource.Delete().Where(resource.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.ResourceGroup.Delete().Where(resourcegroup.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.Project.Delete().Where(project.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.Subscription.Delete().Where(subscription.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.Tenant.Delete().Where(tenant.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.ResourceLock.Delete().Where(resourcelock.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.ResourceBackup.Delete().Where(resourcebackup.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.Principal.Delete().Where(principal.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.RoleAssignment.Delete().Where(roleassignment.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.RoleDefinition.Delete().Where(roledefinition.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.Token.Delete().Where(token.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.PrincipalMFA.Delete().Where(principalmfa.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.PasskeyCredential.Delete().Where(passkeycredential.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.ManagedIdentity.Delete().Where(managedidentity.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GroupMember.Delete().Where(groupmember.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.DirectoryBlock.Delete().Where(directoryblock.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OAuthClient.Delete().Where(oauthclient.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OAuthConsent.Delete().Where(oauthconsent.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OAuthRefreshToken.Delete().Where(oauthrefreshtoken.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OAuthAppRole.Delete().Where(oauthapprole.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OAuthAppRoleMapping.Delete().Where(oauthapprolemapping.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.Setting.Delete().Where(setting.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.Secret.Delete().Where(secret.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.KeyVaultVault.Delete().Where(keyvaultvault.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.KeyVaultVaultVersion.Delete().Where(keyvaultvaultversion.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.KeyVaultSecretVersion.Delete().Where(keyvaultsecretversion.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.KeyVaultKeyVersion.Delete().Where(keyvaultkeyversion.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.KeyVaultCertificateVersion.Delete().Where(keyvaultcertificateversion.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.KeyVaultMigrationConflict.Delete().Where(keyvaultmigrationconflict.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.AuditEvent.Delete().Where(auditevent.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.Operation.Delete().Where(operation.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OperationIdempotency.Delete().Where(operationidempotency.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.VaultSet.Delete().Where(vaultset.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.VaultSetVersion.Delete().Where(vaultsetversion.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.TransitKey.Delete().Where(transitkey.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.TransitKeyVersion.Delete().Where(transitkeyversion.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.WebSession.Delete().Where(websession.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.AuthFlow.Delete().Where(authflow.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.RateLimitBucket.Delete().Where(ratelimitbucket.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.LeaderLease.Delete().Where(leaderlease.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.SetupToken.Delete().Where(setuptoken.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.ControlKey.Delete().Where(controlkey.IDGT(0)).Exec(ctx); err != nil {
		return err
	}
	return nil
}

func (s *Store) ImportLogicalFile(ctx context.Context, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var b LogicalBackup
	if err := json.Unmarshal(raw, &b); err != nil {
		return fmt.Errorf("sauvegarde logique invalide: %w", err)
	}
	return s.ImportLogical(ctx, &b)
}
