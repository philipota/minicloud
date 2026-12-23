package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

func (s *Server) subscriptionTenant(w http.ResponseWriter, r *http.Request) (domain.Tenant, bool) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return domain.Tenant{}, false
	}
	return ten, true
}

func (s *Server) handleSubscriptionsList(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.subscriptionTenant(w, r)
	if !ok {
		return
	}
	_, _ = s.deps.Store.EnsureDefaultSubscription(r.Context(), ten.UID)
	items, err := s.deps.Store.ListSubscriptions(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) handleSubscriptionCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.subscriptionTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionProjectsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Name string `json:"name"`
		Plan string `json:"plan"`
	}
	if err := decodeJSON(r, &req); err != nil || !domain.ValidName(req.Name) {
		writeErr(w, 422, "validation_error", "nom invalide", nil)
		return
	}
	uid, _ := domain.NewUID()
	item := domain.Subscription{UID: uid, TenantUID: ten.UID, Name: req.Name, Plan: strings.TrimSpace(req.Plan)}
	if err := s.deps.Store.CreateSubscription(r.Context(), item); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "souscription existante", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	stored, _ := s.deps.Store.GetSubscription(r.Context(), ten.UID, uid)
	s.record(r, p, ten.UID, "", "subscriptions.create", uid, "subscription", "Succeeded", nil)
	writeJSON(w, 201, stored)
}

func (s *Server) handleSubscriptionGet(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.subscriptionTenant(w, r)
	if !ok {
		return
	}
	sub, err := s.deps.Store.GetSubscription(r.Context(), ten.UID, r.PathValue("subscription"))
	if err != nil {
		writeErr(w, 404, "not_found", "souscription introuvable", nil)
		return
	}
	writeJSON(w, 200, sub)
}

func (s *Server) handleSubscriptionDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.subscriptionTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionProjectsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	sub, err := s.deps.Store.GetSubscription(r.Context(), ten.UID, r.PathValue("subscription"))
	if err != nil {
		writeErr(w, 404, "not_found", "souscription introuvable", nil)
		return
	}
	if sub.Name == "default" {
		writeErr(w, 409, "conflict", "la souscription par défaut ne peut pas être supprimée", nil)
		return
	}
	if err := s.deps.Store.DeleteSubscription(r.Context(), sub.UID); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "la souscription contient encore des projets", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "subscriptions.delete", sub.UID, "subscription", "Succeeded", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSubscriptionProjectsList(w http.ResponseWriter, r *http.Request) {
	ten, ok := s.subscriptionTenant(w, r)
	if !ok {
		return
	}
	sub, err := s.deps.Store.GetSubscription(r.Context(), ten.UID, r.PathValue("subscription"))
	if err != nil {
		writeErr(w, 404, "not_found", "souscription introuvable", nil)
		return
	}
	items, err := s.deps.Store.ListProjectsBySubscription(r.Context(), ten.UID, sub.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "subscription": sub})
}

func (s *Server) handleSubscriptionProjectCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, ok := s.subscriptionTenant(w, r)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionProjectsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var sub domain.Subscription
	var err error
	if strings.TrimSpace(r.PathValue("subscription")) == "default" {
		sub, err = s.deps.Store.EnsureDefaultSubscription(r.Context(), ten.UID)
	} else {
		sub, err = s.deps.Store.GetSubscription(r.Context(), ten.UID, r.PathValue("subscription"))
	}
	if err != nil {
		writeErr(w, 404, "not_found", "souscription introuvable", nil)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil || !domain.ValidName(req.Name) {
		writeErr(w, 422, "validation_error", "nom invalide", nil)
		return
	}
	uid, _ := domain.NewUID()
	item := domain.Project{UID: uid, TenantUID: ten.UID, SubscriptionUID: sub.UID, Subscription: sub.Name, Name: req.Name}
	if err := s.deps.Store.CreateProject(r.Context(), item); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "projet existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	created, _ := s.deps.Store.GetProject(r.Context(), ten.UID, uid)
	s.record(r, p, ten.UID, uid, "projects.create", uid, "project", "Succeeded", map[string]any{"subscription": sub.Name})
	writeJSON(w, 201, created)
}

func (s *Server) resolveSubscriptionRef(w http.ResponseWriter, r *http.Request, tenant domain.Tenant) (domain.Subscription, bool) {
	ref := strings.TrimSpace(r.PathValue("subscription"))
	if ref == "" {
		ref = strings.TrimSpace(r.URL.Query().Get("subscription"))
	}
	if ref == "" {
		return domain.Subscription{}, false
	}
	sub, err := s.deps.Store.GetSubscription(r.Context(), tenant.UID, ref)
	if err != nil {
		writeErr(w, 404, "not_found", "souscription introuvable", nil)
		return domain.Subscription{}, false
	}
	return sub, true
}
