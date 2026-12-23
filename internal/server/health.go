package server

import (
	"net/http"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

func (s *Server) handleAPIHealth(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	status := "ok"
	components := map[string]any{
		"store":          map[string]any{"status": "ok"},
		"sharedServices": map[string]any{"status": "ok", "services": domain.DefaultSharedServiceIDs},
	}
	if s.deps.Store == nil {
		status = "degraded"
		components["store"] = map[string]any{"status": "unavailable"}
	}
	pkiInfo := map[string]any{"status": "ok"}
	if s.pki == nil {
		pkiInfo["status"] = "unavailable"
	} else if st, err := s.pki.Status(); err != nil {
		pkiInfo["status"] = "degraded"
		pkiInfo["error"] = "pki status unavailable"
	} else {
		pkiInfo["rootNotAfter"] = st.Root.NotAfter
		pkiInfo["intermediateNotAfter"] = st.Intermediate.NotAfter
		pkiInfo["leaves"] = len(st.Leaves)
	}
	components["pki"] = pkiInfo
	accounts := []domain.SharedServiceAccount{}
	if s.deps.Store != nil {
		if list, err := s.deps.Store.ListSharedServiceAccounts(r.Context(), p.TenantUID, ""); err == nil {
			accounts = list
		} else {
			status = "degraded"
			components["sharedServices"] = map[string]any{"status": "degraded", "services": domain.DefaultSharedServiceIDs}
		}
	}
	components["sharedServices"].(map[string]any)["accounts"] = len(accounts)
	writeJSON(w, 200, map[string]any{"status": status, "components": components})
}
