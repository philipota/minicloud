package server

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/sharedservices"
)

// handleSharedDriveSSO redirects an authorized user to the native OIDC entry
// point of the tenant's MiniCloud Drive endpoint. The target application then
// starts the standard MiniCloud Identity flow, reusing the portal session.
func (s *Server) handleSharedDriveSSO(w http.ResponseWriter, r *http.Request) {
	s.handleSharedNativeServiceSSO(w, r, sharedservices.ServiceDrive)
}

// handleSharedGitSSO redirects an authorized user to the native OIDC entry
// point of the tenant's MiniCloud Git (Forgejo) endpoint.
func (s *Server) handleSharedGitSSO(w http.ResponseWriter, r *http.Request) {
	s.handleSharedNativeServiceSSO(w, r, sharedservices.ServiceGit)
}

func (s *Server) handleSharedNativeServiceSSO(w http.ResponseWriter, r *http.Request, serviceID string) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, http.StatusForbidden, "forbidden", "seuls les utilisateurs actifs peuvent utiliser ce SSO", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, http.StatusNotFound, "not_found", "tenant introuvable", nil)
		return
	}
	var action rbac.Action
	var nativePath string
	switch serviceID {
	case sharedservices.ServiceDrive:
		action = rbac.ActionSharedDriveUse
		nativePath = "/api/auth/oidc/login"
	case sharedservices.ServiceGit:
		action = rbac.ActionSharedGitUse
		nativePath = "/user/oauth2/minicloud"
	default:
		writeErr(w, http.StatusNotFound, "not_found", "service partagé introuvable", nil)
		return
	}
	if s.forbid(w, p, action, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	endpoint := strings.TrimRight(strings.TrimSpace(s.sharedServiceBaseURL(r.Context(), ten.UID, serviceID)), "/")
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "service partagé non configuré ou sans endpoint", nil)
		return
	}
	target := endpoint + nativePath
	s.record(r, p, ten.UID, "", "shared."+serviceID+".sso", p.UID, "user", "Succeeded", map[string]any{
		"principalUid": p.UID, "serviceId": serviceID,
	})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, target, http.StatusFound)
}
