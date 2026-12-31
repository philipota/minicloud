package server

import (
	"context"
	"net/http"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

// authzContext snapshots the RBAC data needed to authorize a principal across
// many scopes (for example every resource in a list response). Loading it once
// per request avoids re-querying assignments, groups and custom roles per item.
type authzContext struct {
	principal   auth.Principal
	disabled    bool
	assignments []domain.RoleAssignment
	customRoles map[string][]rbac.Action
}

func (s *Server) loadAuthz(ctx context.Context, p auth.Principal) *authzContext {
	az := &authzContext{principal: p, customRoles: map[string][]rbac.Action{}}
	if s == nil || s.deps.Store == nil {
		az.disabled = true
		return az
	}
	if pr, err := s.deps.Store.GetPrincipal(ctx, p.UID); err != nil || pr.Disabled {
		az.disabled = true
		return az
	}
	assignments, err := s.deps.Store.ListRoleAssignmentsFor(ctx, p.UID)
	if err != nil {
		az.disabled = true
		return az
	}
	seen := map[string]bool{}
	for _, a := range assignments {
		seen[a.UID] = true
	}
	addAssignments := func(uid string) {
		list, _ := s.deps.Store.ListRoleAssignmentsFor(ctx, uid)
		for _, a := range list {
			if !seen[a.UID] {
				assignments = append(assignments, a)
				seen[a.UID] = true
			}
		}
	}
	effectiveGroups, gerr := s.deps.Store.EffectiveGroups(ctx, p.TenantUID, p.UID)
	if gerr != nil {
		effectiveGroups = p.Groups
	}
	var legacyAssignments []domain.RoleAssignment
	legacyLoaded := false
	for _, g := range effectiveGroups {
		if local, err := s.deps.Store.GetGroupByName(ctx, p.TenantUID, g); err == nil {
			addAssignments(local.UID)
		}
		if !legacyLoaded {
			legacyAssignments, _ = s.deps.Store.ListRoleAssignments(ctx, p.TenantUID)
			legacyLoaded = true
		}
		for _, a := range legacyAssignments {
			if a.PrincipalUID == g && !seen[a.UID] {
				assignments = append(assignments, a)
				seen[a.UID] = true
			}
		}
	}
	if defs, err := s.deps.Store.ListRoleDefinitionsForTenant(ctx, p.TenantUID); err == nil {
		for _, d := range defs {
			perms := make([]rbac.Action, 0, len(d.Permissions))
			for _, perm := range d.Permissions {
				perms = append(perms, rbac.Action(perm))
			}
			az.customRoles[d.Name] = perms
		}
	}
	az.assignments = assignments
	return az
}

func (a *authzContext) can(action rbac.Action, scope rbac.Scope) bool {
	if a == nil || a.disabled {
		return false
	}
	p := a.principal
	if p.Kind == "managed_identity" && rbac.IsForbiddenForManagedIdentity(action) {
		return false
	}
	if p.ClientID != "" && p.Kind != "managed_identity" && !auth.ScopeAllowsAction(p.Scopes, string(action)) {
		return false
	}
	return rbac.AuthorizeWithRoles(a.assignments, p.Groups, action, scope, a.customRoles)
}

// allowsUserActionScope applies the same principal-kind and OAuth token scope
// checks as can without requiring an RBAC assignment. It is used for
// application-role admin paths (for example Chat/Broker app role admin), which
// must never bypass the user-only rule or a narrowly scoped access token.
func (a *authzContext) allowsUserActionScope(action rbac.Action) bool {
	if a == nil || a.disabled {
		return false
	}
	p := a.principal
	if p.Kind != "user" {
		return false
	}
	if p.ClientID != "" && !auth.ScopeAllowsAction(p.Scopes, string(action)) {
		return false
	}
	return true
}

// canKeyVaultSecret checks an explicit vault/secret binding for the named secret
// only. Vault-wide grants are not considered here.
func (a *authzContext) canKeyVaultSecret(action rbac.Action, tenantUID, vaultUID, secret string) bool {
	if a == nil || a.disabled {
		return false
	}
	p := a.principal
	if p.Kind == "managed_identity" && rbac.IsForbiddenForManagedIdentity(action) {
		return false
	}
	if p.ClientID != "" && p.Kind != "managed_identity" && !auth.ScopeAllowsAction(p.Scopes, string(action)) {
		return false
	}
	return rbac.AuthorizeKeyVaultSecret(a.assignments, action, tenantUID, vaultUID, secret, a.customRoles)
}

func (s *Server) forbidWithAuthz(w http.ResponseWriter, az *authzContext, action rbac.Action, scope rbac.Scope) bool {
	if az.can(action, scope) {
		return false
	}
	writeErr(w, 403, "forbidden", "permission refusée", nil)
	return true
}

// allowedBatch is kept as a convenience wrapper for handlers that already hold
// a request-scoped authorization snapshot.
func (s *Server) allowedBatch(az *authzContext, action rbac.Action, scope rbac.Scope) bool {
	return az.can(action, scope)
}
