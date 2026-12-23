package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/credentials"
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
			writeErr(w, 422, "validation_error", err.Error(), nil)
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
