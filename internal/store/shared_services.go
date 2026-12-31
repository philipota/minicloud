package store

import (
	"context"
	"errors"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/sharedserviceaccount"
)

func (s *Store) syncSharedServiceAccountsForPrincipal(ctx context.Context, p domain.Principal) error {
	_, err := s.syncSharedServiceAccountsForPrincipalCount(ctx, p)
	return err
}

func (s *Store) syncSharedServiceAccountsForPrincipalCount(ctx context.Context, p domain.Principal) (int, error) {
	if p.Kind != "user" {
		return 0, nil
	}
	created := 0
	for _, serviceID := range domain.DefaultSharedServiceIDs {
		n, err := s.syncSharedServiceAccountsForPrincipalServiceCount(ctx, p, serviceID)
		created += n
		if err != nil {
			return created, err
		}
	}
	return created, nil
}

func (s *Store) syncSharedServiceAccountsForPrincipalServiceCount(ctx context.Context, p domain.Principal, serviceID string) (int, error) {
	if p.Kind != "user" {
		return 0, nil
	}
	serviceID = strings.TrimSpace(serviceID)
	externalID := sharedServiceExternalID(p, serviceID)
	existing, err := s.client.SharedServiceAccount.Query().Where(
		sharedserviceaccount.TenantUIDEQ(p.TenantUID),
		sharedserviceaccount.PrincipalUIDEQ(p.UID),
		sharedserviceaccount.ServiceIDEQ(serviceID),
	).Only(ctx)
	if err == nil {
		// Tombstones are owned by deletion reconciliation until the backend
		// confirms removal; ordinary user updates must not resurrect them.
		if existing.Status == "Deleted" {
			return 0, nil
		}
		status := "Active"
		if p.Disabled {
			status = "Disabled"
		}
		if existing.ExternalID == externalID && existing.Status == status {
			return 0, nil
		}
		now := nowUTC()
		if _, err := existing.Update().
			SetExternalID(externalID).SetStatus(status).SetLastSyncedAt(now).
			SetUpdatedAt(now).Save(ctx); err != nil {
			return 0, err
		}
		return 0, nil
	}
	if !entIsNotFound(err) {
		return 0, err
	}
	status := "Active"
	if p.Disabled {
		status = "Disabled"
	}
	now := nowUTC()
	// A re-created user with the same subject gets a new principal UID but
	// the same deterministic external ID. Remove stale registry tombstones for
	// that external ID so the new active account is not deleted by an old
	// tombstone in the same reconciliation sweep.
	if _, err := s.client.SharedServiceAccount.Delete().Where(
		sharedserviceaccount.TenantUIDEQ(p.TenantUID),
		sharedserviceaccount.ServiceIDEQ(serviceID),
		sharedserviceaccount.ExternalIDEQ(externalID),
		sharedserviceaccount.StatusEQ("Deleted"),
	).Exec(ctx); err != nil {
		return 0, err
	}
	uid, err := domain.NewUID()
	if err != nil {
		return 0, err
	}
	if _, err := s.client.SharedServiceAccount.Create().
		SetUID(uid).SetTenantUID(p.TenantUID).SetPrincipalUID(p.UID).
		SetServiceID(serviceID).SetExternalID(externalID).SetStatus(status).
		SetLastSyncedAt(now).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
		if entIsConstraint(err) {
			// Concurrent backfills (for example /me and /tokens loaded in
			// parallel on the first portal visit) may race on insert. Reuse the
			// winning row instead of surfacing a conflict to the caller.
			if existing, getErr := s.client.SharedServiceAccount.Query().Where(
				sharedserviceaccount.TenantUIDEQ(p.TenantUID),
				sharedserviceaccount.PrincipalUIDEQ(p.UID),
				sharedserviceaccount.ServiceIDEQ(serviceID),
			).Only(ctx); getErr == nil && !strings.EqualFold(existing.Status, "Deleted") {
				return 0, nil
			}
		}
		return 0, err
	}
	return 1, nil
}

func sharedServiceExternalID(p domain.Principal, serviceID string) string {
	local := strings.TrimSpace(p.Subject)
	if local == "" {
		local = p.UID
	}
	// Deterministic and tenant-isolated; external adapters map this ID to the
	// service-specific JID/account/room namespace.
	return p.TenantUID + ":" + local + "@" + serviceID + ".minicloud"
}

// effectiveRoleAssignmentsForPrincipal resolves direct RBAC assignments plus
// assignments inherited through the principal's effective directory groups,
// mirroring the server authorization path (including legacy assignments keyed
// by group name).
func (s *Store) effectiveRoleAssignmentsForPrincipal(ctx context.Context, tenantUID, principalUID string, effectiveGroups []string) ([]domain.RoleAssignment, error) {
	assignments, err := s.ListRoleAssignmentsFor(ctx, principalUID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, a := range assignments {
		seen[a.UID] = true
	}
	if len(effectiveGroups) == 0 {
		return assignments, nil
	}
	all, err := s.ListRoleAssignments(ctx, tenantUID)
	if err != nil {
		return nil, err
	}
	groupKeys := map[string]bool{}
	for _, raw := range effectiveGroups {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		groupKeys[name] = true
		group, gerr := s.GetGroupByName(ctx, tenantUID, name)
		if gerr == nil {
			groupKeys[group.UID] = true
			continue
		}
		if !errors.Is(gerr, ErrNotFound) {
			return nil, gerr
		}
	}
	for _, a := range all {
		if seen[a.UID] {
			continue
		}
		if groupKeys[a.PrincipalUID] {
			assignments = append(assignments, a)
			seen[a.UID] = true
		}
	}
	return assignments, nil
}

func (s *Store) tenantHasRBACAction(ctx context.Context, tenantUID, principalUID string, effectiveGroups []string, actions ...rbac.Action) (bool, error) {
	assignments, err := s.effectiveRoleAssignmentsForPrincipal(ctx, tenantUID, principalUID, effectiveGroups)
	if err != nil {
		return false, err
	}
	defs, err := s.ListRoleDefinitionsForTenant(ctx, tenantUID)
	if err != nil {
		return false, err
	}
	customRoles := make(map[string][]rbac.Action, len(defs))
	for _, def := range defs {
		perms := make([]rbac.Action, 0, len(def.Permissions))
		for _, perm := range def.Permissions {
			perms = append(perms, rbac.Action(perm))
		}
		customRoles[def.Name] = perms
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: tenantUID}
	for _, action := range actions {
		if rbac.AuthorizeWithRoles(assignments, effectiveGroups, action, scope, customRoles) {
			return true, nil
		}
	}
	return false, nil
}

// isTenantRBACAdmin reports whether the principal effectively holds an
// administrative tenant permission (owner or a custom admin role).
func (s *Store) isTenantRBACAdmin(ctx context.Context, tenantUID, principalUID string, effectiveGroups []string) (bool, error) {
	return s.tenantHasRBACAction(ctx, tenantUID, principalUID, effectiveGroups, rbac.ActionRBACManage, rbac.ActionSettingsManage)
}

func (s *Store) chatRolesForPrincipal(ctx context.Context, tenantUID, principalUID string, effectiveGroups []string) ([]string, error) {
	admin, err := s.tenantHasRBACAction(ctx, tenantUID, principalUID, effectiveGroups, rbac.ActionRBACManage, rbac.ActionSettingsManage, rbac.ActionSharedChatAdmin)
	if err != nil {
		return nil, err
	}
	if !admin {
		roles, roleErr := s.AppRolesForGroups(ctx, tenantUID, ChatManagedClientID, effectiveGroups)
		if roleErr != nil {
			return nil, roleErr
		}
		for _, role := range roles {
			if strings.EqualFold(strings.TrimSpace(role), "admin") {
				admin = true
				break
			}
		}
	}
	if admin {
		return []string{"prosody:admin"}, nil
	}
	return []string{"prosody:registered"}, nil
}

// ListSharedServiceAccounts returns active and disabled accounts for the API
// and status surfaces; deletion tombstones stay hidden until purged.
func (s *Store) ListSharedServiceAccounts(ctx context.Context, tenantUID, serviceID string) ([]domain.SharedServiceAccount, error) {
	return s.listSharedServiceAccounts(ctx, tenantUID, serviceID, false)
}

// ListSharedServiceAccountsAll includes deletion tombstones for asynchronous
// reconciliation while applying the same profile and effective-groups
// enrichment as ListSharedServiceAccounts.
func (s *Store) ListSharedServiceAccountsAll(ctx context.Context, tenantUID, serviceID string) ([]domain.SharedServiceAccount, error) {
	return s.listSharedServiceAccounts(ctx, tenantUID, serviceID, true)
}

func (s *Store) listSharedServiceAccounts(ctx context.Context, tenantUID, serviceID string, includeDeleted bool) ([]domain.SharedServiceAccount, error) {
	q := s.client.SharedServiceAccount.Query().Where(sharedserviceaccount.TenantUIDEQ(tenantUID))
	if strings.TrimSpace(serviceID) != "" {
		q = q.Where(sharedserviceaccount.ServiceIDEQ(strings.TrimSpace(serviceID)))
	}
	if !includeDeleted {
		q = q.Where(sharedserviceaccount.StatusNEQ("Deleted"))
	}
	rows, err := q.Order(sharedserviceaccount.ByPrincipalUID(), sharedserviceaccount.ByServiceID(), sharedserviceaccount.ByUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.SharedServiceAccount, 0, len(rows))
	type profile struct {
		name   string
		email  string
		groups []string
	}
	profiles := make(map[string]profile)
	missing := make(map[string]bool)
	for _, row := range rows {
		account := domain.SharedServiceAccount{
			UID: row.UID, TenantUID: row.TenantUID, PrincipalUID: row.PrincipalUID,
			ServiceID: row.ServiceID, ExternalID: row.ExternalID, Status: row.Status,
			LastError: row.LastError, LastSyncedAt: row.LastSyncedAt,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
			Groups: []string{}, Roles: []string{},
		}
		if !missing[row.PrincipalUID] {
			if cached, ok := profiles[row.PrincipalUID]; ok {
				account.Name, account.Email, account.Groups = cached.name, cached.email, append([]string{}, cached.groups...)
			} else {
				p, err := s.GetPrincipal(ctx, row.PrincipalUID)
				if err != nil {
					if errors.Is(err, ErrNotFound) {
						missing[row.PrincipalUID] = true
						out = append(out, account)
						continue
					}
					return nil, err
				}
				groups, err := s.effectiveGroupsForPrincipal(ctx, row.TenantUID, p)
				if err != nil {
					if errors.Is(err, ErrNotFound) {
						missing[row.PrincipalUID] = true
						out = append(out, account)
						continue
					}
					return nil, err
				}
				if groups == nil {
					groups = []string{}
				}
				profiles[row.PrincipalUID] = profile{name: p.Name, email: p.Email, groups: groups}
				account.Name, account.Email, account.Groups = p.Name, p.Email, append([]string{}, groups...)
			}
		}
		switch row.ServiceID {
		case "git":
			if len(account.Groups) > 0 {
				roles, roleErr := s.AppRolesForGroups(ctx, row.TenantUID, GitManagedClientID, account.Groups)
				if roleErr != nil {
					return nil, roleErr
				}
				if roles != nil {
					account.Roles = roles
				}
			}
		case "chat":
			roles, roleErr := s.chatRolesForPrincipal(ctx, row.TenantUID, row.PrincipalUID, account.Groups)
			if roleErr != nil {
				return nil, roleErr
			}
			if roles != nil {
				account.Roles = roles
			}
		}
		out = append(out, account)
	}
	return out, nil
}

// MarkSharedServiceAccountsDeleted turns a principal's shared-service registry
// rows into deletion tombstones. Rows remain until the backend confirms the
// delete through PurgeSharedServiceAccount.
func (s *Store) MarkSharedServiceAccountsDeleted(ctx context.Context, tenantUID, principalUID string) error {
	tenantUID = strings.TrimSpace(tenantUID)
	principalUID = strings.TrimSpace(principalUID)
	if tenantUID == "" || principalUID == "" {
		return errors.New("store: tenantUID et principalUID requis")
	}
	_, err := s.client.SharedServiceAccount.Update().Where(
		sharedserviceaccount.TenantUIDEQ(tenantUID),
		sharedserviceaccount.PrincipalUIDEQ(principalUID),
	).SetStatus("Deleted").SetUpdatedAt(nowUTC()).Save(ctx)
	return err
}

// PurgeSharedServiceAccount removes a single confirmed account or tombstone.
func (s *Store) PurgeSharedServiceAccount(ctx context.Context, uid string) error {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return errors.New("store: uid de compte partagé requis")
	}
	_, err := s.client.SharedServiceAccount.Delete().
		Where(sharedserviceaccount.UIDEQ(uid)).Exec(ctx)
	return err
}

func (s *Store) enrichSharedServiceAccount(ctx context.Context, row *ent.SharedServiceAccount) (domain.SharedServiceAccount, error) {
	account := domain.SharedServiceAccount{
		UID: row.UID, TenantUID: row.TenantUID, PrincipalUID: row.PrincipalUID,
		ServiceID: row.ServiceID, ExternalID: row.ExternalID, Status: row.Status,
		LastError: row.LastError, LastSyncedAt: row.LastSyncedAt,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		Groups: []string{}, Roles: []string{},
	}
	p, err := s.GetPrincipal(ctx, row.PrincipalUID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			account.Groups = []string{}
			return account, nil
		}
		return domain.SharedServiceAccount{}, err
	}
	groups, err := s.effectiveGroupsForPrincipal(ctx, row.TenantUID, p)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			account.Groups = []string{}
			return account, nil
		}
		return domain.SharedServiceAccount{}, err
	}
	if groups == nil {
		groups = []string{}
	}
	account.Name = p.Name
	account.Email = p.Email
	account.Groups = groups
	switch row.ServiceID {
	case "git":
		if len(groups) > 0 {
			roles, roleErr := s.AppRolesForGroups(ctx, row.TenantUID, GitManagedClientID, groups)
			if roleErr != nil {
				return domain.SharedServiceAccount{}, roleErr
			}
			if roles != nil {
				account.Roles = roles
			}
		}
	case "chat":
		roles, roleErr := s.chatRolesForPrincipal(ctx, row.TenantUID, p.UID, groups)
		if roleErr != nil {
			return domain.SharedServiceAccount{}, roleErr
		}
		if roles != nil {
			account.Roles = roles
		}
	}
	return account, nil
}

func (s *Store) BackfillSharedServiceAccounts(ctx context.Context) (int, error) {
	tenants, err := s.ListTenants(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, tenant := range tenants {
		created, err := s.BackfillSharedServiceAccountsFor(ctx, tenant.UID, "")
		total += created
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// BackfillSharedServiceAccountsFor idempotently backfills missing registry
// rows for one tenant and optionally one service ID.
func (s *Store) BackfillSharedServiceAccountsFor(ctx context.Context, tenantUID, serviceID string) (int, error) {
	tenantUID = strings.TrimSpace(tenantUID)
	if tenantUID == "" {
		return 0, errors.New("store: tenantUID requis")
	}
	serviceID = strings.TrimSpace(serviceID)
	if serviceID != "" {
		known := false
		for _, id := range domain.DefaultSharedServiceIDs {
			if id == serviceID {
				known = true
				break
			}
		}
		if !known {
			return 0, nil
		}
	}
	principals, err := s.ListPrincipals(ctx, tenantUID)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, p := range principals {
		if p.Kind != "user" {
			continue
		}
		if serviceID != "" {
			created, err := s.syncSharedServiceAccountsForPrincipalServiceCount(ctx, p, serviceID)
			total += created
			if err != nil {
				return total, err
			}
			continue
		}
		created, err := s.syncSharedServiceAccountsForPrincipalCount(ctx, p)
		total += created
		if err != nil {
			return total, err
		}
	}
	return total, nil
}
