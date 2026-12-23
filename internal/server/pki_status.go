package server

import (
	"net/http"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

func (s *Server) handlePKIStatus(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	if s.pki == nil {
		writeErr(w, 503, "unavailable", "PKI interne indisponible", nil)
		return
	}
	status, err := s.pki.Status()
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, status)
}
