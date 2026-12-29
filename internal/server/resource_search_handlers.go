package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

func resourceRBACScope(r domain.Resource) rbac.Scope {
	return rbac.Scope{Type: domain.ScopeResource, TenantUID: r.TenantUID, ProjectUID: r.ProjectUID, ResourceGroupUID: r.GroupUID, ResourceUID: r.UID}
}

func matchesResourceQuery(r domain.Resource, q string) bool {
	if q == "" {
		return true
	}
	parts := []string{r.Name, r.UID, r.ID, r.Provider, r.Type, r.Plan, r.Project, r.ResourceGroup, r.Tenant}
	for k, v := range r.Tags {
		parts = append(parts, k, v)
	}
	return strings.Contains(strings.ToLower(strings.Join(parts, " ")), q)
}

func (s *Server) handleTenantResourcesList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	items, err := s.deps.Store.ListResources(r.Context(), ten.UID, "", "")
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	subRef := strings.TrimSpace(r.URL.Query().Get("subscription"))
	var sub *domain.Subscription
	projectSet := map[string]bool{}
	if subRef != "" {
		found, err := s.deps.Store.GetSubscription(r.Context(), ten.UID, subRef)
		if err != nil {
			writeErr(w, 404, "not_found", "souscription introuvable", nil)
			return
		}
		sub = &found
		projects, _ := s.deps.Store.ListProjectsBySubscription(r.Context(), ten.UID, found.UID)
		for _, proj := range projects {
			projectSet[proj.UID] = true
		}
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	typeFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	out := make([]domain.Resource, 0, len(items))
	for _, res := range items {
		if sub != nil && !projectSet[res.ProjectUID] && res.SubscriptionUID != sub.UID {
			continue
		}
		if typeFilter != "" && strings.ToLower(res.Provider+"/"+res.Type) != typeFilter {
			continue
		}
		if !s.allowed(p, rbac.ActionResourcesRead, resourceRBACScope(res)) {
			continue
		}
		if !matchesResourceQuery(res, q) {
			continue
		}
		out = append(out, redactResourceForAPI(res))
	}
	resp := map[string]any{"items": out, "total": len(out)}
	if sub != nil {
		resp["subscription"] = sub
	}
	writeJSON(w, 200, resp)
}

func (s *Server) tenantResource(w http.ResponseWriter, r *http.Request) (domain.Resource, bool) {
	pr, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != pr.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return domain.Resource{}, false
	}
	res, err := s.deps.Store.GetResource(r.Context(), r.PathValue("uid"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && res.TenantUID != ten.UID) {
		writeErr(w, 404, "not_found", "ressource introuvable", nil)
		return domain.Resource{}, false
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return domain.Resource{}, false
	}
	if s.forbid(w, pr, rbac.ActionResourcesRead, resourceRBACScope(res)) {
		return domain.Resource{}, false
	}
	return res, true
}

func (s *Server) handleTenantResourceGet(w http.ResponseWriter, r *http.Request) {
	res, ok := s.tenantResource(w, r)
	if !ok {
		return
	}
	writeJSON(w, 200, redactResourceForAPI(res))
}

func (s *Server) handleTenantResourceActivity(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	res, ok := s.tenantResource(w, r)
	if !ok {
		return
	}
	ops, _ := s.deps.Store.ListOperations(r.Context(), res.ProjectUID)
	ro := make([]domain.Operation, 0)
	for _, op := range ops {
		if op.TargetUID == res.UID {
			ro = append(ro, op)
		}
	}
	auditEvents := []domain.AuditEvent{}
	if s.allowed(p, rbac.ActionAuditRead, resourceRBACScope(res)) {
		list, _ := s.deps.Store.ListAudit(r.Context(), res.TenantUID, res.ProjectUID, 500)
		for _, ev := range list {
			if ev.TargetUID == res.UID {
				auditEvents = append(auditEvents, ev)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"operations": ro, "audit": auditEvents})
}
