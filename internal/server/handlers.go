package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/store"
)

func (s *Server) handleAuthToken(w http.ResponseWriter, r *http.Request) {
	var raw map[string]string
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeErr(w, 400, "invalid_json", "JSON invalide", nil)
		return
	}
	req := struct{ ClientID, ClientSecret string }{}
	req.ClientID = raw["clientId"]
	if req.ClientID == "" {
		req.ClientID = raw["client_id"]
	}
	req.ClientSecret = raw["clientSecret"]
	if req.ClientSecret == "" {
		req.ClientSecret = raw["client_secret"]
	}
	p, err := auth.AuthenticateServicePrincipal(r.Context(), s.deps.Store, req.ClientID, req.ClientSecret)
	if err != nil {
		writeErr(w, 401, "invalid_client", "identifiants invalides", nil)
		return
	}
	if s.deps.Tokens == nil {
		writeErr(w, 503, "unavailable", "jetons indisponibles", nil)
		return
	}
	token, tok, err := s.deps.Tokens.Generate(r.Context(), p.UID, time.Hour)
	if err != nil {
		writeErr(w, 500, "internal_error", "émission impossible", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": 3600, "token_uid": tok.UID})
}

func (s *Server) handleAuthTokenRevoke(w http.ResponseWriter, r *http.Request) {
	if s.deps.Tokens == nil {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "jetons indisponibles", nil)
		return
	}
	if token := auth.BearerToken(r); token != "" {
		_ = s.deps.Tokens.RevokeRaw(r.Context(), token)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	dbTokenActive := false
	dbHasTokens := false
	if s.deps.Store != nil {
		if active, err := s.deps.Store.HasActiveSetupToken(r.Context()); err == nil {
			dbTokenActive = active
		}
		if has, err := s.deps.Store.HasAnySetupToken(r.Context()); err == nil {
			dbHasTokens = has
		}
	}
	if s.initialized || (!dbTokenActive && (dbHasTokens || s.deps.SetupToken == "")) {
		writeErr(w, 404, "not_found", "setup indisponible", nil)
		return
	}
	var req struct {
		Token, Tenant, AdminSubject, AdminEmail string
		AdminGroups                             []string
	}
	if err := decodeJSON(r, &req); err != nil || req.Token == "" || req.Tenant == "" || req.AdminSubject == "" {
		writeErr(w, 400, "invalid_request", "demande de setup invalide", nil)
		return
	}
	if dbHasTokens {
		tu, err := domain.NewUID()
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		adminUID, err := domain.NewUID()
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		clientID, secret, hash, err := auth.NewServicePrincipalSecret()
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		sub, err := s.deps.Store.CompleteSetup(r.Context(), store.CompleteSetupInput{
			Token:            req.Token,
			Tenant:           domain.Tenant{UID: tu, Name: req.Tenant},
			Admin:            domain.Principal{UID: adminUID, Kind: "user", TenantUID: tu, Subject: req.AdminSubject, Email: req.AdminEmail, Name: req.AdminSubject, Groups: req.AdminGroups},
			ServicePrincipal: domain.Principal{UID: clientID, Kind: "service_principal", TenantUID: tu, Name: "bootstrap-admin", SecretHash: hash},
			Now:              time.Now().UTC(),
		})
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, 400, "invalid_request", "demande de setup invalide", nil)
			return
		}
		if errors.Is(err, store.ErrConflict) {
			writeErr(w, 409, "conflict", "installation déjà initialisée", nil)
			return
		}
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		s.initialized = true
		s.removeSetupTokenFile()
		writeJSON(w, 201, map[string]any{"tenant": map[string]any{"uid": tu, "name": req.Tenant}, "subscription": sub, "ownerPrincipalUid": adminUID, "servicePrincipal": map[string]any{"clientId": clientID, "clientSecret": secret, "role": "owner"}})
		return
	}
	if req.Token != s.deps.SetupToken {
		writeErr(w, 400, "invalid_request", "demande de setup invalide", nil)
		return
	}
	tu, _ := domain.NewUID()
	if err := s.deps.Store.CreateTenant(r.Context(), domain.Tenant{UID: tu, Name: req.Tenant}); err != nil {
		writeErr(w, 409, "conflict", "tenant invalide", nil)
		return
	}
	sub, err := s.deps.Store.EnsureDefaultSubscription(r.Context(), tu)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if _, err := s.deps.Store.EnsurePortalClient(r.Context(), tu); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if _, err := s.deps.Store.EnsureCLIClient(r.Context(), tu); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if _, err := s.deps.Store.EnsureGitClient(r.Context(), tu); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	if _, err := s.deps.Store.EnsureMeetClient(r.Context(), tu, strings.TrimRight(s.publicBaseURL(r), "/")+"/auth/meet/callback"); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	u, err := s.deps.Store.UpsertUserBySubject(r.Context(), tu, req.AdminSubject, req.AdminEmail, req.AdminSubject, req.AdminGroups)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	ra, _ := domain.NewUID()
	_ = s.deps.Store.CreateRoleAssignment(r.Context(), domain.RoleAssignment{UID: ra, PrincipalUID: u.UID, Role: "owner", ScopeType: "tenant", ScopeUID: tu, TenantUID: tu})
	clientID, secret, hash, err := auth.NewServicePrincipalSecret()
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	sp := domain.Principal{UID: clientID, Kind: "service_principal", TenantUID: tu, Name: "bootstrap-admin", SecretHash: hash}
	if err := s.deps.Store.CreateServicePrincipal(r.Context(), sp); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	ra2, _ := domain.NewUID()
	_ = s.deps.Store.CreateRoleAssignment(r.Context(), domain.RoleAssignment{UID: ra2, PrincipalUID: clientID, Role: "owner", ScopeType: "tenant", ScopeUID: tu, TenantUID: tu})
	s.initialized = true
	s.removeSetupTokenFile()
	writeJSON(w, 201, map[string]any{"tenant": map[string]any{"uid": tu, "name": req.Tenant}, "subscription": sub, "ownerPrincipalUid": u.UID, "servicePrincipal": map[string]any{"clientId": clientID, "clientSecret": secret, "role": "owner"}})
}

// removeSetupTokenFile removes the bootstrap setup token file after it has been
// consumed, so the plaintext token never lingers on disk.
func (s *Server) removeSetupTokenFile() {
	if s == nil || strings.TrimSpace(s.cfg.StateDir) == "" {
		return
	}
	_ = os.Remove(filepath.Join(s.cfg.StateDir, "setup.token"))
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	brokerAdmin := s.isBrokerAdmin(r.Context(), p.TenantUID, p)
	chatAdmin := s.isChatAdmin(r.Context(), p.TenantUID, p)
	permissions := map[string]bool{
		"resourcesRead":           s.allowed(p, rbac.ActionResourcesRead, scope),
		"resourcesWrite":          s.allowed(p, rbac.ActionResourcesWrite, scope),
		"resourcesDelete":         s.allowed(p, rbac.ActionResourcesDelete, scope),
		"resourcesAction":         s.allowed(p, rbac.ActionResourcesAction, scope),
		"secretsReveal":           s.allowed(p, rbac.ActionSecretsReveal, scope),
		"locksManage":             s.allowed(p, rbac.ActionLocksManage, scope),
		"rbacManage":              s.allowed(p, rbac.ActionRBACManage, scope),
		"auditRead":               s.allowed(p, rbac.ActionAuditRead, scope),
		"projectsManage":          s.allowed(p, rbac.ActionProjectsManage, scope),
		"servicePrincipalsManage": s.allowed(p, rbac.ActionServicePrincipalsManage, scope),
		"quotasRead":              s.allowed(p, rbac.ActionQuotasRead, scope),
		"settingsRead":            s.allowed(p, rbac.ActionSettingsRead, scope),
		"settingsManage":          s.allowed(p, rbac.ActionSettingsManage, scope),
		"providersManage":         s.allowed(p, rbac.ActionProvidersManage, scope),
		"backupsManage":           s.allowed(p, rbac.ActionBackupsManage, scope),
		"vaultRead":               s.allowed(p, rbac.ActionVaultRead, scope),
		"vaultWrite":              s.allowed(p, rbac.ActionVaultWrite, scope),
		"vaultReveal":             s.allowed(p, rbac.ActionVaultReveal, scope),
		"transitRead":             s.allowed(p, rbac.ActionTransitRead, scope),
		"transitWrite":            s.allowed(p, rbac.ActionTransitWrite, scope),
		"transitEncrypt":          s.allowed(p, rbac.ActionTransitEncrypt, scope),
		"transitDecrypt":          s.allowed(p, rbac.ActionTransitDecrypt, scope),
		"sharedBrokerUse":         s.allowed(p, rbac.ActionSharedBrokerUse, scope),
		"sharedBrokerAdmin":       s.allowed(p, rbac.ActionSharedBrokerAdmin, scope),
		"sharedChatUse":           s.allowed(p, rbac.ActionSharedChatUse, scope),
		"sharedChatAdmin":         s.allowed(p, rbac.ActionSharedChatAdmin, scope),
		"brokerAdmin":             brokerAdmin,
		"chatAdmin":               chatAdmin,
	}
	out := struct {
		auth.Principal
		CSRFToken   string          `json:"csrfToken,omitempty"`
		BrokerAdmin bool            `json:"brokerAdmin"`
		ChatAdmin   bool            `json:"chatAdmin"`
		Permissions map[string]bool `json:"permissions"`
	}{Principal: p, BrokerAdmin: brokerAdmin, ChatAdmin: chatAdmin, Permissions: permissions}
	if sess, ok := r.Context().Value(webSessionKey).(*auth.WebSession); ok {
		out.CSRFToken = sess.CSRFToken
	}
	writeJSON(w, 200, out)
}
func (s *Server) handleSettingsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	writeJSON(w, 200, map[string]any{"sections": s.deps.Settings.Schema()})
}
func (s *Server) sectionScope(r *http.Request, p auth.Principal) rbac.Scope {
	return rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
}
func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsRead, s.sectionScope(r, p)) {
		return
	}
	st, err := s.deps.Settings.Get(r.Context(), settings.Section(r.PathValue("section")))
	if errors.Is(err, settings.ErrUnknownSection) {
		writeErr(w, 404, "not_found", "section inconnue", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	w.Header().Set("ETag", `"`+itoa(st.Version)+`"`)
	writeJSON(w, 200, st)
}
func (s *Server) handleSettingsPlan(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsManage, s.sectionScope(r, p)) {
		return
	}
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeErr(w, 400, "invalid_json", "JSON invalide", nil)
		return
	}
	res, err := s.deps.Settings.Plan(r.Context(), settings.Section(r.PathValue("section")), raw)
	if errors.Is(err, settings.ErrUnknownSection) {
		writeErr(w, 404, "not_found", "section inconnue", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 200, res)
}
func (s *Server) handleSettingsPut(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsManage, s.sectionScope(r, p)) {
		return
	}
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeErr(w, 400, "invalid_json", "JSON invalide", nil)
		return
	}
	if settings.Section(r.PathValue("section")) == settings.SectionIdentity {
		var identityCfg map[string]string
		if err := json.Unmarshal(raw, &identityCfg); err != nil {
			writeErr(w, 422, "validation_error", "configuration identity invalide", nil)
			return
		}
		if issuer := strings.TrimSpace(identityCfg["issuer"]); issuer != "" {
			if err := auth.ValidateExternalIssuerURL(issuer); err != nil {
				writeErr(w, 422, "validation_error", err.Error(), nil)
				return
			}
		}
	}
	expect := int64(0)
	if tag := strings.Trim(r.Header.Get("If-Match"), `"`); tag != "" {
		expect = parseInt(tag)
	}
	st, err := s.deps.Settings.Apply(r.Context(), settings.Section(r.PathValue("section")), raw, expect, p.UID)
	if errors.Is(err, settings.ErrVersionConflict) {
		writeErr(w, 409, "conflict", "version obsolète", nil)
		return
	}
	if errors.Is(err, settings.ErrUnknownSection) {
		writeErr(w, 404, "not_found", "section inconnue", nil)
		return
	}
	if err != nil {
		writeErr(w, 422, "validation_error", sanitizePublicError(err), nil)
		return
	}
	s.record(r, p, p.TenantUID, "", "settings.update", string(st.Section), "setting", "Succeeded", nil)
	w.Header().Set("ETag", `"`+itoa(st.Version)+`"`)
	writeJSON(w, 200, st)
}
func (s *Server) handleSettingsReset(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsManage, s.sectionScope(r, p)) {
		return
	}
	var ifMatch *int64
	if tag := strings.Trim(r.Header.Get("If-Match"), `"`); tag != "" {
		v := parseInt(tag)
		ifMatch = &v
	}
	st, err := s.deps.Settings.Reset(r.Context(), settings.Section(r.PathValue("section")), ifMatch, p.UID)
	if errors.Is(err, settings.ErrVersionConflict) {
		writeErr(w, 409, "conflict", "version obsolète", nil)
		return
	}
	if errors.Is(err, settings.ErrUnknownSection) {
		writeErr(w, 404, "not_found", "section inconnue", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, p.TenantUID, "", "settings.reset", string(st.Section), "setting", "Succeeded", nil)
	w.Header().Set("ETag", `"`+itoa(st.Version)+`"`)
	writeJSON(w, 200, st)
}
func (s *Server) handleTenantsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	list, err := s.deps.Store.ListTenants(r.Context())
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	out := []domain.Tenant{}
	for _, t := range list {
		if t.UID == p.TenantUID || s.allowed(p, rbac.ActionSettingsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: t.UID}) {
			out = append(out, t)
		}
	}
	writeJSON(w, 200, map[string]any{"items": out})
}
func (s *Server) resolveOrg(w http.ResponseWriter, r *http.Request, p auth.Principal) (domain.Tenant, domain.Project, domain.ResourceGroup, bool) {
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return domain.Tenant{}, domain.Project{}, domain.ResourceGroup{}, false
	}
	proj, err := s.deps.Store.GetProject(r.Context(), ten.UID, r.PathValue("project"))
	if err != nil {
		writeErr(w, 404, "not_found", "projet introuvable", nil)
		return ten, domain.Project{}, domain.ResourceGroup{}, false
	}
	var rg domain.ResourceGroup
	if g := r.PathValue("group"); g != "" {
		rg, err = s.deps.Store.GetResourceGroup(r.Context(), proj.UID, g)
		if err != nil {
			writeErr(w, 404, "not_found", "resource group introuvable", nil)
			return ten, proj, rg, false
		}
	}
	return ten, proj, rg, true
}
func (s *Server) handleTenantUpdate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 400, "invalid_json", err.Error(), nil)
		return
	}
	name := strings.TrimSpace(req.Name)
	if !domain.ValidName(name) {
		writeErr(w, 422, "validation_error", "nom de tenant invalide", map[string]string{"name": "format attendu: minuscules, chiffres et tirets"})
		return
	}
	updated, err := s.deps.Store.RenameTenant(r.Context(), ten.UID, name)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "nom de tenant déjà utilisé", nil)
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", "renommage du tenant impossible", nil)
		return
	}
	s.record(r, p, ten.UID, "", "tenant.rename", ten.UID, "tenant", "Succeeded", map[string]any{"name": updated.Name})
	writeJSON(w, 200, updated)
}

func (s *Server) handleProjectsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if ten.UID != p.TenantUID && s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	if subRef := strings.TrimSpace(r.URL.Query().Get("subscription")); subRef != "" {
		sub, err := s.deps.Store.GetSubscription(r.Context(), ten.UID, subRef)
		if err != nil {
			writeErr(w, 404, "not_found", "souscription introuvable", nil)
			return
		}
		list, _ := s.deps.Store.ListProjectsBySubscription(r.Context(), ten.UID, sub.UID)
		writeJSON(w, 200, map[string]any{"items": list, "subscription": sub})
		return
	}
	_, _ = s.deps.Store.EnsureDefaultSubscription(r.Context(), ten.UID)
	list, _ := s.deps.Store.ListProjects(r.Context(), ten.UID)
	writeJSON(w, 200, map[string]any{"items": list})
}
func (s *Server) handleProjectCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionProjectsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Name         string `json:"name"`
		Subscription string `json:"subscription"`
	}
	if err := decodeJSON(r, &req); err != nil || !domain.ValidName(req.Name) {
		writeErr(w, 422, "validation_error", "nom invalide", nil)
		return
	}
	var sub domain.Subscription
	if req.Subscription != "" {
		sub, err = s.deps.Store.GetSubscription(r.Context(), ten.UID, req.Subscription)
		if err != nil {
			writeErr(w, 404, "not_found", "souscription introuvable", nil)
			return
		}
	} else {
		sub, err = s.deps.Store.EnsureDefaultSubscription(r.Context(), ten.UID)
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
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
	s.record(r, p, ten.UID, uid, "projects.create", uid, "project", "Succeeded", nil)
	writeJSON(w, 201, item)
}
func (s *Server) handleGroupsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, _, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	_ = ten
	list, _ := s.deps.Store.ListResourceGroups(r.Context(), proj.UID)
	writeJSON(w, 200, map[string]any{"items": list})
}
func (s *Server) handleGroupCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, _, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesWrite, rbac.Scope{Type: domain.ScopeProject, TenantUID: ten.UID, ProjectUID: proj.UID}) {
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
	item := domain.ResourceGroup{UID: uid, ProjectUID: proj.UID, Name: req.Name}
	if err := s.deps.Store.CreateResourceGroup(r.Context(), item); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "resource group existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "resourcegroups.create", uid, "resource_group", "Succeeded", nil)
	writeJSON(w, 201, item)
}
func (s *Server) handleServices(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	writeJSON(w, 200, map[string]any{"items": s.deps.Catalog.Services()})
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	writeJSON(w, 200, map[string]any{"items": s.deps.Catalog.List()})
}
func (s *Server) handleCatalogType(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	rt, err := s.deps.Catalog.Get(r.PathValue("provider"), r.PathValue("type"))
	if err != nil {
		writeErr(w, 404, "not_found", "type inconnu", nil)
		return
	}
	writeJSON(w, 200, rt)
}
func (s *Server) handleRoles(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	out := []aiRole{}
	for name, perms := range rbac.BuiltInRoles {
		names := make([]string, 0, len(perms))
		for _, perm := range perms {
			names = append(names, string(perm))
		}
		out = append(out, aiRole{Name: name, Permissions: names, BuiltIn: true})
	}
	if defs, err := s.deps.Store.ListRoleDefinitionsForTenant(r.Context(), p.TenantUID); err == nil {
		for _, d := range defs {
			out = append(out, aiRole{Name: d.Name, Permissions: d.Permissions, BuiltIn: false})
		}
	}
	_ = p
	writeJSON(w, 200, map[string]any{"items": out})
}
func (s *Server) handleOperationGet(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	op, err := s.deps.Ops.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, 404, "not_found", "opération introuvable", nil)
		return
	}
	if op.ProjectUID != "" {
		proj, err := s.deps.Store.GetProject(r.Context(), p.TenantUID, op.ProjectUID)
		if err != nil {
			_ = proj
			writeErr(w, 404, "not_found", "opération introuvable", nil)
			return
		}
	}
	writeJSON(w, 200, op)
}
func (s *Server) handleOperationsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, _, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	_ = ten
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	q := r.URL.Query()
	targetUID := strings.TrimSpace(q.Get("targetUid"))
	status := strings.TrimSpace(q.Get("status"))
	if !page.Enabled && targetUID == "" && status == "" {
		list, _ := s.deps.Ops.List(r.Context(), proj.UID)
		writeJSON(w, 200, map[string]any{"items": list})
		return
	}
	limit, offset := 0, 0
	if page.Enabled {
		limit, offset = page.Limit, page.Offset
	}
	list, total, _ := s.deps.Store.ListOperationsFilteredPage(r.Context(), proj.UID, targetUID, status, limit, offset)
	resp := map[string]any{"items": list}
	applyPageMeta(resp, page, len(list), total)
	writeJSON(w, 200, resp)
}
func (s *Server) handleAuditList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, _, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionAuditRead, rbac.Scope{Type: domain.ScopeProject, TenantUID: ten.UID, ProjectUID: proj.UID}) {
		return
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	targetUID := strings.TrimSpace(r.URL.Query().Get("targetUid"))
	if !page.Enabled {
		list, _, _ := s.deps.Store.ListAuditFilteredPage(r.Context(), ten.UID, proj.UID, targetUID, 100, 0)
		writeJSON(w, 200, map[string]any{"items": list})
		return
	}
	list, total, _ := s.deps.Store.ListAuditFilteredPage(r.Context(), ten.UID, proj.UID, targetUID, page.Limit, page.Offset)
	resp := map[string]any{"items": list}
	applyPageMeta(resp, page, len(list), total)
	writeJSON(w, 200, resp)
}
func (s *Server) handleSPCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionServicePrincipalsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil || !domain.ValidName(req.Name) {
		writeErr(w, 422, "validation_error", "nom invalide", nil)
		return
	}
	clientID, secret, hash, err := auth.NewServicePrincipalSecret()
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	sp := domain.Principal{UID: clientID, Kind: "service_principal", TenantUID: ten.UID, Name: req.Name, SecretHash: hash}
	if err := s.deps.Store.CreateServicePrincipal(r.Context(), sp); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "service principal existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "serviceprincipals.create", clientID, "service_principal", "Succeeded", nil)
	writeJSON(w, 201, map[string]any{"uid": clientID, "name": req.Name, "clientId": clientID, "clientSecret": secret})
}
func (s *Server) handleRoleAssignCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var raw map[string]string
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeErr(w, 400, "invalid_json", "JSON invalide", nil)
		return
	}
	req := struct{ PrincipalUID, Role, ScopeType, ScopeUID string }{}
	req.PrincipalUID = raw["principalUid"]
	if req.PrincipalUID == "" {
		req.PrincipalUID = raw["principal_uid"]
	}
	req.Role = raw["role"]
	req.ScopeType = raw["scopeType"]
	if req.ScopeType == "" {
		req.ScopeType = raw["scope_type"]
	}
	req.ScopeUID = raw["scopeUid"]
	if req.ScopeUID == "" {
		req.ScopeUID = raw["scope_uid"]
	}
	roleOK := rbac.ValidRole(req.Role)
	if !roleOK {
		if _, err := s.deps.Store.GetRoleDefinitionForTenant(r.Context(), ten.UID, req.Role); err == nil {
			roleOK = true
		}
	}
	if !roleOK || domain.ValidateScope(domain.ScopeType(req.ScopeType), req.ScopeUID) != nil {
		writeErr(w, 422, "validation_error", "role ou scope invalide", nil)
		return
	}
	target, err := s.deps.Store.GetPrincipal(r.Context(), req.PrincipalUID)
	if err != nil || target.TenantUID != ten.UID {
		writeErr(w, 422, "validation_error", "principal invalide", nil)
		return
	}
	if target.Kind == "managed_identity" {
		perms := rbac.BuiltInRoles[req.Role]
		if perms == nil {
			if def, derr := s.deps.Store.GetRoleDefinitionForTenant(r.Context(), ten.UID, req.Role); derr == nil {
				for _, perm := range def.Permissions {
					perms = append(perms, rbac.Action(perm))
				}
			}
		}
		for _, perm := range perms {
			if rbac.IsForbiddenForManagedIdentity(perm) {
				writeErr(w, 422, "validation_error", "rôle trop privilégié pour une identité managée ; attribuer un rôle à moindre privilège", nil)
				return
			}
		}
	}
	scopeUID := req.ScopeUID
	switch domain.ScopeType(req.ScopeType) {
	case domain.ScopeTenant:
		if req.ScopeUID != ten.UID {
			writeErr(w, 422, "validation_error", "scope tenant invalide", nil)
			return
		}
	case domain.ScopeProject:
		project, err := s.deps.Store.GetProject(r.Context(), ten.UID, req.ScopeUID)
		if err != nil {
			writeErr(w, 422, "validation_error", "scope projet invalide", nil)
			return
		}
		scopeUID = project.UID
	case domain.ScopeResourceGroup:
		found := false
		if projects, err := s.deps.Store.ListProjects(r.Context(), ten.UID); err == nil {
			for _, project := range projects {
				if group, err := s.deps.Store.GetResourceGroup(r.Context(), project.UID, req.ScopeUID); err == nil {
					found = true
					scopeUID = group.UID
					break
				}
			}
		}
		if !found {
			writeErr(w, 422, "validation_error", "scope groupe de ressources invalide", nil)
			return
		}
	case domain.ScopeResource:
		res, err := s.deps.Store.GetResource(r.Context(), req.ScopeUID)
		if err != nil || res.TenantUID != ten.UID {
			writeErr(w, 422, "validation_error", "scope ressource invalide", nil)
			return
		}
		scopeUID = res.UID
	}
	uid, _ := domain.NewUID()
	a := domain.RoleAssignment{UID: uid, PrincipalUID: req.PrincipalUID, Role: req.Role, ScopeType: req.ScopeType, ScopeUID: scopeUID, TenantUID: ten.UID}
	if err := s.deps.Store.CreateRoleAssignment(r.Context(), a); errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "assignment existant", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "roleAssignments.create", uid, "role_assignment", "Succeeded", map[string]any{"principalUid": req.PrincipalUID, "role": req.Role, "scopeType": req.ScopeType, "scopeUid": scopeUID})
	writeJSON(w, 201, a)
}
func (s *Server) handleOperationRun(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	op, err := s.deps.Ops.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, 404, "not_found", "opération introuvable", nil)
		return
	}
	proj, err := s.deps.Store.GetProject(r.Context(), p.TenantUID, op.ProjectUID)
	if err != nil {
		writeErr(w, 404, "not_found", "opération introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesAction, rbac.Scope{Type: domain.ScopeProject, TenantUID: p.TenantUID, ProjectUID: proj.UID}) {
		return
	}
	switch op.Status {
	case domain.OpSucceeded, domain.OpFailed, domain.OpCanceled:
		writeJSON(w, http.StatusOK, op)
		return
	}
	if s.deps.Resources == nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "service ressources indisponible", nil)
		return
	}
	runCtx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	go func(uid string) {
		defer cancel()
		_ = s.deps.Resources.RunOperation(runCtx, uid)
	}(op.UID)
	got, err := s.deps.Ops.Get(r.Context(), op.UID)
	if err != nil {
		got = op
	}
	w.Header().Set("Location", "/api/v1/operations/"+got.UID)
	writeJSON(w, http.StatusAccepted, got)
}

func itoa(v int64) string     { return strconv.FormatInt(v, 10) }
func parseInt(s string) int64 { v, _ := strconv.ParseInt(s, 10, 64); return v }

func (s *Server) handleProjectDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, _, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionProjectsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	if err := s.deps.Store.DeleteProject(r.Context(), proj.UID); errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "projet introuvable", nil)
		return
	} else if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "projet non vide ou verrouillé ; supprimez d'abord ses ressources et verrous", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "projects.delete", proj.UID, "project", "Succeeded", nil)
	writeJSON(w, 204, nil)
}
func (s *Server) handleGroupDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, proj, rg, ok := s.resolveOrg(w, r, p)
	if !ok {
		return
	}
	if s.forbid(w, p, rbac.ActionResourcesDelete, rbac.Scope{Type: domain.ScopeProject, TenantUID: ten.UID, ProjectUID: proj.UID}) {
		return
	}
	if err := s.deps.Store.DeleteResourceGroup(r.Context(), rg.UID); errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not_found", "resource group introuvable", nil)
		return
	} else if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "resource group non vide ou verrouillé ; supprimez d'abord ses ressources et verrous", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, proj.UID, "resourcegroups.delete", rg.UID, "resource_group", "Succeeded", nil)
	writeJSON(w, 204, nil)
}
func (s *Server) handleSPList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionServicePrincipalsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	all, _ := s.deps.Store.ListPrincipals(r.Context(), ten.UID)
	out := []domain.Principal{}
	for _, pr := range all {
		if pr.Kind == "service_principal" {
			out = append(out, pr)
		}
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	sliced, total := pageSlice(out, page)
	resp := map[string]any{"items": sliced}
	applyPageMeta(resp, page, len(sliced), total)
	writeJSON(w, 200, resp)
}
func (s *Server) handleSPDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionServicePrincipalsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	target, err := s.deps.Store.GetPrincipal(r.Context(), r.PathValue("uid"))
	if err != nil || target.TenantUID != ten.UID || target.Kind != "service_principal" {
		writeErr(w, 404, "not_found", "service principal introuvable", nil)
		return
	}
	if err := s.deps.Store.DeletePrincipal(r.Context(), target.UID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	writeJSON(w, 204, nil)
}
func (s *Server) handleRoleAssignList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	page, err := parsePageRequest(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	list, _ := s.deps.Store.ListRoleAssignments(r.Context(), ten.UID)
	sliced, total := pageSlice(list, page)
	resp := map[string]any{"items": sliced}
	applyPageMeta(resp, page, len(sliced), total)
	writeJSON(w, 200, resp)
}
func (s *Server) handleRoleAssignDelete(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionRBACManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	list, _ := s.deps.Store.ListRoleAssignments(r.Context(), ten.UID)
	found := false
	for _, a := range list {
		if a.UID == r.PathValue("uid") && (a.TenantUID == "" || a.TenantUID == ten.UID) {
			found = true
		}
	}
	if !found {
		writeErr(w, 404, "not_found", "assignment introuvable", nil)
		return
	}
	targetUID := r.PathValue("uid")
	if err := s.deps.Store.DeleteRoleAssignment(r.Context(), targetUID); err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	s.record(r, p, ten.UID, "", "roleAssignments.delete", targetUID, "role_assignment", "Succeeded", nil)
	writeJSON(w, 204, nil)
}

type aiRole struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	BuiltIn     bool     `json:"builtIn"`
}
