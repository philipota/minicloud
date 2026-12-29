package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/directoryblock"
	"github.com/philipota/minicloud/internal/store/ent/federatedidentitycredential"
	"github.com/philipota/minicloud/internal/store/ent/groupmember"
	"github.com/philipota/minicloud/internal/store/ent/managedidentity"
	"github.com/philipota/minicloud/internal/store/ent/oauthrefreshtoken"
	"github.com/philipota/minicloud/internal/store/ent/passkeycredential"
	"github.com/philipota/minicloud/internal/store/ent/principal"
	"github.com/philipota/minicloud/internal/store/ent/principalmfa"
	"github.com/philipota/minicloud/internal/store/ent/resourceidentityassignment"
	"github.com/philipota/minicloud/internal/store/ent/roleassignment"
	"github.com/philipota/minicloud/internal/store/ent/roledefinition"
	"github.com/philipota/minicloud/internal/store/ent/sharedserviceaccount"
	"github.com/philipota/minicloud/internal/store/ent/token"
)

func externalIdentityKeyValue(key *string) string {
	if key == nil {
		return ""
	}
	return *key
}

func principalFromEnt(e *ent.Principal) domain.Principal {
	groups := e.Groups
	if groups == nil {
		groups = []string{}
	}
	return domain.Principal{
		UID: e.UID, Kind: e.Kind, TenantUID: e.TenantUID, Subject: e.Subject,
		ExternalIssuer: e.ExternalIssuer, ExternalSubject: e.ExternalSubject,
		ExternalIdentityKey: externalIdentityKeyValue(e.ExternalIdentityKey),
		Email:               e.Email, Name: e.Name, Groups: groups, SecretHash: e.SecretHash,
		SecurityStamp: e.SecurityStamp, Disabled: e.Disabled, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func roleAssignmentFromEnt(e *ent.RoleAssignment) domain.RoleAssignment {
	return domain.RoleAssignment{UID: e.UID, PrincipalUID: e.PrincipalUID, Role: e.Role, ScopeType: e.ScopeType, ScopeUID: e.ScopeUID, TenantUID: e.TenantUID}
}

func tokenFromEnt(e *ent.Token) domain.Token {
	scopes := e.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	return domain.Token{
		UID: e.UID, PrincipalUID: e.PrincipalUID, TokenHash: e.TokenHash, Name: e.Name,
		ClientID: e.ClientID, Scopes: scopes, ExpiresAt: e.ExpiresAt, RevokedAt: e.RevokedAt,
		LastUsedAt: e.LastUsedAt, CreatedAt: e.CreatedAt,
	}
}

func managedIdentityFromEnt(e *ent.ManagedIdentity) domain.ManagedIdentity {
	identityType := e.IdentityType
	if identityType == "" {
		identityType = "SystemAssigned"
	}
	return domain.ManagedIdentity{PrincipalUID: e.PrincipalUID, TenantUID: e.TenantUID, ResourceUID: e.ResourceUID, ClientID: e.ClientID, Name: e.Name, Type: identityType, CertificateFingerprint: e.KeyHash, CreatedAt: e.CreatedAt}
}

func roleDefinitionFromEnt(e *ent.RoleDefinition) domain.RoleDefinition {
	perms := e.Permissions
	if perms == nil {
		perms = []string{}
	}
	return domain.RoleDefinition{
		TenantUID:   e.TenantUID,
		Name:        e.Name,
		Permissions: perms,
		BuiltIn:     false,
		Legacy:      e.TenantUID == "",
	}
}

func (s *Store) UpsertUserBySubject(ctx context.Context, tenantUID, subject, email, name string, groups []string) (domain.Principal, error) {
	if groups == nil {
		groups = []string{}
	}
	now := nowUTC()
	existing, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("user"), principal.SubjectEQ(subject),
	).Only(ctx)
	if err == nil {
		if _, err := existing.Update().SetEmail(email).SetName(name).SetGroups(groups).SetUpdatedAt(now).Save(ctx); err != nil {
			return domain.Principal{}, err
		}
		p, err := s.GetPrincipal(ctx, existing.UID)
		if err != nil {
			return domain.Principal{}, err
		}
		if err := s.syncSharedServiceAccountsForPrincipal(ctx, p); err != nil {
			return domain.Principal{}, err
		}
		return p, nil
	}
	if !entIsNotFound(err) {
		return domain.Principal{}, err
	}
	uid, err := domain.NewUID()
	if err != nil {
		return domain.Principal{}, err
	}
	_, err = s.client.Principal.Create().
		SetUID(uid).SetKind("user").SetTenantUID(tenantUID).SetSubject(subject).SetEmail(email).SetName(name).
		SetGroups(groups).SetSecretHash("").SetSecurityStamp("").SetDisabled(false).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return domain.Principal{}, mapConstraint(err)
	}
	p, err := s.GetPrincipal(ctx, uid)
	if err != nil {
		return domain.Principal{}, err
	}
	if err := s.syncSharedServiceAccountsForPrincipal(ctx, p); err != nil {
		return domain.Principal{}, err
	}
	return p, nil
}

func (s *Store) GetPrincipal(ctx context.Context, uid string) (domain.Principal, error) {
	p, err := s.client.Principal.Query().Where(principal.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return domain.Principal{}, mapNotFound(err)
	}
	return principalFromEnt(p), nil
}

func (s *Store) GetPrincipalBySubject(ctx context.Context, tenantUID, subject string) (domain.Principal, error) {
	p, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("user"), principal.SubjectEQ(subject),
	).Only(ctx)
	if err != nil {
		return domain.Principal{}, mapNotFound(err)
	}
	return principalFromEnt(p), nil
}

func externalIdentityKey(tenantUID, issuer, subject string) string {
	sum := sha256.Sum256([]byte(tenantUID + "\x00" + issuer + "\x00" + subject))
	return hex.EncodeToString(sum[:])
}

// FindLegacyExternalUserBySubject finds a pre-scoping federated user that was
// created without issuer/tenant identity metadata. Password users are excluded
// so an external subject cannot collide with a local account subject.
func (s *Store) FindLegacyExternalUserBySubject(ctx context.Context, tenantUID, subject string) (domain.Principal, error) {
	p, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("user"), principal.SubjectEQ(subject),
		principal.ExternalIssuerEQ(""), principal.ExternalSubjectEQ(""), principal.SecretHashEQ(""),
	).Order(principal.ByCreatedAt()).First(ctx)
	if err != nil {
		return domain.Principal{}, mapNotFound(err)
	}
	return principalFromEnt(p), nil
}

func (s *Store) FindUserByExternalIdentity(ctx context.Context, tenantUID, issuer, subject string) (domain.Principal, error) {
	p, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("user"),
		principal.ExternalIssuerEQ(issuer), principal.ExternalSubjectEQ(subject),
	).Order(principal.ByCreatedAt()).First(ctx)
	if err != nil {
		return domain.Principal{}, mapNotFound(err)
	}
	return principalFromEnt(p), nil
}

// LinkExternalIdentity binds an unlinked user to an external (issuer, subject)
// identity. It never overwrites an existing external binding.
func (s *Store) LinkExternalIdentity(ctx context.Context, tenantUID, principalUID, issuer, subject string, groups []string) (domain.Principal, error) {
	if groups == nil {
		groups = []string{}
	}
	n, err := s.client.Principal.Update().Where(
		principal.UIDEQ(principalUID), principal.TenantUIDEQ(tenantUID), principal.KindEQ("user"),
		principal.ExternalIssuerEQ(""), principal.ExternalSubjectEQ(""),
	).SetExternalIssuer(issuer).SetExternalSubject(subject).
		SetExternalIdentityKey(externalIdentityKey(tenantUID, issuer, subject)).
		SetGroups(groups).SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return domain.Principal{}, mapConstraint(err)
	}
	if n == 0 {
		return domain.Principal{}, ErrConflict
	}
	return s.GetPrincipal(ctx, principalUID)
}

func (s *Store) SyncUserGroupsByUID(ctx context.Context, tenantUID, principalUID string, groups []string) (domain.Principal, error) {
	if groups == nil {
		groups = []string{}
	}
	if _, err := s.client.Principal.Update().Where(
		principal.UIDEQ(principalUID), principal.TenantUIDEQ(tenantUID), principal.KindEQ("user"),
	).SetGroups(groups).SetUpdatedAt(nowUTC()).Save(ctx); err != nil {
		return domain.Principal{}, err
	}
	return s.GetPrincipal(ctx, principalUID)
}

func (s *Store) CreateExternalUser(ctx context.Context, tenantUID, issuer, subject, email, name string, groups []string) (domain.Principal, error) {
	if groups == nil {
		groups = []string{}
	}
	uid, err := domain.NewUID()
	if err != nil {
		return domain.Principal{}, err
	}
	now := nowUTC()
	if _, err := s.client.Principal.Create().
		SetUID(uid).SetKind("user").SetTenantUID(tenantUID).SetSubject(subject).
		SetExternalIssuer(issuer).SetExternalSubject(subject).
		SetExternalIdentityKey(externalIdentityKey(tenantUID, issuer, subject)).
		SetEmail(email).SetName(name).
		SetGroups(groups).SetSecretHash("").SetSecurityStamp("").SetDisabled(false).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		return domain.Principal{}, mapConstraint(err)
	}
	p, err := s.GetPrincipal(ctx, uid)
	if err != nil {
		return domain.Principal{}, err
	}
	if err := s.syncSharedServiceAccountsForPrincipal(ctx, p); err != nil {
		return domain.Principal{}, err
	}
	return p, nil
}

func (s *Store) GetServicePrincipalByName(ctx context.Context, tenantUID, name string) (domain.Principal, error) {
	p, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("service_principal"),
		principal.Or(principal.UIDEQ(name), principal.NameEQ(name)),
	).Only(ctx)
	if err != nil {
		return domain.Principal{}, mapNotFound(err)
	}
	return principalFromEnt(p), nil
}

func (s *Store) ListPrincipals(ctx context.Context, tenantUID string) ([]domain.Principal, error) {
	rows, err := s.client.Principal.Query().Where(principal.TenantUIDEQ(tenantUID)).Order(principal.ByKind(), principal.ByName(), principal.ByUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Principal, 0, len(rows))
	for _, row := range rows {
		out = append(out, principalFromEnt(row))
	}
	return out, nil
}

func (s *Store) CreateServicePrincipal(ctx context.Context, p domain.Principal) error {
	now := nowUTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now
	}
	count, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(p.TenantUID), principal.KindEQ("service_principal"), principal.NameEQ(p.Name),
	).Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrConflict
	}
	_, err = s.client.Principal.Create().
		SetUID(p.UID).SetKind("service_principal").SetTenantUID(p.TenantUID).SetSubject(p.Subject).
		SetEmail(p.Email).SetName(p.Name).SetGroups([]string{}).SetSecretHash(p.SecretHash).
		SetSecurityStamp("").SetDisabled(false).SetCreatedAt(p.CreatedAt).SetUpdatedAt(p.UpdatedAt).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) UpdatePrincipalSecretHash(ctx context.Context, uid, hash string) error {
	n, err := s.client.Principal.Update().Where(principal.UIDEQ(uid)).
		SetSecretHash(hash).SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateRoleAssignment(ctx context.Context, a domain.RoleAssignment) error {
	_, err := s.client.RoleAssignment.Create().
		SetUID(a.UID).SetPrincipalUID(a.PrincipalUID).SetRole(a.Role).
		SetScopeType(a.ScopeType).SetScopeUID(a.ScopeUID).SetTenantUID(a.TenantUID).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) ListRoleAssignmentsFor(ctx context.Context, principalUID string) ([]domain.RoleAssignment, error) {
	rows, err := s.client.RoleAssignment.Query().Where(roleassignment.PrincipalUIDEQ(principalUID)).Order(roleassignment.ByUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RoleAssignment, 0, len(rows))
	for _, row := range rows {
		out = append(out, roleAssignmentFromEnt(row))
	}
	return out, nil
}

func (s *Store) ListRoleAssignments(ctx context.Context, tenantUID string) ([]domain.RoleAssignment, error) {
	rows, err := s.client.RoleAssignment.Query().Where(
		roleassignment.Or(roleassignment.TenantUIDEQ(tenantUID), roleassignment.TenantUIDEQ("")),
	).Order(roleassignment.ByUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RoleAssignment, 0, len(rows))
	for _, row := range rows {
		out = append(out, roleAssignmentFromEnt(row))
	}
	return out, nil
}

func (s *Store) ListAllRoleAssignments(ctx context.Context) ([]domain.RoleAssignment, error) {
	rows, err := s.client.RoleAssignment.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RoleAssignment, 0, len(rows))
	for _, row := range rows {
		out = append(out, roleAssignmentFromEnt(row))
	}
	return out, nil
}

func (s *Store) DeleteRoleAssignment(ctx context.Context, uid string) error {
	n, err := s.client.RoleAssignment.Delete().Where(roleassignment.UIDEQ(uid)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateToken(ctx context.Context, t domain.Token) error {
	if t.CreatedAt.IsZero() {
		t.CreatedAt = nowUTC()
	}
	if t.Scopes == nil {
		t.Scopes = []string{}
	}
	create := s.client.Token.Create().
		SetUID(t.UID).SetPrincipalUID(t.PrincipalUID).SetTokenHash(t.TokenHash).SetName(t.Name).
		SetClientID(t.ClientID).SetScopes(t.Scopes).SetExpiresAt(t.ExpiresAt).SetCreatedAt(t.CreatedAt)
	if t.RevokedAt != nil {
		create.SetRevokedAt(*t.RevokedAt)
	}
	if t.LastUsedAt != nil {
		create.SetLastUsedAt(*t.LastUsedAt)
	}
	_, err := create.Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetTokenByHash(ctx context.Context, hash string) (domain.Token, error) {
	t, err := s.client.Token.Query().Where(token.TokenHashEQ(hash)).Only(ctx)
	if err != nil {
		return domain.Token{}, mapNotFound(err)
	}
	return tokenFromEnt(t), nil
}

func (s *Store) RevokeToken(ctx context.Context, uid string) error {
	t, err := s.client.Token.Query().Where(token.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	if t.RevokedAt == nil {
		if _, err := t.Update().SetRevokedAt(nowUTC()).Save(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) TouchToken(ctx context.Context, uid string) error {
	_, err := s.client.Token.Update().Where(token.UIDEQ(uid)).SetLastUsedAt(nowUTC()).Save(ctx)
	return err
}

func (s *Store) DeletePrincipal(ctx context.Context, uid string) error {
	principalEntity, err := s.client.Principal.Query().Where(principal.UIDEQ(uid)).Only(ctx)
	if err != nil && !entIsNotFound(err) {
		return err
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Token.Delete().Where(token.PrincipalUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.OAuthRefreshToken.Delete().Where(oauthrefreshtoken.PrincipalUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.RoleAssignment.Delete().Where(roleassignment.PrincipalUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GroupMember.Delete().Where(groupmember.Or(groupmember.PrincipalUIDEQ(uid), groupmember.GroupUIDEQ(uid))).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.PrincipalMFA.Delete().Where(principalmfa.PrincipalUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.PasskeyCredential.Delete().Where(passkeycredential.PrincipalUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.FederatedIdentityCredential.Delete().Where(federatedidentitycredential.IdentityPrincipalUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.ResourceIdentityAssignment.Delete().Where(resourceidentityassignment.IdentityPrincipalUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.ManagedIdentity.Delete().Where(managedidentity.PrincipalUIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if principalEntity != nil {
		now := nowUTC()
		sharedUpdate := tx.SharedServiceAccount.Update().
			Where(
				sharedserviceaccount.PrincipalUIDEQ(uid),
				sharedserviceaccount.TenantUIDEQ(principalEntity.TenantUID),
			)
		if _, err := sharedUpdate.SetStatus("Deleted").SetUpdatedAt(now).Save(ctx); err != nil {
			return err
		}
	}
	if _, err := tx.Principal.Delete().Where(principal.UIDEQ(uid)).Exec(ctx); err != nil {
		return err
	}
	if principalEntity != nil && principalEntity.Kind == "group" {
		if _, err := tx.RoleAssignment.Delete().Where(
			roleassignment.TenantUIDEQ(principalEntity.TenantUID), roleassignment.PrincipalUIDEQ(principalEntity.Name),
		).Exec(ctx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpdateUserProfile(ctx context.Context, uid, name, email string, disabled bool) error {
	n, err := s.client.Principal.Update().Where(principal.UIDEQ(uid), principal.KindEQ("user")).
		SetName(name).SetEmail(strings.ToLower(strings.TrimSpace(email))).SetDisabled(disabled).
		SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	p, err := s.GetPrincipal(ctx, uid)
	if err != nil {
		return err
	}
	return s.syncSharedServiceAccountsForPrincipal(ctx, p)
}

func (s *Store) FindUserByEmail(ctx context.Context, tenantUID, email string) (domain.Principal, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return domain.Principal{}, ErrNotFound
	}
	p, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("user"), principal.EmailEqualFold(email),
	).Order(principal.ByCreatedAt()).First(ctx)
	if err != nil {
		return domain.Principal{}, mapNotFound(err)
	}
	return principalFromEnt(p), nil
}

func (s *Store) SyncFederatedUserGroups(ctx context.Context, tenantUID, subject string, groups []string) (domain.Principal, error) {
	existing, err := s.GetPrincipalBySubject(ctx, tenantUID, subject)
	if err != nil {
		return domain.Principal{}, err
	}
	if groups == nil {
		groups = []string{}
	}
	if _, err := s.client.Principal.Update().Where(principal.UIDEQ(existing.UID)).
		SetGroups(groups).SetUpdatedAt(nowUTC()).Save(ctx); err != nil {
		return domain.Principal{}, err
	}
	return s.GetPrincipal(ctx, existing.UID)
}

func (s *Store) EffectiveGroups(ctx context.Context, tenantUID, principalUID string) ([]string, error) {
	p, err := s.GetPrincipal(ctx, principalUID)
	if err != nil {
		return nil, err
	}
	return s.effectiveGroupsForPrincipal(ctx, tenantUID, p)
}

func (s *Store) effectiveGroupsForPrincipal(ctx context.Context, tenantUID string, p domain.Principal) ([]string, error) {
	principalUID := p.UID
	set := map[string]bool{}
	for _, g := range p.Groups {
		if g = strings.TrimSpace(g); g != "" {
			set[g] = true
		}
	}
	visited := map[string]bool{principalUID: true}
	queue := []string{principalUID}
	groupUIDs := []string{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		members, err := s.client.GroupMember.Query().Where(groupmember.PrincipalUIDEQ(current)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, member := range members {
			if visited[member.GroupUID] {
				continue
			}
			visited[member.GroupUID] = true
			groupUIDs = append(groupUIDs, member.GroupUID)
			queue = append(queue, member.GroupUID)
		}
	}
	if len(groupUIDs) > 0 {
		groups, err := s.client.Principal.Query().Where(
			principal.TenantUIDEQ(tenantUID), principal.KindEQ("group"), principal.UIDIn(groupUIDs...),
		).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, group := range groups {
			if name := strings.TrimSpace(group.Name); name != "" {
				set[name] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func (s *Store) BlockFederatedUser(ctx context.Context, tenantUID, subject, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	now := nowUTC()
	existing, err := s.client.DirectoryBlock.Query().Where(
		directoryblock.TenantUIDEQ(tenantUID), directoryblock.SubjectEQ(subject),
	).Only(ctx)
	if err != nil && !entIsNotFound(err) {
		return err
	}
	if existing == nil {
		_, err = s.client.DirectoryBlock.Create().
			SetTenantUID(tenantUID).SetSubject(subject).SetEmail(email).SetBlockedAt(now).Save(ctx)
		return mapConstraint(err)
	}
	_, err = existing.Update().SetEmail(email).SetBlockedAt(now).Save(ctx)
	return err
}

func (s *Store) IsUserBlocked(ctx context.Context, tenantUID, subject, email string) (bool, error) {
	if strings.TrimSpace(subject) == "" && strings.TrimSpace(email) == "" {
		return false, nil
	}
	count, err := s.client.DirectoryBlock.Query().Where(
		directoryblock.TenantUIDEQ(tenantUID),
		directoryblock.Or(
			directoryblock.SubjectEQ(subject),
			directoryblock.EmailEqualFold(strings.ToLower(strings.TrimSpace(email))),
		),
	).Count(ctx)
	return count > 0, err
}

func (s *Store) UnblockUserByEmail(ctx context.Context, tenantUID, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil
	}
	_, err := s.client.DirectoryBlock.Delete().Where(
		directoryblock.TenantUIDEQ(tenantUID), directoryblock.EmailEqualFold(email),
	).Exec(ctx)
	return err
}

// backfillLocalUserGroups migrates legacy local-user claim groups into explicit
// group memberships. It is idempotent and kept for tests/fresh installs.
func (s *Store) backfillLocalUserGroups(ctx context.Context) error {
	users, err := s.client.Principal.Query().Where(
		principal.KindEQ("user"), principal.SecretHashNEQ(""),
	).All(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		if len(u.Groups) == 0 {
			continue
		}
		for _, raw := range u.Groups {
			name := strings.TrimSpace(raw)
			if !domain.ValidGroupName(name) {
				continue
			}
			group, err := s.GetGroupByName(ctx, u.TenantUID, name)
			if errors.Is(err, ErrNotFound) {
				group, err = s.CreateGroup(ctx, u.TenantUID, name)
			}
			if err != nil {
				return err
			}
			if err := s.AddGroupMember(ctx, group.UID, u.UID); err != nil && !errors.Is(err, ErrConflict) {
				return err
			}
		}
		if _, err := s.client.Principal.Update().Where(principal.UIDEQ(u.UID)).
			SetGroups([]string{}).SetUpdatedAt(nowUTC()).Save(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) FindUserBySubject(ctx context.Context, subject string) (domain.Principal, error) {
	p, err := s.client.Principal.Query().Where(
		principal.KindEQ("user"), principal.SubjectEQ(subject),
	).Order(principal.ByCreatedAt()).First(ctx)
	if err != nil {
		return domain.Principal{}, mapNotFound(err)
	}
	return principalFromEnt(p), nil
}

// CreateManagedIdentity creates a system-assigned managed identity principal
// tied to a resource. No user-held bootstrap secret is generated: the
// platform issues a short-lived client certificate mounted only into the
// pod-local sidecar, and tokens are short-lived RS256 JWTs verified against
// the platform JWKS.
func (s *Store) CreateManagedIdentity(ctx context.Context, tenantUID, resourceUID, resourceName string) (domain.ManagedIdentity, domain.Principal, error) {
	principalUID, err := domain.NewUID()
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	clientID, err := domain.NewUID()
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	now := nowUTC()
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Principal.Create().
		SetUID(principalUID).SetKind("managed_identity").SetTenantUID(tenantUID).
		SetSubject("resource:" + resourceUID).SetEmail("").SetName(resourceName + "-identity").
		SetGroups([]string{}).SetSecretHash("").SetSecurityStamp("").SetDisabled(false).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, mapConstraint(err)
	}
	if _, err := tx.ManagedIdentity.Create().
		SetPrincipalUID(principalUID).SetTenantUID(tenantUID).SetResourceUID(resourceUID).
		SetClientID(clientID).SetKeyHash("").SetIdentityType("SystemAssigned").SetName("").SetCreatedAt(now).Save(ctx); err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, mapConstraint(err)
	}
	if err := tx.Commit(); err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	mi := domain.ManagedIdentity{PrincipalUID: principalUID, TenantUID: tenantUID, ResourceUID: resourceUID, ClientID: clientID, Type: "SystemAssigned", CreatedAt: now}
	p, err := s.GetPrincipal(ctx, principalUID)
	return mi, p, err
}

func (s *Store) GetManagedIdentityByResource(ctx context.Context, resourceUID string) (domain.ManagedIdentity, error) {
	mi, err := s.client.ManagedIdentity.Query().Where(managedidentity.ResourceUIDEQ(resourceUID)).Only(ctx)
	if err != nil {
		return domain.ManagedIdentity{}, mapNotFound(err)
	}
	return managedIdentityFromEnt(mi), nil
}

func (s *Store) GetManagedIdentityByClientID(ctx context.Context, tenantUID, clientID string) (domain.ManagedIdentity, string, error) {
	mi, err := s.client.ManagedIdentity.Query().Where(
		managedidentity.TenantUIDEQ(tenantUID), managedidentity.ClientIDEQ(clientID),
	).Only(ctx)
	if err != nil {
		return domain.ManagedIdentity{}, "", mapNotFound(err)
	}
	return managedIdentityFromEnt(mi), mi.KeyHash, nil
}

func (s *Store) SetManagedIdentityCertificateFingerprint(ctx context.Context, resourceUID, fingerprint string) error {
	n, err := s.client.ManagedIdentity.Update().Where(managedidentity.ResourceUIDEQ(resourceUID)).SetKeyHash(fingerprint).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetManagedIdentityCertificateFingerprintByPrincipal(ctx context.Context, principalUID, fingerprint string) error {
	n, err := s.client.ManagedIdentity.Update().Where(managedidentity.PrincipalUIDEQ(principalUID)).SetKeyHash(fingerprint).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteManagedIdentityByResource(ctx context.Context, resourceUID string) error {
	if _, err := s.client.ResourceIdentityAssignment.Delete().Where(resourceidentityassignment.ResourceUIDEQ(resourceUID)).Exec(ctx); err != nil {
		return err
	}
	mi, err := s.GetManagedIdentityByResource(ctx, resourceUID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.DeletePrincipal(ctx, mi.PrincipalUID)
}

func (s *Store) CreateUserAssignedIdentity(ctx context.Context, tenantUID, name string) (domain.ManagedIdentity, domain.Principal, error) {
	if _, err := s.client.ManagedIdentity.Query().Where(
		managedidentity.TenantUIDEQ(tenantUID), managedidentity.IdentityTypeEQ("UserAssigned"), managedidentity.NameEQ(name),
	).Only(ctx); err == nil {
		return domain.ManagedIdentity{}, domain.Principal{}, ErrConflict
	} else if !entIsNotFound(err) {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	principalUID, err := domain.NewUID()
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	clientID, err := domain.NewUID()
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	now := nowUTC()
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Principal.Create().
		SetUID(principalUID).SetKind("managed_identity").SetTenantUID(tenantUID).
		SetSubject("uai:" + name).SetEmail("").SetName(name + "-identity").
		SetGroups([]string{}).SetSecretHash("").SetSecurityStamp("").SetDisabled(false).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, mapConstraint(err)
	}
	if _, err := tx.ManagedIdentity.Create().
		SetPrincipalUID(principalUID).SetTenantUID(tenantUID).SetResourceUID("").
		SetClientID(clientID).SetKeyHash("").SetIdentityType("UserAssigned").SetName(name).SetCreatedAt(now).Save(ctx); err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, mapConstraint(err)
	}
	if err := tx.Commit(); err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	mi := domain.ManagedIdentity{PrincipalUID: principalUID, TenantUID: tenantUID, ClientID: clientID, Name: name, Type: "UserAssigned", CreatedAt: now}
	p, err := s.GetPrincipal(ctx, principalUID)
	return mi, p, err
}

func (s *Store) GetUserAssignedIdentity(ctx context.Context, tenantUID, ref string) (domain.ManagedIdentity, error) {
	mi, err := s.client.ManagedIdentity.Query().Where(
		managedidentity.TenantUIDEQ(tenantUID), managedidentity.IdentityTypeEQ("UserAssigned"),
		managedidentity.Or(managedidentity.NameEQ(ref), managedidentity.PrincipalUIDEQ(ref)),
	).Only(ctx)
	if err != nil {
		return domain.ManagedIdentity{}, mapNotFound(err)
	}
	return managedIdentityFromEnt(mi), nil
}

func (s *Store) ListUserAssignedIdentities(ctx context.Context, tenantUID string) ([]domain.ManagedIdentity, error) {
	rows, err := s.client.ManagedIdentity.Query().Where(
		managedidentity.TenantUIDEQ(tenantUID), managedidentity.IdentityTypeEQ("UserAssigned"),
	).Order(managedidentity.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ManagedIdentity, 0, len(rows))
	for _, row := range rows {
		out = append(out, managedIdentityFromEnt(row))
	}
	return out, nil
}

func (s *Store) DeleteUserAssignedIdentity(ctx context.Context, tenantUID, ref string) error {
	mi, err := s.GetUserAssignedIdentity(ctx, tenantUID, ref)
	if err != nil {
		return err
	}
	return s.DeletePrincipal(ctx, mi.PrincipalUID)
}

func (s *Store) SetResourceManagedIdentities(ctx context.Context, tenantUID, resourceUID string, principalUIDs []string) ([]domain.ManagedIdentity, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	unique := make([]string, 0, len(principalUIDs))
	seen := map[string]bool{}
	for _, uid := range principalUIDs {
		uid = strings.TrimSpace(uid)
		if uid == "" || seen[uid] {
			continue
		}
		seen[uid] = true
		unique = append(unique, uid)
	}
	if _, err := tx.ResourceIdentityAssignment.Delete().Where(resourceidentityassignment.ResourceUIDEQ(resourceUID)).Exec(ctx); err != nil {
		return nil, err
	}
	now := nowUTC()
	out := make([]domain.ManagedIdentity, 0, len(unique))
	for _, uid := range unique {
		row, err := tx.ManagedIdentity.Query().Where(
			managedidentity.PrincipalUIDEQ(uid), managedidentity.TenantUIDEQ(tenantUID), managedidentity.IdentityTypeEQ("UserAssigned"),
		).Only(ctx)
		if err != nil {
			return nil, ErrNotFound
		}
		if _, err := tx.ResourceIdentityAssignment.Create().
			SetTenantUID(tenantUID).SetResourceUID(resourceUID).SetIdentityPrincipalUID(uid).SetCreatedAt(now).Save(ctx); err != nil {
			return nil, mapConstraint(err)
		}
		out = append(out, managedIdentityFromEnt(row))
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) ListResourceManagedIdentities(ctx context.Context, resourceUID string) ([]domain.ManagedIdentity, error) {
	assignments, err := s.client.ResourceIdentityAssignment.Query().Where(resourceidentityassignment.ResourceUIDEQ(resourceUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ManagedIdentity, 0, len(assignments))
	for _, a := range assignments {
		mi, err := s.client.ManagedIdentity.Query().Where(managedidentity.PrincipalUIDEQ(a.IdentityPrincipalUID)).Only(ctx)
		if err != nil {
			continue
		}
		out = append(out, managedIdentityFromEnt(mi))
	}
	return out, nil
}

func (s *Store) ListResourceUIDsWithManagedIdentities(ctx context.Context, tenantUID string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(uid string) {
		if uid != "" && !seen[uid] {
			seen[uid] = true
			out = append(out, uid)
		}
	}
	systems, err := s.client.ManagedIdentity.Query().Where(
		managedidentity.TenantUIDEQ(tenantUID), managedidentity.IdentityTypeEQ("SystemAssigned"),
	).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, mi := range systems {
		add(mi.ResourceUID)
	}
	assignments, err := s.client.ResourceIdentityAssignment.Query().Where(resourceidentityassignment.TenantUIDEQ(tenantUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range assignments {
		add(a.ResourceUID)
	}
	sort.Strings(out)
	return out, nil
}

func (s *Store) ListResourceUIDsForIdentity(ctx context.Context, identityPrincipalUID string) ([]string, error) {
	rows, err := s.client.ResourceIdentityAssignment.Query().Where(
		resourceidentityassignment.IdentityPrincipalUIDEQ(identityPrincipalUID),
	).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.ResourceUID)
	}
	sort.Strings(out)
	return out, nil
}

func (s *Store) CreateFederatedIdentityCredential(ctx context.Context, tenantUID, identityPrincipalUID, name, issuer, subject string, audiences []string) (domain.FederatedIdentityCredential, error) {
	now := nowUTC()
	if audiences == nil {
		audiences = []string{}
	}
	row, err := s.client.FederatedIdentityCredential.Create().
		SetIdentityPrincipalUID(identityPrincipalUID).SetTenantUID(tenantUID).SetName(name).
		SetIssuer(issuer).SetSubject(subject).SetAudiences(audiences).SetCreatedAt(now).Save(ctx)
	if err != nil {
		return domain.FederatedIdentityCredential{}, mapConstraint(err)
	}
	return federatedFromEnt(row), nil
}

func federatedFromEnt(e *ent.FederatedIdentityCredential) domain.FederatedIdentityCredential {
	return domain.FederatedIdentityCredential{
		IdentityPrincipalUID: e.IdentityPrincipalUID, Name: e.Name, Issuer: e.Issuer,
		Subject: e.Subject, Audiences: e.Audiences, CreatedAt: e.CreatedAt,
	}
}

func (s *Store) ListFederatedIdentityCredentials(ctx context.Context, identityPrincipalUID string) ([]domain.FederatedIdentityCredential, error) {
	rows, err := s.client.FederatedIdentityCredential.Query().Where(federatedidentitycredential.IdentityPrincipalUIDEQ(identityPrincipalUID)).Order(federatedidentitycredential.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.FederatedIdentityCredential, 0, len(rows))
	for _, row := range rows {
		out = append(out, federatedFromEnt(row))
	}
	return out, nil
}

func (s *Store) DeleteFederatedIdentityCredential(ctx context.Context, identityPrincipalUID, name string) error {
	n, err := s.client.FederatedIdentityCredential.Delete().Where(
		federatedidentitycredential.IdentityPrincipalUIDEQ(identityPrincipalUID),
		federatedidentitycredential.NameEQ(name),
	).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateGroup(ctx context.Context, tenantUID, name string) (domain.Principal, error) {
	existing, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("group"), principal.NameEQ(name),
	).Count(ctx)
	if err != nil {
		return domain.Principal{}, err
	}
	if existing > 0 {
		return domain.Principal{}, ErrConflict
	}
	uid, err := domain.NewUID()
	if err != nil {
		return domain.Principal{}, err
	}
	now := nowUTC()
	_, err = s.client.Principal.Create().
		SetUID(uid).SetKind("group").SetTenantUID(tenantUID).SetSubject("group:" + name).
		SetEmail("").SetName(name).SetGroups([]string{}).SetSecretHash("").SetSecurityStamp("").
		SetDisabled(false).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return domain.Principal{}, mapConstraint(err)
	}
	return s.GetPrincipal(ctx, uid)
}

func (s *Store) ListGroups(ctx context.Context, tenantUID string) ([]domain.Principal, error) {
	rows, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("group"),
	).Order(principal.ByName(), principal.ByUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Principal, 0, len(rows))
	for _, row := range rows {
		out = append(out, principalFromEnt(row))
	}
	return out, nil
}

func (s *Store) GetGroupByName(ctx context.Context, tenantUID, name string) (domain.Principal, error) {
	p, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("group"),
		principal.Or(principal.UIDEQ(name), principal.NameEQ(name)),
	).Only(ctx)
	if err != nil {
		return domain.Principal{}, mapNotFound(err)
	}
	return principalFromEnt(p), nil
}

func (s *Store) AddGroupMember(ctx context.Context, groupUID, principalUID string) error {
	group, err := s.client.Principal.Query().Where(principal.UIDEQ(groupUID)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	if group.Kind != "group" {
		return errors.New("le principal cible n'est pas un groupe")
	}
	if _, err := s.client.Principal.Query().Where(principal.UIDEQ(principalUID)).Only(ctx); err != nil {
		return mapNotFound(err)
	}
	visited := map[string]bool{}
	queue := []string{principalUID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current == groupUID {
			return ErrCycle
		}
		if visited[current] {
			continue
		}
		visited[current] = true
		members, err := s.client.GroupMember.Query().Where(groupmember.GroupUIDEQ(current)).All(ctx)
		if err != nil {
			return err
		}
		for _, member := range members {
			if !visited[member.PrincipalUID] {
				queue = append(queue, member.PrincipalUID)
			}
		}
	}
	_, err = s.client.GroupMember.Create().SetGroupUID(groupUID).SetPrincipalUID(principalUID).SetCreatedAt(nowUTC()).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) RemoveGroupMember(ctx context.Context, groupUID, principalUID string) error {
	n, err := s.client.GroupMember.Delete().Where(
		groupmember.GroupUIDEQ(groupUID), groupmember.PrincipalUIDEQ(principalUID),
	).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GroupMemberEdge is a raw group membership edge used by list endpoints to
// avoid one query per group/principal.
type GroupMemberEdge struct {
	GroupUID     string
	PrincipalUID string
}

// ListGroupMemberEdges returns all membership edges in one query. Handlers use
// it together with ListPrincipals to resolve members/effective groups without
// N+1 queries.
func (s *Store) ListGroupMemberEdges(ctx context.Context) ([]GroupMemberEdge, error) {
	rows, err := s.client.GroupMember.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]GroupMemberEdge, 0, len(rows))
	for _, row := range rows {
		out = append(out, GroupMemberEdge{GroupUID: row.GroupUID, PrincipalUID: row.PrincipalUID})
	}
	return out, nil
}

func (s *Store) ListGroupMembers(ctx context.Context, groupUID string) ([]domain.Principal, error) {
	members, err := s.client.GroupMember.Query().Where(groupmember.GroupUIDEQ(groupUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return []domain.Principal{}, nil
	}
	uids := make([]string, 0, len(members))
	for _, m := range members {
		uids = append(uids, m.PrincipalUID)
	}
	rows, err := s.client.Principal.Query().Where(principal.UIDIn(uids...)).Order(principal.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Principal, 0, len(rows))
	for _, row := range rows {
		out = append(out, principalFromEnt(row))
	}
	return out, nil
}

func (s *Store) ListGroupsForPrincipal(ctx context.Context, principalUID string) ([]domain.Principal, error) {
	members, err := s.client.GroupMember.Query().Where(groupmember.PrincipalUIDEQ(principalUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return []domain.Principal{}, nil
	}
	uids := make([]string, 0, len(members))
	for _, m := range members {
		uids = append(uids, m.GroupUID)
	}
	rows, err := s.client.Principal.Query().Where(principal.UIDIn(uids...)).Order(principal.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Principal, 0, len(rows))
	for _, row := range rows {
		out = append(out, principalFromEnt(row))
	}
	return out, nil
}

// CreateRoleDefinition conserve la compatibilité historique : un rôle sans
// TenantUID est enregistré comme rôle global hérité (tenant_uid=""). Lorsque
// TenantUID est renseigné, la création est scopée au tenant.
func (s *Store) CreateRoleDefinition(ctx context.Context, def domain.RoleDefinition) error {
	if tenantUID := strings.TrimSpace(def.TenantUID); tenantUID != "" {
		return s.CreateRoleDefinitionForTenant(ctx, tenantUID, def)
	}
	return s.createRoleDefinition(ctx, "", def)
}

// CreateRoleDefinitionForTenant crée un rôle personnalisé scopé au tenant.
func (s *Store) CreateRoleDefinitionForTenant(ctx context.Context, tenantUID string, def domain.RoleDefinition) error {
	tenantUID = strings.TrimSpace(tenantUID)
	if tenantUID == "" {
		return errors.New("tenant_uid requis")
	}
	return s.createRoleDefinition(ctx, tenantUID, def)
}

func (s *Store) createRoleDefinition(ctx context.Context, tenantUID string, def domain.RoleDefinition) error {
	perms := def.Permissions
	if perms == nil {
		perms = []string{}
	}
	now := nowUTC()
	_, err := s.client.RoleDefinition.Create().
		SetTenantUID(tenantUID).SetName(def.Name).SetPermissions(perms).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	return mapConstraint(err)
}

// UpdateRoleDefinitionForTenant met à jour les permissions d'un rôle
// personnalisé scopé au tenant sans interrompre les attributions existantes.
func (s *Store) UpdateRoleDefinitionForTenant(ctx context.Context, tenantUID, name string, permissions []string) (domain.RoleDefinition, error) {
	tenantUID = strings.TrimSpace(tenantUID)
	name = strings.TrimSpace(name)
	if tenantUID == "" || name == "" {
		return domain.RoleDefinition{}, ErrNotFound
	}
	row, err := s.client.RoleDefinition.Query().Where(
		roledefinition.TenantUIDEQ(tenantUID), roledefinition.NameEQ(name),
	).Only(ctx)
	if err != nil {
		return domain.RoleDefinition{}, mapNotFound(err)
	}
	perms := permissions
	if perms == nil {
		perms = []string{}
	}
	updated, err := row.Update().SetPermissions(perms).SetUpdatedAt(nowUTC()).Save(ctx)
	if err != nil {
		return domain.RoleDefinition{}, err
	}
	return roleDefinitionFromEnt(updated), nil
}

// ListRoleDefinitions retourne toutes les définitions personnalisées sans
// filtre de tenant. Réservé aux usages administratifs/sauvegarde ; les
// chemins applicatifs doivent utiliser ListRoleDefinitionsForTenant.
func (s *Store) ListRoleDefinitions(ctx context.Context) ([]domain.RoleDefinition, error) {
	rows, err := s.client.RoleDefinition.Query().
		Order(roledefinition.ByName(), roledefinition.ByTenantUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RoleDefinition, 0, len(rows))
	for _, row := range rows {
		out = append(out, roleDefinitionFromEnt(row))
	}
	return out, nil
}

// ListRoleDefinitionsForTenant retourne les rôles personnalisés du tenant.
// Les rôles historiques (tenant_uid="") restent visibles en repli pour ne pas
// casser les données existantes. Un rôle scopé au tenant masque le rôle hérité
// de même nom.
func (s *Store) ListRoleDefinitionsForTenant(ctx context.Context, tenantUID string) ([]domain.RoleDefinition, error) {
	query := s.client.RoleDefinition.Query()
	if tenantUID == "" {
		query = query.Where(roledefinition.TenantUIDEQ(""))
	} else {
		query = query.Where(roledefinition.Or(
			roledefinition.TenantUIDEQ(tenantUID),
			roledefinition.TenantUIDEQ(""),
		))
	}
	rows, err := query.Order(roledefinition.ByName(), roledefinition.ByTenantUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]domain.RoleDefinition, len(rows))
	for _, row := range rows {
		def := roleDefinitionFromEnt(row)
		if existing, ok := byName[def.Name]; ok && existing.TenantUID != "" && def.TenantUID == "" {
			continue
		}
		byName[def.Name] = def
	}
	out := make([]domain.RoleDefinition, 0, len(byName))
	for _, def := range byName {
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// GetRoleDefinition conserve la compatibilité historique (rôle global hérité).
func (s *Store) GetRoleDefinition(ctx context.Context, name string) (domain.RoleDefinition, error) {
	d, err := s.client.RoleDefinition.Query().Where(
		roledefinition.TenantUIDEQ(""), roledefinition.NameEQ(name),
	).Only(ctx)
	if err != nil {
		return domain.RoleDefinition{}, mapNotFound(err)
	}
	return roleDefinitionFromEnt(d), nil
}

// GetRoleDefinitionForTenant retourne le rôle personnalisé du tenant, avec
// repli sur un rôle historique non scopé s'il n'existe pas de rôle tenant.
func (s *Store) GetRoleDefinitionForTenant(ctx context.Context, tenantUID, name string) (domain.RoleDefinition, error) {
	if tenantUID != "" {
		d, err := s.client.RoleDefinition.Query().Where(
			roledefinition.TenantUIDEQ(tenantUID), roledefinition.NameEQ(name),
		).Only(ctx)
		if err == nil {
			return roleDefinitionFromEnt(d), nil
		}
		if !entIsNotFound(err) {
			return domain.RoleDefinition{}, err
		}
	}
	d, err := s.client.RoleDefinition.Query().Where(
		roledefinition.TenantUIDEQ(""), roledefinition.NameEQ(name),
	).Only(ctx)
	if err != nil {
		return domain.RoleDefinition{}, mapNotFound(err)
	}
	return roleDefinitionFromEnt(d), nil
}

// DeleteRoleDefinition conserve la compatibilité historique (rôle global hérité).
func (s *Store) DeleteRoleDefinition(ctx context.Context, name string) error {
	return s.deleteRoleDefinition(ctx, "", name)
}

// DeleteRoleDefinitionForTenant supprime uniquement le rôle scopé au tenant.
// Un rôle historique (tenant_uid="") n'est pas modifiable via cette méthode.
func (s *Store) DeleteRoleDefinitionForTenant(ctx context.Context, tenantUID, name string) error {
	tenantUID = strings.TrimSpace(tenantUID)
	if tenantUID == "" {
		return ErrNotFound
	}
	return s.deleteRoleDefinition(ctx, tenantUID, name)
}

func (s *Store) deleteRoleDefinition(ctx context.Context, tenantUID, name string) error {
	n, err := s.client.RoleDefinition.Delete().Where(
		roledefinition.TenantUIDEQ(tenantUID), roledefinition.NameEQ(name),
	).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) FindLocalUserByIdentifier(ctx context.Context, tenantUID, identifier string) (domain.Principal, error) {
	ref := strings.TrimSpace(strings.ToLower(identifier))
	if ref == "" {
		return domain.Principal{}, ErrNotFound
	}
	p, err := s.client.Principal.Query().Where(
		principal.TenantUIDEQ(tenantUID), principal.KindEQ("user"), principal.DisabledEQ(false),
		principal.Or(
			principal.EmailEqualFold(ref),
			principal.SubjectEqualFold(ref),
			principal.NameEqualFold(ref),
		),
	).Order(principal.ByCreatedAt()).First(ctx)
	if err != nil {
		return domain.Principal{}, mapNotFound(err)
	}
	return principalFromEnt(p), nil
}

func (s *Store) ListManagedIdentities(ctx context.Context, tenantUID string) ([]domain.ManagedIdentity, error) {
	rows, err := s.client.ManagedIdentity.Query().Where(managedidentity.TenantUIDEQ(tenantUID)).
		Order(managedidentity.ByCreatedAt(), managedidentity.ByPrincipalUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ManagedIdentity, 0, len(rows))
	for _, row := range rows {
		out = append(out, managedIdentityFromEnt(row))
	}
	return out, nil
}
