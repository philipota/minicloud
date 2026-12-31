package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

func (s *Server) credentialBroker() *credentials.Broker {
	return credentials.NewBroker(s.deps.Store, s.deps.Secrets)
}

func (s *Server) credentialAdminResolver() credentials.DatabaseAdminResolver {
	return func(ctx context.Context, resourceUID string) (credentials.DatabaseAdmin, error) {
		if s == nil || s.deps.Store == nil || s.deps.Resources == nil {
			return nil, credentials.ErrDatabaseAdminUnavailable
		}
		res, err := s.deps.Store.GetResource(ctx, resourceUID)
		if err != nil {
			return nil, err
		}
		prov, ok := s.deps.Resources.Provider(res.Provider, res.Type)
		if !ok {
			return nil, credentials.ErrDatabaseAdminUnavailable
		}
		adminProvider, ok := prov.(providers.CredentialAdminProvider)
		if !ok {
			return nil, credentials.ErrDatabaseAdminUnavailable
		}
		return adminProvider.CredentialDatabaseAdmin(ctx, res)
	}
}

func (s *Server) credentialApplier() *credentials.Applier {
	return credentials.NewApplier(s.credentialBroker(), s.credentialAdminResolver())
}

func (s *Server) handleCredentialIssue(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionCredentialsIssue, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	var req struct {
		User       string `json:"user"`
		TTLSeconds int    `json:"ttlSeconds"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	req.User = strings.TrimSpace(req.User)
	if req.User == "" {
		writeErr(w, 422, "validation_error", "user requis", nil)
		return
	}
	if req.TTLSeconds == 0 {
		req.TTLSeconds = 3600
	}
	if req.TTLSeconds < 30 || req.TTLSeconds > int(credentials.MaxTTL/time.Second) {
		writeErr(w, 422, "validation_error", "ttlSeconds invalide", nil)
		return
	}
	issued, err := s.credentialApplier().Issue(r.Context(), ten.UID, res.UID, req.User, time.Duration(req.TTLSeconds)*time.Second)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeErr(w, 409, "conflict", "un lease actif existe déjà pour cet utilisateur", nil)
			return
		}
		if errors.Is(err, credentials.ErrInvalidRequest) || errors.Is(err, credentials.ErrInvalidTTL) || errors.Is(err, credentials.ErrInvalidCredential) {
			writeErr(w, 422, "validation_error", sanitizePublicError(err), nil)
			return
		}
		writeErr(w, 500, "internal_error", "émission du credential impossible", nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "credentials.issue", res.UID, "resource", "Succeeded", map[string]any{"user": issued.Lease.Username, "leaseUid": issued.Lease.UID})
	writeJSON(w, 201, map[string]any{"lease": issued.Lease, "password": issued.Password})
}

func (s *Server) handleCredentialList(w http.ResponseWriter, r *http.Request) {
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
	leases, err := s.deps.Store.ListCredentialLeases(r.Context(), res.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": leases})
}

func (s *Server) handleCredentialRevoke(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionCredentialsIssue, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	lease, err := s.deps.Store.GetCredentialLease(r.Context(), r.PathValue("leaseUID"))
	if err != nil || lease.ResourceUID != res.UID || lease.TenantUID != ten.UID {
		writeErr(w, 404, "not_found", "lease introuvable", nil)
		return
	}
	if err := s.credentialApplier().Revoke(r.Context(), lease.UID); err != nil {
		writeErr(w, 500, "internal_error", "révocation impossible", nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "credentials.revoke", res.UID, "resource", "Succeeded", map[string]any{"leaseUid": lease.UID})
	writeJSON(w, 204, nil)
}

func decodeCredentialRotateJSON(r *http.Request) (int, error) {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return 0, errors.New("application/json requis")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	if err != nil {
		return 0, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return 0, nil
	}
	var req struct {
		TTLSeconds int `json:"ttlSeconds"`
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return 0, err
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return 0, errors.New("données excédentaires")
	}
	return req.TTLSeconds, nil
}

func (s *Server) credentialLeaseForResource(w http.ResponseWriter, r *http.Request, tenantUID, resourceUID string) (domain.CredentialLease, bool) {
	lease, err := s.deps.Store.GetCredentialLease(r.Context(), r.PathValue("leaseUID"))
	if err != nil || lease.ResourceUID != resourceUID || lease.TenantUID != tenantUID {
		writeErr(w, 404, "not_found", "lease introuvable", nil)
		return domain.CredentialLease{}, false
	}
	return lease, true
}

func (s *Server) handleCredentialGet(w http.ResponseWriter, r *http.Request) {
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
	lease, ok := s.credentialLeaseForResource(w, r, ten.UID, res.UID)
	if !ok {
		return
	}
	writeJSON(w, 200, lease)
}

func (s *Server) handleCredentialRotate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	res, ok := s.getResourceForRequest(w, r, p, ten, proj, rg)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionCredentialsIssue, s.resourceScope(r, ten, proj, rg, res.UID)) {
		return
	}
	lease, ok := s.credentialLeaseForResource(w, r, ten.UID, res.UID)
	if !ok {
		return
	}
	ttlSeconds, err := decodeCredentialRotateJSON(r)
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	if ttlSeconds == 0 {
		ttlSeconds = 3600
	}
	if ttlSeconds < 30 || ttlSeconds > int(credentials.MaxTTL/time.Second) {
		writeErr(w, 422, "validation_error", "ttlSeconds invalide", nil)
		return
	}
	rotated, err := s.credentialApplier().Rotate(r.Context(), lease.UID, time.Duration(ttlSeconds)*time.Second)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeErr(w, 404, "not_found", "lease introuvable", nil)
		case errors.Is(err, credentials.ErrLeaseNotActive):
			writeErr(w, 409, "conflict", "lease inactif", nil)
		case errors.Is(err, credentials.ErrInvalidRequest), errors.Is(err, credentials.ErrInvalidTTL), errors.Is(err, credentials.ErrInvalidCredential):
			writeErr(w, 422, "validation_error", sanitizePublicError(err), nil)
		default:
			s.record(r, p, ten.UID, proj.UID, "credentials.rotate", res.UID, "resource", "Failed", map[string]any{"leaseUid": lease.UID, "user": lease.Username})
			writeErr(w, 500, "internal_error", "rotation du credential impossible", nil)
			return
		}
		s.record(r, p, ten.UID, proj.UID, "credentials.rotate", res.UID, "resource", "Failed", map[string]any{"leaseUid": lease.UID, "user": lease.Username})
		return
	}
	s.record(r, p, ten.UID, proj.UID, "credentials.rotate", res.UID, "resource", "Succeeded", map[string]any{
		"previousLeaseUid": lease.UID, "leaseUid": rotated.Lease.UID, "user": rotated.Lease.Username,
	})
	writeJSON(w, 201, map[string]any{"lease": rotated.Lease, "password": rotated.Password})
}

func (s *Server) handleCredentialCleanup(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	tenantUID := p.TenantUID
	if tenantRef := strings.TrimSpace(r.PathValue("tenant")); tenantRef != "" {
		ten, err := s.deps.Store.GetTenant(r.Context(), tenantRef)
		if err != nil || ten.UID != p.TenantUID {
			writeErr(w, 404, "not_found", "tenant introuvable", nil)
			return
		}
		tenantUID = ten.UID
	}
	if s.forbid(w, p, rbac.ActionSettingsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: tenantUID}) {
		return
	}
	cleaned, err := s.credentialApplier().CleanupExpiredForTenant(r.Context(), tenantUID, time.Time{})
	if err != nil {
		s.record(r, p, tenantUID, "", "credentials.cleanup", "", "credentials", "Failed", map[string]any{"cleaned": cleaned})
		writeErr(w, 500, "internal_error", "nettoyage des credentials impossible", nil)
		return
	}
	s.record(r, p, tenantUID, "", "credentials.cleanup", "", "credentials", "Succeeded", map[string]any{"cleaned": cleaned})
	writeJSON(w, 200, map[string]any{"cleaned": cleaned, "status": "Succeeded"})
}
