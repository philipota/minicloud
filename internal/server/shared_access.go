package server

import (
	"net/http"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

func (s *Server) handleSharedServicesAccess(w http.ResponseWriter, r *http.Request) {
	s.registerSharedVPNRoutes()
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	items := []map[string]any{
		{"serviceId": "chat", "canUse": s.allowed(p, rbac.ActionSharedChatUse, scope)},
		{"serviceId": "meet", "canCreate": s.allowed(p, rbac.ActionSharedMeetCreate, scope)},
		{"serviceId": "drive", "canUse": s.allowed(p, rbac.ActionSharedDriveUse, scope)},
		{"serviceId": "vpn", "canConnect": s.allowed(p, rbac.ActionSharedVPNConnect, scope), "canManageOwn": s.allowed(p, rbac.ActionSharedVPNConnect, scope)},
		{"serviceId": "git", "canUse": s.allowed(p, rbac.ActionSharedGitUse, scope)},
		{"serviceId": "gotify", "canUse": s.allowed(p, rbac.ActionSharedNotifyUse, scope)},
		{"serviceId": "ntfy", "canUse": s.allowed(p, rbac.ActionSharedNotifyUse, scope)},
		{"serviceId": "dbstudio", "canUse": s.allowed(p, rbac.ActionSharedDBStudioUse, scope)},
		{"serviceId": "broker", "canUse": s.allowed(p, rbac.ActionSharedBrokerUse, scope)},
	}
	writeJSON(w, 200, map[string]any{"items": items, "principalUid": p.UID})
}
