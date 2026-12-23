package server

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

func userAssignedIdentityResponse(mi domain.ManagedIdentity) map[string]any {
	return map[string]any{
		"principalId": mi.PrincipalUID,
		"tenantId":    mi.TenantUID,
		"clientId":    mi.ClientID,
		"name":        mi.Name,
		"type":        mi.Type,
		"createdAt":   mi.CreatedAt,
	}
}

func (s *Server) handleUserAssignedIdentitiesList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	items, err := s.deps.Store.ListUserAssignedIdentities(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, mi := range items {
		out = append(out, userAssignedIdentityResponse(mi))
	}
	writeJSON(w, 200, map[string]any{"items": out})
}

func (s *Server) handleUserAssignedIdentityCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesWrite, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	name := strings.TrimSpace(req.Name)
	if !domain.ValidName(name) {
		writeErr(w, 422, "validation_error", "nom d'identité invalide", nil)
		return
	}
	mi, _, err := s.deps.Store.CreateUserAssignedIdentity(r.Context(), ten.UID, name)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "identité déjà existante", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if _, err := s.ensureManagedIdentityCertificate(r.Context(), mi); err != nil {
		_ = s.deps.Store.DeletePrincipal(r.Context(), mi.PrincipalUID)
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "identity.userAssigned.create", mi.PrincipalUID, "managed_identity", "Succeeded", map[string]any{"name": name})
	writeJSON(w, 201, userAssignedIdentityResponse(mi))
}

func (s *Server) handleUserAssignedIdentityGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	mi, err := s.deps.Store.GetUserAssignedIdentity(r.Context(), ten.UID, strings.TrimSpace(r.PathValue("ref")))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "identité introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	resp := userAssignedIdentityResponse(mi)
	resp["tokenEndpoint"] = msipkg.SidecarAuthorityURL
	writeJSON(w, 200, resp)
}

func (s *Server) handleUserAssignedIdentityDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesDelete, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	mi, err := s.deps.Store.GetUserAssignedIdentity(r.Context(), ten.UID, strings.TrimSpace(r.PathValue("ref")))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "identité introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	affected, _ := s.deps.Store.ListResourceUIDsForIdentity(r.Context(), mi.PrincipalUID)
	if err := s.deps.Store.DeleteUserAssignedIdentity(r.Context(), ten.UID, mi.PrincipalUID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if s.pki != nil {
		_ = s.pki.RemoveLeaf(msipkg.IdentityLeafName("UserAssigned", "", mi.PrincipalUID))
	}
	for _, resourceUID := range affected {
		_ = s.syncResourceSidecarBundle(r.Context(), ten, resourceUID)
	}
	s.record(r, p, ten.UID, "", "identity.userAssigned.delete", mi.PrincipalUID, "managed_identity", "Succeeded", nil)
	writeJSON(w, 204, nil)
}

func (s *Server) handleFederatedCredentialsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	mi, err := s.deps.Store.GetUserAssignedIdentity(r.Context(), ten.UID, strings.TrimSpace(r.PathValue("ref")))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "identité introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	items, err := s.deps.Store.ListFederatedIdentityCredentials(r.Context(), mi.PrincipalUID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func validFederatedIssuer(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" || u.Fragment != "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme != "http" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (s *Server) handleFederatedCredentialCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesWrite, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	mi, err := s.deps.Store.GetUserAssignedIdentity(r.Context(), ten.UID, strings.TrimSpace(r.PathValue("ref")))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "identité introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	var req struct {
		Name      string   `json:"name"`
		Issuer    string   `json:"issuer"`
		Subject   string   `json:"subject"`
		Audiences []string `json:"audiences"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Issuer = strings.TrimSuffix(strings.TrimSpace(req.Issuer), "/")
	req.Subject = strings.TrimSpace(req.Subject)
	if !domain.ValidName(req.Name) {
		writeErr(w, 422, "validation_error", "nom de credential fédéré invalide", nil)
		return
	}
	if !validFederatedIssuer(req.Issuer) || len(req.Issuer) > 512 {
		writeErr(w, 422, "validation_error", "issuer fédéré invalide (HTTPS requis)", nil)
		return
	}
	if req.Subject == "" || len(req.Subject) > 512 || strings.ContainsAny(req.Subject, "\r\n\x00") {
		writeErr(w, 422, "validation_error", "subject fédéré requis", nil)
		return
	}
	audiences := make([]string, 0, len(req.Audiences))
	for _, aud := range req.Audiences {
		aud = strings.TrimSpace(aud)
		if aud != "" && !strings.ContainsAny(aud, "\r\n\x00 ") && len(aud) <= 512 {
			audiences = append(audiences, aud)
		}
	}
	if len(audiences) == 0 {
		writeErr(w, 422, "validation_error", "au moins une audience requise", nil)
		return
	}
	cred, err := s.deps.Store.CreateFederatedIdentityCredential(r.Context(), ten.UID, mi.PrincipalUID, req.Name, req.Issuer, req.Subject, audiences)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "credential fédéré existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "identity.federatedCredential.create", mi.PrincipalUID, "managed_identity", "Succeeded", map[string]any{"name": cred.Name})
	writeJSON(w, 201, cred)
}

func (s *Server) handleFederatedCredentialDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.appTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesDelete, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	mi, err := s.deps.Store.GetUserAssignedIdentity(r.Context(), ten.UID, strings.TrimSpace(r.PathValue("ref")))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "identité introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	if err := s.deps.Store.DeleteFederatedIdentityCredential(r.Context(), mi.PrincipalUID, name); errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "credential fédéré introuvable", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "identity.federatedCredential.delete", mi.PrincipalUID, "managed_identity", "Succeeded", map[string]any{"name": name})
	writeJSON(w, 204, nil)
}
