package server

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

func sharedTenantPathRef(ten domain.Tenant) string {
	ref := strings.TrimSpace(ten.Name)
	if ref == "" {
		ref = ten.UID
	}
	return url.PathEscape(ref)
}

func (s *Server) handleSharedServicesAccess(w http.ResponseWriter, r *http.Request) {
	s.registerSharedVPNRoutes()
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	tenantRef := sharedTenantPathRef(ten)
	chatAdmin := s.isChatAdmin(r.Context(), ten.UID, p)
	brokerAdmin := s.isBrokerAdmin(r.Context(), ten.UID, p)
	chatItem := map[string]any{
		"serviceId": "chat",
		"canUse":    s.allowed(p, rbac.ActionSharedChatUse, scope),
		"canAdmin":  chatAdmin,
		"chatAdmin": chatAdmin,
	}
	if chatAdmin {
		chatItem["adminUrl"] = "/api/v1/tenants/" + tenantRef + "/shared-services/chat/admin"
	}
	brokerItem := map[string]any{
		"serviceId":   "broker",
		"canUse":      s.allowed(p, rbac.ActionSharedBrokerUse, scope),
		"canAdmin":    brokerAdmin,
		"brokerAdmin": brokerAdmin,
	}
	if brokerAdmin {
		brokerItem["adminUrl"] = "/api/v1/tenants/" + tenantRef + "/shared-services/broker/sso"
	}
	items := []map[string]any{
		chatItem,
		{"serviceId": "meet", "canCreate": s.allowed(p, rbac.ActionSharedMeetCreate, scope)},
		{"serviceId": "drive", "canUse": s.allowed(p, rbac.ActionSharedDriveUse, scope)},
		{"serviceId": "vpn", "canConnect": s.allowed(p, rbac.ActionSharedVPNConnect, scope), "canManageOwn": s.allowed(p, rbac.ActionSharedVPNConnect, scope)},
		{"serviceId": "git", "canUse": s.allowed(p, rbac.ActionSharedGitUse, scope)},
		{"serviceId": "gotify", "canUse": s.allowed(p, rbac.ActionSharedNotifyUse, scope)},
		{"serviceId": "ntfy", "canUse": s.allowed(p, rbac.ActionSharedNotifyUse, scope)},
		{"serviceId": "dbstudio", "canUse": s.allowed(p, rbac.ActionSharedDBStudioUse, scope)},
		brokerItem,
	}
	writeJSON(w, 200, map[string]any{"items": items, "principalUid": p.UID})
}
