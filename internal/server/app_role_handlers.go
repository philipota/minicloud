package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

func (s *Server) appRolesFor(ctx context.Context, tenantUID, clientID, principalUID string) ([]string, error) {
	if clientID == "" {
		return []string{}, nil
	}
	groups, err := s.deps.Store.EffectiveGroups(ctx, tenantUID, principalUID)
	if err != nil {
		return nil, err
	}
	return s.deps.Store.AppRolesForGroups(ctx, tenantUID, clientID, groups)
}

// effectiveApplicationRoles resolves the application roles granted to a
// principal through its effective directory groups. It is the single helper
// shared by OIDC claims and server-side service administration gating.
func (s *Server) effectiveApplicationRoles(ctx context.Context, tenantUID, clientID string, principal auth.Principal) ([]string, error) {
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(principal.UID) == "" {
		return []string{}, nil
	}
	return s.appRolesFor(ctx, tenantUID, clientID, principal.UID)
}

func hasApplicationRole(roles []string, role string) bool {
	wanted := strings.ToLower(strings.TrimSpace(role))
	if wanted == "" {
		return false
	}
	for _, current := range roles {
		if strings.ToLower(strings.TrimSpace(current)) == wanted {
			return true
		}
	}
	return false
}

func (s *Server) hasEffectiveApplicationRole(ctx context.Context, tenantUID, clientID string, principal auth.Principal, role string) bool {
	roles, err := s.effectiveApplicationRoles(ctx, tenantUID, clientID, principal)
	return err == nil && hasApplicationRole(roles, role)
}

func (s *Server) principalHasTenantAction(ctx context.Context, tenantUID string, principal auth.Principal, action rbac.Action) bool {
	if principal.Kind != "user" || strings.TrimSpace(tenantUID) == "" {
		return false
	}
	az := s.loadAuthz(ctx, principal)
	return az.can(action, rbac.Scope{Type: domain.ScopeTenant, TenantUID: tenantUID})
}

func (s *Server) serviceAdminAllowed(ctx context.Context, tenantUID string, principal auth.Principal, appClientID string, appAction rbac.Action, rbacActions ...rbac.Action) bool {
	if principal.Kind != "user" || strings.TrimSpace(tenantUID) == "" {
		return false
	}
	az := s.loadAuthz(ctx, principal)
	if az == nil || az.disabled {
		return false
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: tenantUID}
	for _, action := range rbacActions {
		if az.can(action, scope) {
			return true
		}
	}
	if !az.allowsUserActionScope(appAction) {
		return false
	}
	return s.hasEffectiveApplicationRole(ctx, tenantUID, appClientID, principal, "admin")
}

// isBrokerAdmin reports whether the caller may use the Artemis administration
// console. Global owner/custom “shared/broker/admin“ grants or a broker
// application “admin“ role mapping are accepted only for active users; an
// OAuth access token must carry a scope allowing shared/broker/admin and
// service principals/managed identities are always refused.
func (s *Server) isBrokerAdmin(ctx context.Context, tenantUID string, principal auth.Principal) bool {
	return s.serviceAdminAllowed(ctx, tenantUID, principal, store.BrokerManagedClientID, rbac.ActionSharedBrokerAdmin, rbac.ActionSharedBrokerAdmin)
}

// isChatAdmin reports whether the caller may use the Snikket administration
// entry point. Tenant administrators (rbac/manage or settings/manage),
// explicit shared/chat/admin grants and Chat application admin mappings are
// accepted only for active users; an OAuth access token must carry a scope
// allowing the corresponding admin action and service principals/managed
// identities are always refused.
func (s *Server) isChatAdmin(ctx context.Context, tenantUID string, principal auth.Principal) bool {
	return s.serviceAdminAllowed(ctx, tenantUID, principal, store.ChatManagedClientID, rbac.ActionSharedChatAdmin, rbac.ActionRBACManage, rbac.ActionSettingsManage, rbac.ActionSharedChatAdmin)
}

var appRoleRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)

func validAppRole(role string) bool { return appRoleRE.MatchString(role) }

func validMappingGroup(group string) bool {
	return group != "" && len(group) <= 128 && !strings.ContainsAny(group, "/\r\n\t")
}

func (s *Server) applicationForRequest(w http.ResponseWriter, r *http.Request, action rbac.Action) (domain.Tenant, domain.OAuthClient, bool) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return domain.Tenant{}, domain.OAuthClient{}, false
	}
	if s.forbid(w, p, action, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return domain.Tenant{}, domain.OAuthClient{}, false
	}
	clientID := strings.TrimSpace(r.PathValue("clientId"))
	if clientID == "minicloud-portal" {
		_, _ = s.deps.Store.EnsurePortalClient(r.Context(), ten.UID)
	}
	if clientID == "minicloud-cli" {
		_, _ = s.deps.Store.EnsureCLIClient(r.Context(), ten.UID)
	}
	if clientID == store.GitManagedClientID {
		_, _ = s.deps.Store.EnsureGitClient(r.Context(), ten.UID)
	}
	if clientID == store.MeetManagedClientID {
		redirect := ""
		if s.sharedMeetState() != nil && strings.TrimSpace(s.cfg.PublicURL) != "" {
			redirect = strings.TrimRight(s.cfg.PublicURL, "/") + "/auth/meet/callback"
		}
		_, _ = s.deps.Store.EnsureMeetClient(r.Context(), ten.UID, redirect)
	}
	if clientID == store.ChatManagedClientID {
		_, _ = s.deps.Store.EnsureChatClient(r.Context(), ten.UID)
	}
	if clientID == store.BrokerManagedClientID {
		_, _ = s.deps.Store.EnsureBrokerClient(r.Context(), ten.UID)
	}
	client, err := s.deps.Store.GetOAuthClient(r.Context(), ten.UID, clientID)
	if err != nil {
		writeErr(w, 404, "not_found", "application introuvable", nil)
		return domain.Tenant{}, domain.OAuthClient{}, false
	}
	return ten, client, true
}

func (s *Server) handleApplicationRolesList(w http.ResponseWriter, r *http.Request) {
	ten, client, ok := s.applicationForRequest(w, r, rbac.ActionSettingsRead)
	if !ok {
		return
	}
	roles, err := s.deps.Store.ListAppRoles(r.Context(), ten.UID, client.ClientID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": roles})
}

func (s *Server) handleApplicationRoleCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, client, ok := s.applicationForRequest(w, r, rbac.ActionRBACManage)
	if !ok {
		return
	}
	var req struct {
		Role        string `json:"role"`
		Description string `json:"description"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	req.Role = strings.TrimSpace(req.Role)
	req.Description = strings.TrimSpace(req.Description)
	if !validAppRole(req.Role) || len(req.Description) > 256 {
		writeErr(w, 422, "validation_error", "rôle invalide", nil)
		return
	}
	if err := s.deps.Store.CreateAppRole(r.Context(), ten.UID, client.ClientID, req.Role, req.Description); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "rôle existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	role := domain.AppRole{Role: req.Role, Description: req.Description}
	s.record(r, p, ten.UID, "", "applications.roles.create", client.ClientID, "application", "Succeeded", map[string]any{"role": role.Role})
	writeJSON(w, 201, role)
}

func (s *Server) handleApplicationRoleDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, client, ok := s.applicationForRequest(w, r, rbac.ActionRBACManage)
	if !ok {
		return
	}
	role := strings.TrimSpace(r.PathValue("role"))
	if err := s.deps.Store.DeleteAppRole(r.Context(), ten.UID, client.ClientID, role); errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "rôle introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "applications.roles.delete", client.ClientID, "application", "Succeeded", map[string]any{"role": role})
	writeJSON(w, 204, nil)
}

func (s *Server) handleApplicationMappingsList(w http.ResponseWriter, r *http.Request) {
	ten, client, ok := s.applicationForRequest(w, r, rbac.ActionSettingsRead)
	if !ok {
		return
	}
	items, err := s.deps.Store.ListAppRoleMappings(r.Context(), ten.UID, client.ClientID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) handleApplicationMappingCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, client, ok := s.applicationForRequest(w, r, rbac.ActionRBACManage)
	if !ok {
		return
	}
	var req struct {
		Group string `json:"group"`
		Role  string `json:"role"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	req.Group = strings.TrimSpace(req.Group)
	req.Role = strings.TrimSpace(req.Role)
	if !validMappingGroup(req.Group) || !validAppRole(req.Role) {
		writeErr(w, 422, "validation_error", "groupe ou rôle invalide", nil)
		return
	}
	if err := s.deps.Store.CreateAppRoleMapping(r.Context(), ten.UID, client.ClientID, req.Group, req.Role); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "mapping existant", nil)
		return
	} else if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 422, "validation_error", "rôle d'application inexistant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	mapping := domain.AppRoleMapping{Group: req.Group, Role: req.Role}
	s.record(r, p, ten.UID, "", "applications.roleMappings.create", client.ClientID, "application", "Succeeded", map[string]any{"group": mapping.Group, "role": mapping.Role})
	writeJSON(w, 201, mapping)
}

func (s *Server) handleApplicationMappingDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, client, ok := s.applicationForRequest(w, r, rbac.ActionRBACManage)
	if !ok {
		return
	}
	group := strings.TrimSpace(r.PathValue("group"))
	role := strings.TrimSpace(r.PathValue("role"))
	if err := s.deps.Store.DeleteAppRoleMapping(r.Context(), ten.UID, client.ClientID, group, role); errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "mapping introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "applications.roleMappings.delete", client.ClientID, "application", "Succeeded", map[string]any{"group": group, "role": role})
	writeJSON(w, 204, nil)
}
