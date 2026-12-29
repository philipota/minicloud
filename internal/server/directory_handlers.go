package server

import (
	"net/http"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

type principalSummary struct {
	UID         string `json:"uid"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Email       string `json:"email,omitempty"`
	Description string `json:"description,omitempty"`
}

type managedIdentityView struct {
	PrincipalID     string                  `json:"principalId"`
	TenantID        string                  `json:"tenantId"`
	ResourceUID     string                  `json:"resourceUid"`
	ResourceName    string                  `json:"resourceName"`
	ClientID        string                  `json:"clientId"`
	Name            string                  `json:"name"`
	Groups          []string                `json:"groups"`
	RoleAssignments []domain.RoleAssignment `json:"roleAssignments"`
}

func (s *Server) handleDirectoryPrincipalsList(w http.ResponseWriter, r *http.Request) {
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
	all, err := s.deps.Store.ListPrincipals(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	window, total := pageSlice(all, page)
	out := make([]principalSummary, 0, len(window))
	for _, item := range window {
		summary := principalSummary{UID: item.UID, Kind: item.Kind, Name: item.Name, Email: item.Email}
		switch item.Kind {
		case "group":
			summary.Description = "groupe"
		case "service_principal":
			summary.Description = "service principal"
		case "managed_identity":
			summary.Description = "identité managée"
		}
		out = append(out, summary)
	}
	resp := map[string]any{"items": out}
	applyPageMeta(resp, page, len(out), total)
	writeJSON(w, 200, resp)
}

func (s *Server) handleManagedIdentitiesList(w http.ResponseWriter, r *http.Request) {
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
	list, err := s.deps.Store.ListManagedIdentities(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	window, total := pageSlice(list, page)
	// Batch-load principals, resources, assignments and group edges once.
	allPrincipals, err := s.deps.Store.ListPrincipals(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	batch, err := s.loadDirectoryBatch(r.Context(), ten.UID, allPrincipals)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	resources, err := s.deps.Store.ListResources(r.Context(), ten.UID, "", "")
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	resourceNames := make(map[string]string, len(resources))
	for _, res := range resources {
		resourceNames[res.UID] = res.Name
	}
	assignments, err := s.deps.Store.ListRoleAssignments(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	assignmentsByPrincipal := map[string][]domain.RoleAssignment{}
	for _, a := range assignments {
		assignmentsByPrincipal[a.PrincipalUID] = append(assignmentsByPrincipal[a.PrincipalUID], a)
	}
	out := make([]managedIdentityView, 0, len(window))
	for _, mi := range window {
		principal := batch.principals[mi.PrincipalUID]
		groups := batch.effectiveGroups(principal)
		if groups == nil {
			groups = []string{}
		}
		direct := assignmentsByPrincipal[mi.PrincipalUID]
		if direct == nil {
			direct = []domain.RoleAssignment{}
		}
		out = append(out, managedIdentityView{
			PrincipalID: mi.PrincipalUID, TenantID: mi.TenantUID, ResourceUID: mi.ResourceUID,
			ResourceName: resourceNames[mi.ResourceUID], ClientID: mi.ClientID, Name: principal.Name,
			Groups: groups, RoleAssignments: direct,
		})
	}
	resp := map[string]any{"items": out}
	applyPageMeta(resp, page, len(out), total)
	writeJSON(w, 200, resp)
}
