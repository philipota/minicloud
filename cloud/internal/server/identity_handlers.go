package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/rbac"
	"github.com/philipota/arp-homelab/cloud/internal/store"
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
	writeJSON(w, 200, mi)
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
	if existing, err := s.deps.Store.GetManagedIdentityByResource(r.Context(), res.UID); err == nil {
		writeJSON(w, 200, existing)
		return
	}
	rawKey, hash, err := auth.NewManagedIdentityKey()
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	mi, _, err := s.deps.Store.CreateManagedIdentity(r.Context(), ten.UID, res.UID, res.Name, hash)
	if errors.Is(err, store.ErrConflict) {
		existing, gerr := s.deps.Store.GetManagedIdentityByResource(r.Context(), res.UID)
		if gerr != nil {
			writeErr(w, 500, "internal_error", gerr.Error(), nil)
			return
		}
		writeJSON(w, 200, existing)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "identity.enable", res.UID, "resource", "Succeeded", map[string]any{"principalId": mi.PrincipalUID})
	writeJSON(w, 201, map[string]any{
		"principalId": mi.PrincipalUID, "tenantId": mi.TenantUID, "resourceUid": mi.ResourceUID,
		"clientId": mi.ClientID, "type": mi.Type, "createdAt": mi.CreatedAt,
		"identityKey":   rawKey,
		"tokenEndpoint": "/api/v1/identity/token",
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
	if err := s.deps.Store.DeleteManagedIdentityByResource(r.Context(), res.UID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "identity.delete", res.UID, "resource", "Succeeded", nil)
	writeJSON(w, 204, nil)
}

func (s *Server) handleManagedIdentityToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ResourceUID string `json:"resourceUid"`
		Key         string `json:"key"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.ResourceUID) == "" || strings.TrimSpace(req.Key) == "" {
		writeErr(w, 400, "invalid_request", "resourceUid et key requis", nil)
		return
	}
	mi, hash, _, err := s.deps.Store.GetManagedIdentityAuth(r.Context(), req.ResourceUID)
	if errors.Is(err, store.ErrNotFound) || !auth.VerifyManagedIdentityKey(hash, req.Key) {
		writeErr(w, 401, "invalid_identity", "identité managée ou clé invalide", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if s.deps.Tokens == nil {
		writeErr(w, 503, "unavailable", "jetons indisponibles", nil)
		return
	}
	raw, _, err := s.deps.Tokens.Generate(r.Context(), mi.PrincipalUID, time.Hour)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{
		"access_token": raw, "token_type": "Bearer", "expires_in": 3600,
		"principalId": mi.PrincipalUID, "clientId": mi.ClientID, "tenantId": mi.TenantUID,
		"resourceUid": mi.ResourceUID, "type": "SystemAssigned",
	})
}

var _ = domain.ScopeTenant
