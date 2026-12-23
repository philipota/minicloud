package server

import (
	"errors"
	"net/http"

	"github.com/philipota/minicloud/internal/domain"
	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

func (s *Server) handleIdentityGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	mi, err := s.deps.Store.GetManagedIdentityByResource(r.Context(), res.UID)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "identité managée absente", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{
		"principalId":    mi.PrincipalUID,
		"tenantId":       mi.TenantUID,
		"resourceUid":    mi.ResourceUID,
		"clientId":       mi.ClientID,
		"type":           mi.Type,
		"createdAt":      mi.CreatedAt,
		"tokenEndpoint":  msipkg.SidecarAuthorityURL,
		"tokenPath":      "/metadata/identity/oauth2/token",
		"identityHeader": "none",
	})
}

func (s *Server) handleIdentityEnable(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesWrite, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	var mi domain.ManagedIdentity
	if existing, err := s.deps.Store.GetManagedIdentityByResource(r.Context(), res.UID); err == nil {
		mi = existing
	} else {
		var err error
		mi, _, err = s.deps.Store.CreateManagedIdentity(r.Context(), ten.UID, res.UID, res.Name)
		if errors.Is(err, store.ErrConflict) {
			existing, gerr := s.deps.Store.GetManagedIdentityByResource(r.Context(), res.UID)
			if gerr != nil {
				writeErr(w, 500, "internal_error", gerr.Error(), nil)
				return
			}
			mi = existing
		} else if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		} else {
			s.record(r, p, ten.UID, proj.UID, "identity.enable", res.UID, "resource", "Succeeded", map[string]any{"principalId": mi.PrincipalUID})
		}
	}
	if _, err := s.ensureManagedIdentityCertificate(r.Context(), mi); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 201, map[string]any{
		"principalId":    mi.PrincipalUID,
		"tenantId":       mi.TenantUID,
		"resourceUid":    mi.ResourceUID,
		"clientId":       mi.ClientID,
		"type":           mi.Type,
		"createdAt":      mi.CreatedAt,
		"tokenEndpoint":  msipkg.SidecarAuthorityURL,
		"tokenPath":      "/metadata/identity/oauth2/token",
		"identityHeader": "none",
	})
}

func (s *Server) handleIdentityDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesDelete, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	if err := s.removeManagedIdentityCertificate(res.UID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if err := s.deps.Store.DeleteManagedIdentityByResource(r.Context(), res.UID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "identity.delete", res.UID, "resource", "Succeeded", nil)
	writeJSON(w, 204, nil)
}
