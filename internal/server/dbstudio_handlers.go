package server

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/dbstudio"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

// dbstudioTenantAllow resolves the tenant and accepts any of the supplied
// permissions. It is used for read endpoints such as status that are useful to
// both tenant administrators and authorized DB Studio users.
func (s *Server) dbstudioTenantAllow(w http.ResponseWriter, r *http.Request, actions ...rbac.Action) (auth.Principal, domain.Tenant, bool) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return auth.Principal{}, domain.Tenant{}, false
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	for _, action := range actions {
		if s.allowed(p, action, scope) {
			return p, ten, true
		}
	}
	writeErr(w, 403, "forbidden", "permission refusée", nil)
	return auth.Principal{}, domain.Tenant{}, false
}

func (s *Server) dbstudioInternalDomain() string {
	if value := strings.TrimSpace(s.cfg.PublicURL); value != "" {
		if idx := strings.Index(value, "://"); idx >= 0 {
			rest := value[idx+3:]
			if slash := strings.IndexByte(rest, '/'); slash >= 0 {
				rest = rest[:slash]
			}
			if colon := strings.IndexByte(rest, ':'); colon >= 0 {
				rest = rest[:colon]
			}
			if labels := strings.Split(rest, "."); len(labels) >= 2 {
				return strings.Join(labels[len(labels)-2:], ".")
			}
		}
	}
	return "home.lab"
}

func (s *Server) dbstudioEffectiveURL(ten domain.Tenant, cfg dbstudio.TenantConfig) string {
	if strings.TrimSpace(cfg.StudioURL) != "" {
		return cfg.StudioURL
	}
	return dbstudio.DefaultStudioURL(ten.UID, s.dbstudioInternalDomain())
}

func (s *Server) ensureDBStudioOIDCClient(r *http.Request, ten domain.Tenant, cfg dbstudio.TenantConfig) (domain.OAuthClient, error) {
	studioURL := s.dbstudioEffectiveURL(ten, cfg)
	redirect := strings.TrimRight(studioURL, "/") + "/api/auth/oidc/callback"
	client, err := s.deps.Store.EnsureDBStudioClient(r.Context(), ten.UID, "", redirect)
	if err != nil {
		return domain.OAuthClient{}, err
	}
	for _, role := range []domain.AppRole{{Role: "user", Description: "Utilisateur DB Studio"}, {Role: "admin", Description: "Administrateur DB Studio"}} {
		if err := s.deps.Store.CreateAppRole(r.Context(), ten.UID, client.ClientID, role.Role, role.Description); err != nil && !errors.Is(err, store.ErrConflict) {
			return domain.OAuthClient{}, err
		}
	}
	// Best-effort mapping of the conventional admins group to the Studio admin
	// role; the default user role is always emitted by the store for this client.
	if _, err := s.deps.Store.GetGroupByName(r.Context(), ten.UID, "admins"); err == nil {
		if err := s.deps.Store.CreateAppRoleMapping(r.Context(), ten.UID, client.ClientID, "admins", "admin"); err != nil && !errors.Is(err, store.ErrConflict) {
			return domain.OAuthClient{}, err
		}
	}
	return client, nil
}

func (s *Server) dbstudioGovernanceDSN(ctx context.Context, ten domain.Tenant) string {
	return dbstudio.ResolveGovernanceDSN(ctx, s.deps.Store, s.deps.Secrets, ten.UID)
}

// rotateDBStudioOIDCSecretRef rotates the value stored under each deployed
// dbstudio/studio resource's oidcClientSecret secretRef so the Studio container
// picks up the new secret on its next reconcile. It captures each previous value
// and returns the affected resources plus a best-effort rollback closure so the
// caller can restore the previous values if a later step (the OAuth hash update)
// fails, keeping the projected secret and the OAuth hash from diverging.
func (s *Server) rotateDBStudioOIDCSecretRef(ctx context.Context, ten domain.Tenant, secret string) ([]domain.Resource, func(), error) {
	noop := func() {}
	if s.deps.Store == nil || s.deps.Secrets == nil {
		return nil, noop, nil
	}
	items, err := s.deps.Store.ListResources(ctx, ten.UID, "", "")
	if err != nil {
		return nil, noop, err
	}
	type rotatedRef struct {
		ref      string
		previous []byte
	}
	var rotated []rotatedRef
	var affected []domain.Resource
	rollback := func() {
		for _, rr := range rotated {
			_, _ = s.deps.Secrets.Rotate(ctx, ten.UID, rr.ref, rr.previous)
		}
	}
	for _, res := range items {
		if res.Provider != "dbstudio" || res.Type != "studio" || res.TenantUID != ten.UID {
			continue
		}
		ref := strings.TrimSpace(res.SecretRefs["oidcClientSecret"])
		if ref == "" {
			continue
		}
		// Capture the previous value so a failed hash update can be rolled back.
		// A missing secret means the resource was never applied; nothing to
		// rotate, and it will be (re)created on the next apply.
		previous, rerr := s.deps.Secrets.Reveal(ctx, ten.UID, ref)
		if rerr != nil {
			continue
		}
		if _, err := s.deps.Secrets.Rotate(ctx, ten.UID, ref, []byte(secret)); err != nil {
			rollback()
			return nil, noop, err
		}
		rotated = append(rotated, rotatedRef{ref: ref, previous: previous})
		affected = append(affected, res)
	}
	return affected, rollback, nil
}

// reconcileDBStudioResources triggers a re-apply of the given studio resources
// so their containers pick up the rotated OIDC client secret.
func (s *Server) reconcileDBStudioResources(ctx context.Context, ten domain.Tenant, actor string, resources []domain.Resource) {
	if len(resources) == 0 {
		return
	}
	if s.dbstudioReconcileHook != nil {
		s.dbstudioReconcileHook(ctx, ten, resources)
		return
	}
	s.applyDBStudioResources(ctx, actor, resources)
}

// updateDBStudioOAuthSecret persists the rotated OAuth hash (overridable in tests).
func (s *Server) updateDBStudioOAuthSecret(ctx context.Context, tenantUID, clientID, hash string) error {
	if s.dbstudioOAuthSecretUpdateHook != nil {
		return s.dbstudioOAuthSecretUpdateHook(ctx, tenantUID, clientID, hash)
	}
	return s.deps.Store.UpdateOAuthClientSecret(ctx, tenantUID, clientID, hash)
}

func (s *Server) applyDBStudioResources(ctx context.Context, actor string, resources []domain.Resource) {
	if s.deps.Resources == nil || s.deps.Store == nil {
		return
	}
	for _, res := range resources {
		current, err := s.deps.Store.GetResource(ctx, res.UID)
		if err != nil {
			continue
		}
		// Bump the resource generation so the controller re-applies it and the
		// Studio container receives the rotated OIDC_CLIENT_SECRET on apply.
		if _, _, err := s.deps.Resources.Update(ctx, actor, current, current, false, ""); err != nil {
			_ = err // best-effort; the periodic reconcile loop retries
		}
	}
}

func (s *Server) openDBStudioPublisher(ctx context.Context, ten domain.Tenant, cfg dbstudio.TenantConfig) (*dbstudio.Publisher, error) {
	dsn := s.dbstudioGovernanceDSN(ctx, ten)
	if strings.TrimSpace(dsn) == "" || !cfg.Enabled {
		return nil, nil
	}
	if strings.TrimSpace(cfg.SealerKID) == "" || strings.TrimSpace(cfg.SealerPublicKey) == "" {
		return nil, errors.New("dbstudio: clé publique de scellement non configurée")
	}
	pub, err := base64.RawURLEncoding.DecodeString(cfg.SealerPublicKey)
	if err != nil || len(pub) != 32 {
		return nil, errors.New("dbstudio: clé publique de scellement invalide")
	}
	return dbstudio.OpenPublisher(ctx, dbstudio.GovernanceConfig{
		DSN: dsn, Schema: cfg.GovernanceSchema, KID: cfg.SealerKID, PublicKey: pub,
	})
}

func (s *Server) handleDBStudioConfigGet(w http.ResponseWriter, r *http.Request) {
	_, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsRead)
	if !ok {
		return
	}
	cfg, version, err := dbstudio.LoadTenantConfig(r.Context(), s.deps.Store, ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration DB Studio impossible", nil)
		return
	}
	w.Header().Set("ETag", `"`+itoa(version)+`"`)
	writeJSON(w, 200, map[string]any{
		"config": cfg, "version": version, "effectiveUrl": s.dbstudioEffectiveURL(ten, cfg),
		"oidcIssuer": s.identityIssuer(r, ten.UID),
	})
}

func (s *Server) handleDBStudioConfigPut(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	var cfg dbstudio.TenantConfig
	if err := decodeJSON(r, &cfg); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	// Reject secret-bearing JSON keys explicitly via the typed decode above.
	expect := int64(0)
	if tag := strings.Trim(r.Header.Get("If-Match"), `"`); tag != "" {
		expect = parseInt(tag)
	} else {
		_, current, _ := dbstudio.LoadTenantConfig(r.Context(), s.deps.Store, ten.UID)
		expect = current
	}
	saved, version, err := dbstudio.SaveTenantConfig(r.Context(), s.deps.Store, ten.UID, cfg, expect, p.UID)
	if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "version obsolète", nil)
		return
	}
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	if saved.Enabled {
		if _, err := s.ensureDBStudioOIDCClient(r, ten, saved); err != nil {
			writeErr(w, 500, "internal_error", "initialisation du client OIDC DB Studio impossible", nil)
			return
		}
	}
	s.record(r, p, ten.UID, "", "dbstudio.config.update", ten.UID, "dbstudio", "Succeeded", map[string]any{"enabled": saved.Enabled})
	w.Header().Set("ETag", `"`+itoa(version)+`"`)
	writeJSON(w, 200, map[string]any{
		"config": saved, "version": version, "effectiveUrl": s.dbstudioEffectiveURL(ten, saved),
		"oidcIssuer": s.identityIssuer(r, ten.UID),
	})
}

func (s *Server) handleDBStudioClientSecretRotate(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	cfg, _, err := dbstudio.LoadTenantConfig(r.Context(), s.deps.Store, ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration DB Studio impossible", nil)
		return
	}
	client, err := s.ensureDBStudioOIDCClient(r, ten, cfg)
	if err != nil {
		writeErr(w, 500, "internal_error", "initialisation du client OIDC DB Studio impossible", nil)
		return
	}
	secret, err := auth.NewRandomToken(32)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	hash, err := auth.HashSecret(secret)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	// Rotate the projected oidcClientSecret on every deployed dbstudio/studio
	// resource, then persist the new OAuth hash. If the hash update fails, the
	// secret refs are rolled back so the projected secret and the OAuth hash
	// never diverge.
	affected, rollback, err := s.rotateDBStudioOIDCSecretRef(r.Context(), ten, secret)
	if err != nil {
		writeErr(w, 500, "internal_error", "rotation du secret du studio impossible", nil)
		return
	}
	if err := s.updateDBStudioOAuthSecret(r.Context(), ten.UID, client.ClientID, hash); err != nil {
		rollback()
		writeErr(w, 500, "internal_error", "rotation du secret OIDC impossible", nil)
		return
	}
	s.reconcileDBStudioResources(r.Context(), ten, p.UID, affected)
	s.record(r, p, ten.UID, "", "dbstudio.client_secret.rotate", client.ClientID, "dbstudio", "Succeeded", nil)
	writeJSON(w, 200, map[string]any{
		"clientId": client.ClientID, "clientSecret": secret,
		"issuer":      s.identityIssuer(r, ten.UID),
		"redirectUri": strings.TrimRight(s.dbstudioEffectiveURL(ten, cfg), "/") + "/api/auth/oidc/callback",
	})
}

func (s *Server) handleDBStudioConnections(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSharedDBStudioUse)
	if !ok {
		return
	}
	cfg, _, err := dbstudio.LoadTenantConfig(r.Context(), s.deps.Store, ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration DB Studio impossible", nil)
		return
	}
	if !cfg.Enabled {
		writeErr(w, 403, "dbstudio_disabled", "MiniCloud Database Studio n'est pas activé", nil)
		return
	}
	projection, err := dbstudio.BuildProjection(r.Context(), s.deps.Store, ten, dbstudio.ProjectionOptions{
		Now:            time.Now,
		InternalDomain: s.dbstudioInternalDomain(),
		HostLoopback:   "127.0.0.1",
	})
	if err != nil {
		writeErr(w, 500, "internal_error", "calcul des connexions DB Studio impossible", nil)
		return
	}
	subject := dbstudio.EffectiveSubject(domain.Principal{UID: p.UID, Subject: p.Subject})
	allowed := map[string]bool{}
	for _, grant := range projection.Grants {
		if grant.Subject == subject {
			allowed[grant.ConnectionID] = true
		}
	}
	items := make([]map[string]any, 0, len(allowed))
	for _, conn := range projection.Connections {
		if !allowed[conn.ID] {
			continue
		}
		host, _ := conn.Definition["host"].(string)
		port, _ := conn.Definition["port"]
		database, _ := conn.Definition["database"].(string)
		items = append(items, map[string]any{
			"id": conn.ID, "name": conn.Name, "engine": conn.Engine, "environment": conn.Environment,
			"group": conn.Group, "project": conn.Project, "resourceGroup": conn.ResourceGroup,
			"resource": conn.ResourceName, "resourceUid": conn.ResourceUID, "database": database,
			"host": host, "port": port, "readOnly": true,
		})
	}
	writeJSON(w, 200, map[string]any{
		"items": items, "studioUrl": s.dbstudioEffectiveURL(ten, cfg),
		"readOnly": true, "subject": subject,
	})
}

func (s *Server) handleDBStudioStatus(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.dbstudioTenantAllow(w, r, rbac.ActionSettingsRead, rbac.ActionSharedDBStudioUse)
	if !ok {
		return
	}
	cfg, version, err := dbstudio.LoadTenantConfig(r.Context(), s.deps.Store, ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration DB Studio impossible", nil)
		return
	}
	status := dbstudio.Status{State: "not_configured", Message: "gouvernance DB Studio non configurée"}
	if !cfg.Enabled {
		status.State = "disabled"
		status.Message = "service désactivé"
	} else if strings.TrimSpace(s.dbstudioGovernanceDSN(r.Context(), ten)) == "" {
		// Keep not_configured when enabled but no deployed/resource DSN exists.
	} else if pub, perr := s.openDBStudioPublisher(r.Context(), ten, cfg); perr != nil {
		status.State, status.Message = "degraded", perr.Error()
	} else if pub != nil {
		defer pub.Close()
		if current, serr := pub.Status(r.Context()); serr == nil {
			status = current
		} else {
			status.State, status.Message = "unavailable", "gouvernance DB Studio indisponible"
		}
	}
	// Regular users only need to know whether Studio is usable. Detailed
	// governance diagnostics (database errors, heartbeat details, schema key
	// metadata) stay restricted to settings/read administrators.
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}
	privileged := s.allowed(p, rbac.ActionSettingsRead, scope)
	if !privileged {
		status.Message = ""
		status.InstanceID = ""
		status.ListenerState = ""
		status.SnapshotLoadedAt = nil
		status.LastSeenAt = nil
		status.ContractVersion = 0
		status.Canary = nil
	}
	writeJSON(w, 200, map[string]any{
		"config": cfg, "version": version, "effectiveUrl": s.dbstudioEffectiveURL(ten, cfg),
		"oidcIssuer": s.identityIssuer(r, ten.UID), "status": status,
	})
}

func (s *Server) handleDBStudioActivity(w http.ResponseWriter, r *http.Request) {
	_, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionAuditRead)
	if !ok {
		return
	}
	cfg, _, err := dbstudio.LoadTenantConfig(r.Context(), s.deps.Store, ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration DB Studio impossible", nil)
		return
	}
	items := []dbstudio.QueryEvent{}
	governance := "not_configured"
	if pub, perr := s.openDBStudioPublisher(r.Context(), ten, cfg); perr == nil && pub != nil {
		defer pub.Close()
		governance = "configured"
		if events, err := pub.ListQueryEvents(r.Context(), 100); err == nil {
			items = events
		} else {
			governance = "unavailable"
		}
	}
	writeJSON(w, 200, map[string]any{"items": items, "governance": governance})
}

func (s *Server) handleDBStudioResync(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	reconciler := dbstudio.NewReconciler(s.deps.Store, s.deps.Resources, s.deps.Secrets)
	result, err := reconciler.SyncTenant(r.Context(), ten)
	if err != nil {
		s.record(r, p, ten.UID, "", "dbstudio.resync", ten.UID, "dbstudio", "Failed", nil)
		writeErr(w, 503, "dbstudio_unavailable", "synchronisation DB Studio impossible", nil)
		return
	}
	s.record(r, p, ten.UID, "", "dbstudio.resync", ten.UID, "dbstudio", "Succeeded", result)
	writeJSON(w, 200, result)
}

func (s *Server) handleDBStudioAccess(w http.ResponseWriter, r *http.Request) {
	_, ten, ok := s.dbstudioTenantAllow(w, r, rbac.ActionResourcesRead, rbac.ActionSharedDBStudioUse)
	if !ok {
		return
	}
	cfg, _, err := dbstudio.LoadTenantConfig(r.Context(), s.deps.Store, ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration DB Studio impossible", nil)
		return
	}
	p, _ := s.principal(r)
	writeJSON(w, 200, map[string]any{
		"enabled": cfg.Enabled, "studioUrl": s.dbstudioEffectiveURL(ten, cfg),
		"canUse": s.allowed(p, rbac.ActionSharedDBStudioUse, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}),
	})
}
