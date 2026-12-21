package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/rbac"
	"github.com/philipota/arp-homelab/cloud/internal/store"
	"github.com/philipota/arp-homelab/cloud/internal/terraform"
)

func (s *Server) serveTerraform(w http.ResponseWriter, r *http.Request, p auth.Principal, scope rbac.Scope, tscope terraform.Scope, filename string) {
	if s.forbid(w, p, rbac.ActionResourcesRead, scope) {
		return
	}
	tscope.IncludeRBAC = s.allowed(p, rbac.ActionRBACManage, scope)
	body, err := terraform.Export(r.Context(), s.deps.Store, tscope)
	if err != nil {
		if strings.Contains(err.Error(), "introuvable") {
			writeErr(w, 404, "not_found", err.Error(), nil)
		} else {
			writeErr(w, 500, "internal_error", err.Error(), nil)
		}
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`.tf"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (s *Server) handleTerraformTenant(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	s.serveTerraform(w, r, p, scope, terraform.Scope{Tenant: ten}, "minicloud-tenant-"+ten.Name)
}
func (s *Server) handleTerraformProject(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, _, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	scope := rbac.Scope{Type: domain.ScopeProject, TenantUID: ten.UID, ProjectUID: proj.UID}
	name := r.PathValue("project")
	s.serveTerraform(w, r, p, scope, terraform.Scope{Tenant: ten, Project: name}, "minicloud-project-"+name)
}
func (s *Server) handleTerraformGroup(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	scope := rbac.Scope{Type: domain.ScopeResourceGroup, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceGroupUID: rg.UID}
	gname := r.PathValue("group")
	s.serveTerraform(w, r, p, scope, terraform.Scope{Tenant: ten, Project: proj.Name, Group: gname}, "minicloud-rg-"+proj.Name+"-"+gname)
}
func (s *Server) handleTerraformResource(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	scope := s.resourceScope(r, ten, proj, rg, res.UID)
	s.serveTerraform(w, r, p, scope, terraform.Scope{Tenant: ten, Project: proj.Name, Group: rg.Name, Provider: res.Provider, Type: res.Type, ResourceName: res.Name}, "minicloud-resource-"+res.Name)
}

var _ = errors.Is
var _ = store.ErrNotFound
