package server

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

func (s *Server) handleRoleCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	var req struct {
		Name        string   `json:"name"`
		Permissions []string `json:"permissions"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	if !domain.ValidName(req.Name) || rbac.ValidRole(req.Name) || len(req.Permissions) == 0 {
		writeErr(w, 422, "validation_error", "nom ou permissions invalides", nil)
		return
	}
	for _, perm := range req.Permissions {
		if !rbac.PermissionForAction(rbac.Action(perm)) {
			writeErr(w, 422, "validation_error", "permission inconnue: "+perm, nil)
			return
		}
	}
	def := domain.RoleDefinition{TenantUID: p.TenantUID, Name: req.Name, Permissions: req.Permissions, BuiltIn: false}
	if err := s.deps.Store.CreateRoleDefinitionForTenant(r.Context(), p.TenantUID, def); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "rôle existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, p.TenantUID, "", "roles.create", def.Name, "role", "Succeeded", map[string]any{"permissions": def.Permissions})
	writeJSON(w, 201, def)
}

func (s *Server) handleRoleUpdate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	name := r.PathValue("name")
	if rbac.ValidRole(name) {
		writeErr(w, 403, "builtin_role", "un rôle intégré ne peut pas être modifié", nil)
		return
	}
	var req struct {
		Permissions []string `json:"permissions"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	if len(req.Permissions) == 0 {
		writeErr(w, 422, "validation_error", "permissions requises", nil)
		return
	}
	for _, perm := range req.Permissions {
		if !rbac.PermissionForAction(rbac.Action(perm)) {
			writeErr(w, 422, "validation_error", "permission inconnue: "+perm, nil)
			return
		}
	}
	def, err := s.deps.Store.UpdateRoleDefinitionForTenant(r.Context(), p.TenantUID, name, req.Permissions)
	if errors.Is(err, store.ErrNotFound) {
		if legacy, derr := s.deps.Store.GetRoleDefinitionForTenant(r.Context(), p.TenantUID, name); derr == nil && legacy.Legacy {
			writeErr(w, 409, "legacy_role", "rôle hérité non modifiable ; recréez-le pour ce tenant", nil)
			return
		}
		writeErr(w, 404, "not_found", "rôle introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, p.TenantUID, "", "roles.update", def.Name, "role", "Succeeded", map[string]any{"permissions": def.Permissions})
	writeJSON(w, 200, def)
}

func (s *Server) handleRoleDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	name := r.PathValue("name")
	if rbac.ValidRole(name) {
		writeErr(w, 403, "builtin_role", "un rôle intégré ne peut pas être supprimé", nil)
		return
	}
	assignments, aerr := s.deps.Store.ListRoleAssignments(r.Context(), p.TenantUID)
	if aerr == nil {
		for _, assignment := range assignments {
			if assignment.Role == name {
				writeErr(w, 409, "conflict", "rôle encore attribué ; retirez ses attributions avant suppression", nil)
				return
			}
		}
	}
	if err := s.deps.Store.DeleteRoleDefinitionForTenant(r.Context(), p.TenantUID, name); errors.Is(err, store.ErrNotFound) {
		if def, derr := s.deps.Store.GetRoleDefinitionForTenant(r.Context(), p.TenantUID, name); derr == nil && def.Legacy {
			writeErr(w, 409, "legacy_role", "rôle hérité non modifiable ; recréez-le pour ce tenant", nil)
			return
		}
		writeErr(w, 404, "not_found", "rôle introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, p.TenantUID, "", "roles.delete", name, "role", "Succeeded", nil)
	writeJSON(w, 204, nil)
}

func (s *Server) handlePrincipalGroupsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	groups, err := s.deps.Store.ListGroups(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	type groupView struct {
		domain.Principal
		Members []domain.Principal `json:"members"`
		Source  string             `json:"source"`
	}
	principals, _ := s.deps.Store.ListPrincipals(r.Context(), ten.UID)
	byUID := make(map[string]domain.Principal, len(principals))
	claimGroups := map[string]bool{}
	for _, principal := range principals {
		byUID[principal.UID] = principal
		if principal.Kind == "group" {
			continue
		}
		for _, name := range principal.Groups {
			claimGroups[strings.TrimSpace(name)] = true
		}
	}
	edges, _ := s.deps.Store.ListGroupMemberEdges(r.Context())
	membersByGroup := map[string][]domain.Principal{}
	for _, edge := range edges {
		if g, ok := byUID[edge.GroupUID]; !ok || g.Kind != "group" {
			continue
		}
		member, ok := byUID[edge.PrincipalUID]
		if !ok {
			continue
		}
		membersByGroup[edge.GroupUID] = append(membersByGroup[edge.GroupUID], member)
	}
	for uid := range membersByGroup {
		sort.Slice(membersByGroup[uid], func(i, j int) bool { return membersByGroup[uid][i].Name < membersByGroup[uid][j].Name })
	}
	window, total := pageSlice(groups, page)
	out := make([]groupView, 0, len(window))
	for _, g := range window {
		members := membersByGroup[g.UID]
		if members == nil {
			members = []domain.Principal{}
		}
		source := "local"
		if claimGroups[g.Name] {
			source = "mixed"
		}
		out = append(out, groupView{Principal: g, Members: members, Source: source})
	}
	resp := map[string]any{"items": out}
	applyPageMeta(resp, page, len(out), total)
	writeJSON(w, 200, resp)
}

func (s *Server) handlePrincipalGroupCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", "nom invalide", nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if !domain.ValidGroupName(req.Name) {
		writeErr(w, 422, "validation_error", "nom invalide", nil)
		return
	}
	g, err := s.deps.Store.CreateGroup(r.Context(), ten.UID, req.Name)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "groupe existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "groups.create", g.UID, "group", "Succeeded", map[string]any{"name": g.Name})
	writeJSON(w, 201, g)
}

func (s *Server) resolveGroup(w http.ResponseWriter, r *http.Request, p interface{}) (interface{}, bool) {
	return nil, false
}

func (s *Server) handlePrincipalGroupDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	g, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || g.Kind != "group" || g.TenantUID != ten.UID {
		writeErr(w, 404, "not_found", "groupe introuvable", nil)
		return
	}
	if err := s.deps.Store.DeletePrincipal(r.Context(), g.UID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "groups.delete", g.UID, "group", "Succeeded", nil)
	writeJSON(w, 204, nil)
}

func (s *Server) handleGroupMembersList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	g, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || g.Kind != "group" || g.TenantUID != ten.UID {
		writeErr(w, 404, "not_found", "groupe introuvable", nil)
		return
	}
	members, err := s.deps.Store.ListGroupMembers(r.Context(), g.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": members})
}

func (s *Server) handleGroupMemberAdd(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	g, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || g.Kind != "group" || g.TenantUID != ten.UID {
		writeErr(w, 404, "not_found", "groupe introuvable", nil)
		return
	}
	var req struct {
		PrincipalUID string `json:"principalUid"`
	}
	if err := decodeJSON(r, &req); err != nil || req.PrincipalUID == "" {
		writeErr(w, 422, "validation_error", "principalUid requis", nil)
		return
	}
	member, err := s.deps.Store.GetPrincipal(r.Context(), req.PrincipalUID)
	if err != nil || member.TenantUID != ten.UID {
		writeErr(w, 404, "not_found", "principal introuvable", nil)
		return
	}
	if err := s.deps.Store.AddGroupMember(r.Context(), g.UID, member.UID); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "membre déjà présent", nil)
		return
	} else if errors.Is(err, store.ErrCycle) {
		writeErr(w, 422, "validation_error", "cycle de groupes interdit", nil)
		return
	} else if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "groups.member.add", g.UID, "group", "Succeeded", map[string]any{"principalUid": member.UID})
	writeJSON(w, 201, map[string]any{"groupUid": g.UID, "principalUid": member.UID})
}

func (s *Server) handleGroupMemberRemove(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	g, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || g.Kind != "group" || g.TenantUID != ten.UID {
		writeErr(w, 404, "not_found", "groupe introuvable", nil)
		return
	}
	if err := s.deps.Store.RemoveGroupMember(r.Context(), g.UID, r.PathValue("principalUid")); errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "membre introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "groups.member.remove", g.UID, "group", "Succeeded", map[string]any{"principalUid": r.PathValue("principalUid")})
	writeJSON(w, 204, nil)
}
