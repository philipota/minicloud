package server

import (
	"bytes"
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

const singleManagedIdentityMessage = "une seule identité managée est autorisée par ressource/pod afin de limiter l'impact d'une application compromise ; utilisez une ressource dédiée par identité"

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

// resourceIdentityState returns the system identity (if any) and the attached
// user-assigned identities for a resource. The API enforces at most one attached
// managed identity per resource so a compromised workload cannot obtain tokens
// for several identities from its pod-local sidecar.
func (s *Server) resourceIdentityState(ctx context.Context, resourceUID string) (domain.ManagedIdentity, bool, []domain.ManagedIdentity, error) {
	system, err := s.deps.Store.GetManagedIdentityByResource(ctx, resourceUID)
	hasSystem := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return domain.ManagedIdentity{}, false, nil, err
	}
	uas, err := s.deps.Store.ListResourceManagedIdentities(ctx, resourceUID)
	if err != nil {
		return domain.ManagedIdentity{}, false, nil, err
	}
	if len(uas) > 1 || (hasSystem && len(uas) > 0) {
		return domain.ManagedIdentity{}, hasSystem, uas, store.ErrConflict
	}
	return system, hasSystem, uas, nil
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
	system, hasSystem, uas, err := s.resourceIdentityState(r.Context(), res.UID)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "identity_conflict", "plusieurs identités managées sont rattachées à cette ressource ; retirez-en pour respecter la limite d'une identité par pod", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if !hasSystem && len(uas) == 0 {
		writeErr(w, 404, "not_found", "identité managée absente", nil)
		return
	}
	primary := system
	if !hasSystem {
		primary = uas[0]
		primary.ResourceUID = res.UID
	}
	writeJSON(w, 200, s.identityResponse(r.Context(), ten, primary, uas))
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
	body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<10))
	var parsed struct {
		UserAssignedIdentities *[]string `json:"userAssignedIdentities"`
	}
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &parsed); err != nil {
			writeErr(w, 422, "validation_error", "corps de requête invalide", nil)
			return
		}
	}
	system, hasSystem, uas, err := s.resourceIdentityState(r.Context(), res.UID)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "identity_conflict", "plusieurs identités managées sont rattachées à cette ressource ; nettoyez-les avant de continuer", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}

	// User-assigned mode: exactly one identity, no system identity.
	if parsed.UserAssignedIdentities != nil {
		refs := *parsed.UserAssignedIdentities
		if len(refs) > 1 {
			writeErr(w, 422, "validation_error", singleManagedIdentityMessage, nil)
			return
		}
		if len(refs) == 1 {
			ua, uerr := s.deps.Store.GetUserAssignedIdentity(r.Context(), ten.UID, refs[0])
			if errors.Is(uerr, store.ErrNotFound) {
				writeErr(w, 422, "validation_error", "identité user-assigned introuvable: "+refs[0], nil)
				return
			} else if uerr != nil {
				writeErr(w, 500, "internal_error", uerr.Error(), nil)
				return
			}
			if hasSystem {
				if err := s.removeManagedIdentityCertificate(res.UID); err != nil {
					writeErr(w, 500, "internal_error", err.Error(), nil)
					return
				}
				if err := s.deps.Store.DeleteManagedIdentityByResource(r.Context(), res.UID); err != nil {
					writeErr(w, 500, "internal_error", err.Error(), nil)
					return
				}
				hasSystem = false
				system = domain.ManagedIdentity{}
			}
			attached, err := s.deps.Store.SetResourceManagedIdentities(r.Context(), ten.UID, res.UID, []string{ua.PrincipalUID})
			if err != nil {
				writeErr(w, 422, "validation_error", err.Error(), nil)
				return
			}
			if err := s.syncResourceSidecarBundle(r.Context(), ten, res.UID); err != nil {
				writeErr(w, 500, "internal_error", err.Error(), nil)
				return
			}
			primary := ua
			primary.ResourceUID = res.UID
			s.record(r, p, ten.UID, proj.UID, "identity.enable", res.UID, "resource", "Succeeded", map[string]any{"principalId": ua.PrincipalUID, "type": "UserAssigned"})
			writeJSON(w, 201, s.identityResponse(r.Context(), ten, primary, attached))
			return
		}
		// Empty list explicitly returns to system-assigned mode; clear UAI first.
	}
	if parsed.UserAssignedIdentities == nil && len(uas) > 0 {
		writeErr(w, 422, "validation_error", "retirez l'identité user-assigned avec {\"userAssignedIdentities\":[]} avant d'activer l'identité système", nil)
		return
	}
	if len(uas) > 0 {
		if _, err := s.deps.Store.SetResourceManagedIdentities(r.Context(), ten.UID, res.UID, nil); err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		uas = nil
	}

	mi := system
	if !hasSystem {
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
	if err := s.syncResourceSidecarBundle(r.Context(), ten, res.UID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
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
