package server

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/registry"
)

func (s *Server) registryTokens() (*registry.TokenService, error) {
	if s == nil || strings.TrimSpace(s.cfg.StateDir) == "" {
		return nil, errors.New("state dir requis pour les jetons registry")
	}
	s.builtinMu.Lock()
	defer s.builtinMu.Unlock()
	if s.registryTokenSvc != nil {
		return s.registryTokenSvc, nil
	}
	signer, err := registry.LoadOrCreateSigner(filepath.Join(s.cfg.StateDir, "registry"))
	if err != nil {
		return nil, err
	}
	s.registryTokenSvc = &registry.TokenService{Signer: signer, Issuer: "minicloud", TTL: 5 * time.Minute}
	return s.registryTokenSvc, nil
}

func (s *Server) handleRegistryToken(w http.ResponseWriter, r *http.Request) {
	clientID, secret, ok := r.BasicAuth()
	if !ok {
		var body struct {
			ClientID     string `json:"clientId"`
			ClientSecret string `json:"clientSecret"`
		}
		if decodeJSON(r, &body) == nil && body.ClientID != "" {
			clientID, secret, ok = body.ClientID, body.ClientSecret, true
		}
	}
	if !ok || strings.TrimSpace(clientID) == "" {
		w.Header().Set("WWW-Authenticate", `Basic realm="minicloud-registry"`)
		writeErr(w, http.StatusUnauthorized, "invalid_client", "identifiants requis", nil)
		return
	}
	p, err := auth.AuthenticateServicePrincipal(r.Context(), s.deps.Store, clientID, secret)
	var ciAccess []registry.Access
	if err != nil {
		// A CI build exchanges its short-lived CI policy JWT for a scoped
		// OCI push/pull token through the standard distribution realm.
		svc, serr := s.registryTokens()
		if serr == nil {
			if claims, verr := registry.VerifyToken(svc.Signer, secret, "minicloud-registry", time.Now().UTC()); verr == nil && strings.HasPrefix(claims.Subject, "ci:") {
				p = auth.Principal{UID: claims.Subject, Kind: "ci"}
				ciAccess = claims.Access
				err = nil
			}
		}
	}
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Basic realm="minicloud-registry"`)
		writeErr(w, http.StatusUnauthorized, "invalid_client", "identifiants invalides", nil)
		return
	}
	pathTenant := strings.TrimSpace(r.PathValue("tenant"))
	if pathTenant == "" && p.TenantUID == "" && ciAccess != nil {
		for _, rawScope := range r.URL.Query()["scope"] {
			for _, part := range strings.Fields(rawScope) {
				if access, serr := registry.ParseScope(part); serr == nil {
					if tenantName, _, ok := strings.Cut(access.Name, "/"); ok && strings.TrimSpace(tenantName) != "" {
						pathTenant = strings.TrimSpace(tenantName)
						break
					}
				}
			}
			if pathTenant != "" {
				break
			}
		}
	}
	tenants, err := s.deps.Store.ListTenants(r.Context())
	if err != nil {
		writeErr(w, 500, "internal_error", "erreur interne", nil)
		return
	}
	var ten *domain.Tenant
	for i := range tenants {
		if pathTenant == "" {
			if tenants[i].UID == p.TenantUID {
				ten = &tenants[i]
				break
			}
			continue
		}
		if tenants[i].UID == pathTenant || tenants[i].Name == pathTenant {
			ten = &tenants[i]
			break
		}
	}
	if ten == nil {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if p.TenantUID != "" && p.TenantUID != ten.UID {
		writeErr(w, 403, "forbidden", "identité d'un autre tenant", nil)
		return
	}
	projects, err := s.deps.Store.ListProjects(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "erreur interne", nil)
		return
	}
	authz := s.loadAuthz(r.Context(), p)
	requested := r.URL.Query()["scope"]
	var granted []registry.Access
	for _, rawScope := range requested {
		for _, part := range strings.Fields(rawScope) {
			access, err := registry.ParseScope(part)
			if err != nil {
				writeErr(w, 400, "invalid_scope", "scope OCI invalide", nil)
				return
			}
			segments := strings.Split(access.Name, "/")
			if len(segments) != 3 || segments[0] != ten.Name {
				continue
			}
			var proj *domain.Project
			for i := range projects {
				if projects[i].Name == segments[1] || projects[i].UID == segments[1] {
					proj = &projects[i]
					break
				}
			}
			if proj == nil {
				continue
			}
			if _, err := registry.ValidateRepository(access.Name, ten.Name, proj.Name); err != nil {
				continue
			}
			scope := rbac.Scope{Type: domain.ScopeProject, TenantUID: ten.UID, ProjectUID: proj.UID}
			var allowed []string
			for _, action := range access.Actions {
				if ciAccess != nil {
					grantedByCI := false
					for _, original := range ciAccess {
						if original.Type == "repository" && original.Name == access.Name {
							for _, originalAction := range original.Actions {
								if originalAction == action || originalAction == "*" {
									grantedByCI = true
								}
							}
						}
					}
					if grantedByCI {
						allowed = append(allowed, action)
					}
					continue
				}
				rbacAction := rbac.ActionRegistryPull
				if action == "push" {
					rbacAction = rbac.ActionRegistryPush
				}
				if authz.can(rbacAction, scope) {
					allowed = append(allowed, action)
				}
			}
			if len(allowed) > 0 {
				granted = append(granted, registry.Access{Type: "repository", Name: access.Name, Actions: allowed})
			}
		}
	}
	if len(requested) > 0 && len(granted) == 0 {
		writeErr(w, 403, "forbidden", "permission registry requise", nil)
		return
	}
	svc, err := s.registryTokens()
	if err != nil {
		writeErr(w, 503, "unavailable", "jetons registry indisponibles", nil)
		return
	}
	allowedAudience := "registry." + strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s.cfg.InternalDomain)), ".")
	if allowedAudience == "registry." {
		allowedAudience = "registry.home.lab"
	}
	if dep, derr := registry.LoadDeployment(s.cfg.StateDir); derr == nil && strings.TrimSpace(dep.Service) != "" {
		allowedAudience = strings.TrimSpace(dep.Service)
	}
	audience := strings.TrimSpace(r.URL.Query().Get("service"))
	if audience == "" {
		audience = allowedAudience
	}
	if !strings.EqualFold(audience, allowedAudience) {
		writeErr(w, 400, "invalid_target", "service registry invalide", nil)
		return
	}
	token, exp, err := svc.Issue(p.UID, audience, granted)
	if err != nil {
		writeErr(w, 500, "internal_error", "émission impossible", nil)
		return
	}
	s.record(r, p, ten.UID, "", "registry.token.issue", "", "registry", "Succeeded", map[string]any{"scopes": len(granted), "audience": audience})
	writeJSON(w, 200, map[string]any{
		"token": token, "access_token": token, "expires_in": int(time.Until(exp).Seconds()),
		"issued_at": time.Now().UTC().Format(time.RFC3339),
	})
}
