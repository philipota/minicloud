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
	if serviceID == "broker" {
		if !s.isBrokerAdmin(r.Context(), ten.UID, p) {
			writeErr(w, http.StatusForbidden, "forbidden", "administration Message Broker requise", nil)
			return
		}
	} else if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	accounts, err := s.deps.Store.ListSharedServiceAccounts(r.Context(), ten.UID, serviceID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	window, total := pageSlice(accounts, page)
	resp := map[string]any{"service": serviceID, "items": window}
	applyPageMeta(resp, page, len(window), total)
	writeJSON(w, 200, resp)
}
