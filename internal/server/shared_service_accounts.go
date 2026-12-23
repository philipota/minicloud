package server

import (
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

func (s *Server) handleSharedServiceAccountsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	serviceID := strings.TrimSpace(r.PathValue("service"))
	known := false
	for _, id := range domain.DefaultSharedServiceIDs {
		if id == serviceID {
			known = true
			break
		}
	}
	if !known {
		writeErr(w, 404, "not_found", "service partagé introuvable", nil)
		return
	}
	accounts, err := s.deps.Store.ListSharedServiceAccounts(r.Context(), ten.UID, serviceID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"service": serviceID, "items": accounts})
}
