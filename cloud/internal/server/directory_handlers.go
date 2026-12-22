package server

import (
	"net/http"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/rbac"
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
	all, err := s.deps.Store.ListPrincipals(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	out := make([]principalSummary, 0, len(all))
	for _, item := range all {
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
	writeJSON(w, 200, map[string]any{"items": out})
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
	list, err := s.deps.Store.ListManagedIdentities(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	out := make([]managedIdentityView, 0, len(list))
	for _, mi := range list {
		principal, _ := s.deps.Store.GetPrincipal(r.Context(), mi.PrincipalUID)
		resourceName := ""
		if res, err := s.deps.Store.GetResource(r.Context(), mi.ResourceUID); err == nil {
			resourceName = res.Name
		}
		groups, _ := s.deps.Store.EffectiveGroups(r.Context(), ten.UID, mi.PrincipalUID)
		if groups == nil {
			groups = []string{}
		}
		assignments, _ := s.deps.Store.ListRoleAssignmentsFor(r.Context(), mi.PrincipalUID)
		if assignments == nil {
			assignments = []domain.RoleAssignment{}
		}
		out = append(out, managedIdentityView{
			PrincipalID: mi.PrincipalUID, TenantID: mi.TenantUID, ResourceUID: mi.ResourceUID,
			ResourceName: resourceName, ClientID: mi.ClientID, Name: principal.Name,
			Groups: groups, RoleAssignments: assignments,
		})
	}
	writeJSON(w, 200, map[string]any{"items": out})
}
