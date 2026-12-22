package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/rbac"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

type localUserView struct {
	UID         string   `json:"uid"`
	TenantUID   string   `json:"tenantUid"`
	Kind        string   `json:"kind"`
	Subject     string   `json:"subject"`
	Name        string   `json:"name"`
	Email       string   `json:"email"`
	Groups      []string `json:"groups"`
	HasPassword bool     `json:"hasPassword"`
}

func localUserToView(p domain.Principal) localUserView {
	return localUserView{UID: p.UID, TenantUID: p.TenantUID, Kind: p.Kind, Subject: p.Subject, Name: p.Name, Email: p.Email, Groups: p.Groups, HasPassword: p.SecretHash != ""}
}

func (s *Server) handleDirectoryUsersList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	all, err := s.deps.Store.ListPrincipals(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	out := []localUserView{}
	for _, principal := range all {
		if principal.Kind == "user" {
			out = append(out, localUserToView(principal))
		}
	}
	writeJSON(w, 200, map[string]any{"items": out})
}

func (s *Server) handleDirectoryUserCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Name     string   `json:"name"`
		Email    string   `json:"email"`
		Password string   `json:"password"`
		Groups   []string `json:"groups"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Name == "" || req.Email == "" || !strings.Contains(req.Email, "@") || len(req.Password) < 8 {
		writeErr(w, 422, "validation_error", "nom, email valide et mot de passe de 8 caractères minimum requis", nil)
		return
	}
	subject := req.Email
	if _, err := s.deps.Store.GetPrincipalBySubject(r.Context(), ten.UID, subject); err == nil {
		writeErr(w, 409, "conflict", "utilisateur local existant", nil)
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	user, err := s.deps.Store.UpsertUserBySubject(r.Context(), ten.UID, subject, req.Email, req.Name, req.Groups)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	hash, err := auth.HashSecret(req.Password)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if err := s.deps.Store.UpdatePrincipalSecretHash(r.Context(), user.UID, hash); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	user, _ = s.deps.Store.GetPrincipal(r.Context(), user.UID)
	s.record(r, p, ten.UID, "", "directory.users.create", user.UID, "user", "Succeeded", map[string]any{"email": user.Email})
	writeJSON(w, 201, localUserToView(user))
}

func (s *Server) handleDirectoryUserPassword(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	user, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || user.TenantUID != ten.UID || user.Kind != "user" {
		writeErr(w, 404, "not_found", "utilisateur introuvable", nil)
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Password) < 8 {
		writeErr(w, 422, "validation_error", "mot de passe de 8 caractères minimum requis", nil)
		return
	}
	hash, err := auth.HashSecret(req.Password)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if err := s.deps.Store.UpdatePrincipalSecretHash(r.Context(), user.UID, hash); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "directory.users.password", user.UID, "user", "Succeeded", nil)
	writeJSON(w, 200, map[string]any{"uid": user.UID, "updated": true})
}
