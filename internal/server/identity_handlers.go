package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/philipota/minicloud/internal/domain"
	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

func (s *Server) identityResponse(ctx context.Context, ten domain.Tenant, mi domain.ManagedIdentity, uas []domain.ManagedIdentity) map[string]any {
	items := make([]map[string]any, 0, len(uas))
	for _, ua := range uas {
		items = append(items, userAssignedIdentityResponse(ua))
	}
	return map[string]any{
		"principalId":            mi.PrincipalUID,
		"tenantId":               mi.TenantUID,
		"resourceUid":            mi.ResourceUID,
		"clientId":               mi.ClientID,
		"type":                   mi.Type,
		"createdAt":              mi.CreatedAt,
		"userAssignedIdentities": items,
		"tokenEndpoint":          msipkg.SidecarAuthorityURL,
		"tokenPath":              "/metadata/identity/oauth2/token",
		"identityEndpoint":       msipkg.SidecarAuthorityURL + "/msi/token",
		"identityHeader":         "none",
	}
}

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
	uas, _ := s.deps.Store.ListResourceManagedIdentities(r.Context(), res.UID)
	writeJSON(w, 200, s.identityResponse(r.Context(), ten, mi, uas))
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
	var req struct {
		UserAssignedIdentities []string `json:"userAssignedIdentities"`
		SetUserAssigned        *bool    `json:"setUserAssigned,omitempty"`
	}
	_ = req
	body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<10))
	hasUserAssigned := false
	if len(body) > 0 {
		var parsed struct {
			UserAssignedIdentities []string `json:"userAssignedIdentities"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			writeErr(w, 422, "validation_error", "corps de requête invalide", nil)
			return
		}
		req.UserAssignedIdentities = parsed.UserAssignedIdentities
		hasUserAssigned = true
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
	if hasUserAssigned {
		principalUIDs := make([]string, 0, len(req.UserAssignedIdentities))
		for _, ref := range req.UserAssignedIdentities {
			ua, uerr := s.deps.Store.GetUserAssignedIdentity(r.Context(), ten.UID, ref)
			if errors.Is(uerr, store.ErrNotFound) {
				writeErr(w, 422, "validation_error", "identité user-assigned introuvable: "+ref, nil)
				return
			} else if uerr != nil {
				writeErr(w, 500, "internal_error", uerr.Error(), nil)
				return
			}
			principalUIDs = append(principalUIDs, ua.PrincipalUID)
		}
		if _, err := s.deps.Store.SetResourceManagedIdentities(r.Context(), ten.UID, res.UID, principalUIDs); err != nil {
			writeErr(w, 422, "validation_error", err.Error(), nil)
			return
		}
	}
	if err := s.syncResourceSidecarBundle(r.Context(), ten, res.UID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	uas, _ := s.deps.Store.ListResourceManagedIdentities(r.Context(), res.UID)
	writeJSON(w, 201, s.identityResponse(r.Context(), ten, mi, uas))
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
	_, _ = s.deps.Store.SetResourceManagedIdentities(r.Context(), ten.UID, res.UID, nil)
	s.record(r, p, ten.UID, proj.UID, "identity.delete", res.UID, "resource", "Succeeded", nil)
	writeJSON(w, 204, nil)
}
