package server

import (
	"context"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
	"github.com/philipota/minicloud/internal/mfa"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/transit"
	"github.com/philipota/minicloud/internal/vault"
)

type Config struct {
	ListenAddr     string
	StateDir       string
	PublicURL      string
	InternalDomain string
	CAFile         string
	AppUID         int
	AppGID         int
}
type Deps struct {
	Store          *store.Store
	Settings       *settings.Service
	Secrets        *secrets.Service
	Vault          *vault.Service
	Transit        *transit.Service
	MFA            *mfa.Service
	Audit          *audit.Logger
	Auth           auth.Authenticator
	Tokens         *auth.TokenService
	Catalog        *catalog.Registry
	Quota          *quota.Service
	Ops            *operations.Manager
	Resources      *resources.Service
	SetupToken     string
	SigningKey     *rsa.PrivateKey
	PKI            *pki.Manager
	Jobs           *jobs.Scheduler
	SharedServices *sharedservices.Runtime
}
type routeMux struct {
	*http.ServeMux
	mu      sync.RWMutex
	methods map[string]map[string]bool
}

func newRouteMux() *routeMux {
	return &routeMux{ServeMux: http.NewServeMux(), methods: map[string]map[string]bool{}}
}

func (m *routeMux) recordPattern(pattern string) {
	if m == nil {
		return
	}
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return
	}
	method := ""
	path := pattern
	if idx := strings.IndexByte(pattern, ' '); idx > 0 {
		method = strings.ToUpper(strings.TrimSpace(pattern[:idx]))
		path = strings.TrimSpace(pattern[idx+1:])
	}
	if path == "" {
		return
	}
	if method == "" {
		method = http.MethodGet
	}
	m.mu.Lock()
	if m.methods[path] == nil {
		m.methods[path] = map[string]bool{}
	}
	m.methods[path][method] = true
	m.mu.Unlock()
}

func (m *routeMux) HandleFunc(pattern string, handler http.HandlerFunc) {
	m.recordPattern(pattern)
	m.ServeMux.HandleFunc(pattern, handler)
}

func (m *routeMux) Handle(pattern string, handler http.Handler) {
	m.recordPattern(pattern)
	m.ServeMux.Handle(pattern, handler)
}

func (m *routeMux) openAPIRouteMethods() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	if m == nil {
		return out
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for path, methods := range m.methods {
		copied := make(map[string]bool, len(methods))
		for method := range methods {
			copied[method] = true
		}
		out[path] = copied
	}
	return out
}

type Server struct {
	cfg           Config
	deps          Deps
	mux           *routeMux
	initialized   bool
	webSessions   *auth.SessionStore
	oidcMu        sync.Mutex
	oidcMgr       *auth.OIDCManager
	oidcKey       string
	idp           *auth.IdentityProvider
	pki           *pki.Manager
	builtinMu     sync.Mutex
	builtinFlows  map[string]builtinFlow
	mfaMu         sync.Mutex
	mfaFlows      map[string]mfaFlow
	passkeyMu     sync.Mutex
	passkeyFlows  map[string]passkeyFlow
	loginMu       sync.Mutex
	loginAttempts map[string]loginAttempt
	assertionMu   sync.Mutex
	assertionJTIs map[string]time.Time
	portalCSP     string
}
type ctxKey string

const principalKey ctxKey = "principal"
const webSessionKey ctxKey = "webSession"

func New(cfg Config, deps Deps) (*Server, error) {
	signingKey := deps.SigningKey
	if signingKey == nil {
		keyPath := "identity_signing_key.pem"
		if strings.TrimSpace(cfg.StateDir) != "" {
			keyPath = filepath.Join(cfg.StateDir, keyPath)
		}
		var err error
		signingKey, err = auth.LoadOrCreateSigningKey(keyPath)
		if err != nil {
			return nil, err
		}
	}
	webSessions := auth.NewSessionStore(12 * time.Hour)
	idp := auth.NewIdentityProvider(signingKey)
	if deps.Store != nil {
		webSessions = auth.NewSessionStoreWithStore(deps.Store, 12*time.Hour)
		idp = auth.NewIdentityProviderWithStore(signingKey, deps.Store)
	}
	pkiMgr := deps.PKI
	if pkiMgr == nil && strings.TrimSpace(cfg.StateDir) != "" {
		var err error
		pkiMgr, err = pki.NewManager(cfg.StateDir)
		if err != nil {
			return nil, err
		}
	}
	if pkiMgr != nil {
		if err := pkiMgr.Ensure(); err != nil {
			return nil, err
		}
	}
	s := &Server{
		cfg: cfg, deps: deps, mux: newRouteMux(), webSessions: webSessions,
		idp: idp, pki: pkiMgr, assertionJTIs: map[string]time.Time{}, builtinFlows: map[string]builtinFlow{}, mfaFlows: map[string]mfaFlow{}, loginAttempts: map[string]loginAttempt{}, portalCSP: buildPortalCSP(),
	}
	s.routes()
	if s.deps.Store != nil {
		s.SetDNSBackend(NewStoreDNSBackend(s.deps.Store))
	}
	if s.deps.Resources != nil {
		_ = s.AttachMessagingArtemis()
		s.deps.Resources.AddDeletionHook(s.cleanupDeletedResource)
	}
	rt := deps.SharedServices
	if rt == nil {
		var err error
		rt, err = sharedServicesRuntimeFromEnv()
		if err != nil {
			return nil, fmt.Errorf("sharedservices: %w", err)
		}
	}
	if rt != nil {
		s.AttachSharedServicesRuntime(rt)
	}
	if err := s.SyncManagedIdentityCertificates(context.Background()); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Server) Handler() http.Handler {
	return s.cloudSDKRouting(s.security(s.sharedServiceHostRedirect(s.mux)))
}

// sharedServiceHostRedirect routes the shared-service vanity hosts. When a
// Chat backend with a pod web target is configured, chat/groups.chat/
// share.chat.<platformHost> are reverse-proxied to the official Snikket web
// pod (portal/BOSH/WebSocket) instead of being redirected to the MiniCloud
// portal. The other shared-service hosts keep their portal redirect.
func (s *Server) sharedServiceHostRedirect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(strings.TrimSuffix(r.Host, "."))
		if idx := strings.LastIndex(host, ":"); idx > 0 {
			host = host[:idx]
		}
		if platformHost := publicHost(s.cfg.PublicURL); platformHost != "" {
			chatHosts := map[string]bool{
				"chat." + platformHost:        true,
				"groups.chat." + platformHost: true,
				"share.chat." + platformHost:  true,
			}
			if chatHosts[host] {
				adapter, configured, err := s.resolveChatAdapter()
				if err == nil && configured && adapter != nil {
					if target := adapter.WebTarget(); target != "" {
						proxy, perr := s.chatProxy(target)
						if perr != nil {
							writeErr(w, http.StatusBadGateway, "upstream_error", "service Chat momentanément indisponible", nil)
							return
						}
						proxy.ServeHTTP(w, r)
						return
					}
					http.NotFound(w, r)
					return
				}
			}
			for _, service := range []string{"chat", "meet", "vpn"} {
				if host == service+"."+platformHost {
					target := strings.TrimRight(s.cfg.PublicURL, "/") + "/platform/services?service=" + service
					http.Redirect(w, r, target, http.StatusFound)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func publicHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}
func (s *Server) security(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := sanitizeRequestID(r.Header.Get("X-Request-ID"))
		if requestID == "" {
			requestID = newServerRequestID()
		}
		r = r.WithContext(context.WithValue(r.Context(), requestIDContextKey{}, requestID))
		w.Header().Set("X-Request-ID", requestID)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		if s.portalCSP != "" {
			w.Header().Set("Content-Security-Policy", s.portalCSP)
		}
		if strings.HasPrefix(s.cfg.PublicURL, "https://") {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeErr(w http.ResponseWriter, status int, code, msg string, fields map[string]string) {
	requestID := ""
	if w != nil {
		requestID = w.Header().Get("X-Request-ID")
	}
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": msg, "fields": fields, "requestId": requestID}})
}
func decodeJSON(r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return errors.New("application/json requis")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return errors.New("données excédentaires")
	}
	return nil
}
func (s *Server) principal(r *http.Request) (auth.Principal, bool) {
	p, ok := r.Context().Value(principalKey).(auth.Principal)
	return p, ok
}
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(strings.ToLower(r.Header.Get("Authorization")), "bearer ") {
			if s.deps.Auth != nil {
				if p, err := s.deps.Auth.Authenticate(r.Context(), r); err == nil {
					next(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
					return
				}
			}
			if raw := auth.BearerToken(r); raw != "" {
				if p, ok := s.principalFromMSIToken(r.Context(), raw); ok {
					next(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
					return
				}
			}
		}
		if cookie, err := r.Cookie("minicloud_session"); err == nil {
			if sess, ok := s.webSessions.Get(cookie.Value); ok {
				principal, perr := s.deps.Store.GetPrincipal(r.Context(), sess.Principal.UID)
				if perr != nil || principal.Disabled || sess.SecurityStamp != principal.SecurityStamp {
					s.webSessions.Delete(cookie.Value)
					writeErr(w, 401, "unauthenticated", "authentification requise", nil)
					return
				}
				sess.Principal = auth.Principal{UID: principal.UID, TenantUID: principal.TenantUID, Kind: principal.Kind, Subject: principal.Subject, Email: principal.Email, Name: principal.Name, Groups: principal.Groups, SecurityStamp: principal.SecurityStamp}
				if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
					if sess.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(sess.CSRFToken), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
						writeErr(w, 403, "csrf_failed", "jeton CSRF invalide", nil)
						return
					}
				}
				ctx := context.WithValue(r.Context(), principalKey, sess.Principal)
				ctx = context.WithValue(ctx, webSessionKey, sess)
				next(w, r.WithContext(ctx))
				return
			}
		}
		writeErr(w, 401, "unauthenticated", "authentification requise", nil)
	}
}
func (s *Server) allowed(p auth.Principal, action rbac.Action, scope rbac.Scope) bool {
	if p.Kind == "managed_identity" && rbac.IsForbiddenForManagedIdentity(action) {
		return false
	}
	// App-only managed-identity tokens authorize through RBAC assignments and
	// not through delegated OAuth scopes.
	if p.ClientID != "" && p.Kind != "managed_identity" && !auth.ScopeAllowsAction(p.Scopes, string(action)) {
		return false
	}
	ctx := context.Background()
	if pr, err := s.deps.Store.GetPrincipal(ctx, p.UID); err != nil || pr.Disabled {
		return false
	}
	assignments, err := s.deps.Store.ListRoleAssignmentsFor(ctx, p.UID)
	if err != nil {
		return false
	}
	seen := map[string]bool{}
	for _, a := range assignments {
		seen[a.UID] = true
	}
	addAssignments := func(uid string) {
		list, _ := s.deps.Store.ListRoleAssignmentsFor(ctx, uid)
		for _, a := range list {
			if !seen[a.UID] {
				assignments = append(assignments, a)
				seen[a.UID] = true
			}
		}
	}
	effectiveGroups, gerr := s.deps.Store.EffectiveGroups(ctx, p.TenantUID, p.UID)
	if gerr != nil {
		effectiveGroups = p.Groups
	}
	for _, g := range effectiveGroups {
		if local, err := s.deps.Store.GetGroupByName(ctx, p.TenantUID, g); err == nil {
			addAssignments(local.UID)
		}
		// Compatibilité avec les assignments historiques stockés par nom de groupe.
		if all, err := s.deps.Store.ListRoleAssignments(ctx, p.TenantUID); err == nil {
			for _, a := range all {
				if a.PrincipalUID == g && !seen[a.UID] {
					assignments = append(assignments, a)
					seen[a.UID] = true
				}
			}
		}
	}
	customRoles := map[string][]rbac.Action{}
	if defs, err := s.deps.Store.ListRoleDefinitionsForTenant(ctx, p.TenantUID); err == nil {
		for _, d := range defs {
			perms := make([]rbac.Action, 0, len(d.Permissions))
			for _, perm := range d.Permissions {
				perms = append(perms, rbac.Action(perm))
			}
			customRoles[d.Name] = perms
		}
	}
	return rbac.AuthorizeWithRoles(assignments, p.Groups, action, scope, customRoles)
}
func (s *Server) forbid(w http.ResponseWriter, p auth.Principal, action rbac.Action, scope rbac.Scope) bool {
	if s.allowed(p, action, scope) {
		return false
	}
	writeErr(w, 403, "forbidden", "permission refusée", nil)
	return true
}
func (s *Server) record(r *http.Request, p auth.Principal, tenantUID, projectUID, action, targetUID, targetKind, result string, details map[string]any) {
	if s.deps.Audit == nil {
		return
	}
	auditDetails := map[string]any{}
	for k, v := range details {
		auditDetails[k] = v
	}
	requestID := requestIDFromContext(r.Context())
	if requestID == "" {
		requestID = r.Header.Get("X-Request-ID")
	}
	if _, exists := auditDetails["requestId"]; !exists && requestID != "" {
		auditDetails["requestId"] = requestID
	}
	_ = s.deps.Audit.Record(r.Context(), domain.AuditEvent{TenantUID: tenantUID, ProjectUID: projectUID, ActorUID: p.UID, Action: action, TargetUID: targetUID, TargetKind: targetKind, Result: result, RequestID: requestID, Details: auditDetails})
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	s.mux.HandleFunc("GET /auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("GET /auth/callback", s.handleAuthCallback)
	s.mux.HandleFunc("POST /auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("GET /identity/{tenant}/v1/.well-known/openid-configuration", s.handleIdentityDiscovery)
	s.mux.HandleFunc("GET /identity/{tenant}/v1/jwks", s.handleIdentityJWKS)
	s.mux.HandleFunc("GET /identity/{tenant}/v1/authorize", s.handleIdentityAuthorize)
	s.mux.HandleFunc("POST /identity/{tenant}/v1/authorize", s.handleIdentityAuthorize)
	s.mux.HandleFunc("POST /identity/{tenant}/v1/token", s.handleIdentityToken)
	s.mux.HandleFunc("GET /identity/{tenant}/v1/userinfo", s.handleIdentityUserinfo)
	s.mux.HandleFunc("POST /identity/{tenant}/v1/userinfo", s.handleIdentityUserinfo)
	s.mux.HandleFunc("GET /identity/{tenant}/v1/logout", s.handleIdentityLogout)
	s.mux.HandleFunc("POST /identity/{tenant}/v1/revoke", s.handleIdentityRevoke)
	s.mux.HandleFunc("POST /identity/{tenant}/v1/introspect", s.handleIdentityIntrospect)
	s.mux.HandleFunc("GET /identity/{tenant}/v2.0/.well-known/openid-configuration", s.handleIdentityDiscovery)
	s.mux.HandleFunc("GET /identity/{tenant}/v2.0/jwks", s.handleIdentityJWKS)
	s.mux.HandleFunc("GET /identity/{tenant}/v2.0/authorize", s.handleIdentityAuthorize)
	s.mux.HandleFunc("POST /identity/{tenant}/v2.0/authorize", s.handleIdentityAuthorize)
	s.mux.HandleFunc("POST /identity/{tenant}/v2.0/token", s.handleIdentityToken)
	s.mux.HandleFunc("GET /identity/{tenant}/v2.0/userinfo", s.handleIdentityUserinfo)
	s.mux.HandleFunc("POST /identity/{tenant}/v2.0/userinfo", s.handleIdentityUserinfo)
	s.mux.HandleFunc("GET /identity/{tenant}/v2.0/logout", s.handleIdentityLogout)
	s.mux.HandleFunc("POST /identity/{tenant}/v2.0/revoke", s.handleIdentityRevoke)
	s.mux.HandleFunc("POST /identity/{tenant}/v2.0/introspect", s.handleIdentityIntrospect)
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/directory/users", s.auth(s.handleDirectoryUsersList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/directory/users", s.auth(s.handleDirectoryUserCreate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/directory/users/{uid}", s.auth(s.handleDirectoryUserGet))
	s.mux.HandleFunc("PATCH /api/v1/tenants/{tenant}/directory/users/{uid}", s.auth(s.handleDirectoryUserUpdate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/directory/users/{uid}", s.auth(s.handleDirectoryUserDelete))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/directory/users/{uid}/password", s.auth(s.handleDirectoryUserPassword))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/directory/users/{uid}/mfa/reset", s.auth(s.handleUserMFAReset))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/directory/principals", s.auth(s.handleDirectoryPrincipalsList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/managedIdentities", s.auth(s.handleManagedIdentitiesList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/userAssignedIdentities", s.auth(s.handleUserAssignedIdentitiesList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/userAssignedIdentities", s.auth(s.handleUserAssignedIdentityCreate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/userAssignedIdentities/{ref}", s.auth(s.handleUserAssignedIdentityGet))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/userAssignedIdentities/{ref}", s.auth(s.handleUserAssignedIdentityDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/userAssignedIdentities/{ref}/federatedIdentityCredentials", s.auth(s.handleFederatedCredentialsList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/userAssignedIdentities/{ref}/federatedIdentityCredentials", s.auth(s.handleFederatedCredentialCreate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/userAssignedIdentities/{ref}/federatedIdentityCredentials/{name}", s.auth(s.handleFederatedCredentialDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/applications", s.auth(s.handleApplicationsList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/applications", s.auth(s.handleApplicationCreate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/applications/{clientId}", s.auth(s.handleApplicationGet))
	s.mux.HandleFunc("PATCH /api/v1/tenants/{tenant}/applications/{clientId}", s.auth(s.handleApplicationUpdate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/applications/{clientId}", s.auth(s.handleApplicationDelete))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/applications/{clientId}/secret", s.auth(s.handleApplicationRotateSecret))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/applications/{clientId}/roles", s.auth(s.handleApplicationRolesList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/applications/{clientId}/roles", s.auth(s.handleApplicationRoleCreate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/applications/{clientId}/roles/{role}", s.auth(s.handleApplicationRoleDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/applications/{clientId}/roleMappings", s.auth(s.handleApplicationMappingsList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/applications/{clientId}/roleMappings", s.auth(s.handleApplicationMappingCreate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/applications/{clientId}/roleMappings/{group}/{role}", s.auth(s.handleApplicationMappingDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/vault/sets", s.auth(s.handleVaultList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/vault/sets", s.auth(s.handleVaultCreate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/vault/sets/{uid}", s.auth(s.handleVaultGet))
	s.mux.HandleFunc("PUT /api/v1/tenants/{tenant}/vault/sets/{uid}", s.auth(s.handleVaultUpdate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/vault/sets/{uid}", s.auth(s.handleVaultDelete))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/vault/sets/{uid}/reveal", s.auth(s.handleVaultReveal))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/vault/sets/{uid}/rotate", s.auth(s.handleVaultRotate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/vault/sets/{uid}/versions", s.auth(s.handleVaultVersions))
	for _, prefix := range []string{"/api/v1/keyvault", "/api/v1/vault"} {
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPost, http.MethodPatch, http.MethodDelete} {
			s.mux.HandleFunc(method+" "+prefix+"/{vault}/{rest...}", s.auth(s.handleKeyVault))
		}
	}
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/transit/keys", s.auth(s.handleTransitList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/transit/keys", s.auth(s.handleTransitCreate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/transit/keys/{name}", s.auth(s.handleTransitGet))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/transit/keys/{name}/rotate", s.auth(s.handleTransitRotate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/transit/keys/{name}", s.auth(s.handleTransitDelete))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/transit/encrypt", s.auth(s.handleTransitEncrypt))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/transit/decrypt", s.auth(s.handleTransitDecrypt))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/transit/rewrap", s.auth(s.handleTransitRewrap))
	s.mux.HandleFunc("GET /api/v1/openapi.json", s.handleOpenAPI)
	s.mux.HandleFunc("POST /api/v1/auth/token", s.handleAuthToken)
	s.mux.HandleFunc("POST /api/v1/setup", s.handleSetup)
	s.mux.HandleFunc("GET /api/v1/me", s.auth(s.handleMe))
	s.mux.HandleFunc("GET /api/v1/me/security", s.auth(s.handleMeSecurity))
	s.mux.HandleFunc("POST /api/v1/me/password", s.auth(s.handlePasswordChange))
	s.mux.HandleFunc("GET /api/v1/me/passkeys", s.auth(s.handlePasskeyList))
	s.mux.HandleFunc("POST /api/v1/me/passkeys/register/begin", s.auth(s.handlePasskeyRegisterBegin))
	s.mux.HandleFunc("POST /api/v1/me/passkeys/register/finish", s.auth(s.handlePasskeyRegisterFinish))
	s.mux.HandleFunc("DELETE /api/v1/me/passkeys/{id}", s.auth(s.handlePasskeyDelete))
	s.mux.HandleFunc("POST /api/v1/auth/passkey/begin", s.handlePasskeyLoginBegin)
	s.mux.HandleFunc("POST /api/v1/auth/passkey/finish", s.handlePasskeyLoginFinish)
	s.mux.HandleFunc("GET /api/v1/me/mfa", s.auth(s.handleMFAStatus))
	s.mux.HandleFunc("POST /api/v1/me/mfa/totp/setup", s.auth(s.handleMFASetup))
	s.mux.HandleFunc("POST /api/v1/me/mfa/totp/confirm", s.auth(s.handleMFAConfirm))
	s.mux.HandleFunc("POST /api/v1/me/mfa/totp/disable", s.auth(s.handleMFADisable))
	s.mux.HandleFunc("POST /api/v1/me/mfa/recovery-codes/regenerate", s.auth(s.handleMFARegenerateRecovery))
	s.mux.HandleFunc("GET /api/v1/settings", s.auth(s.handleSettingsList))
	s.mux.HandleFunc("GET /api/v1/settings/{section}", s.auth(s.handleSettingsGet))
	s.mux.HandleFunc("PUT /api/v1/settings/{section}", s.auth(s.handleSettingsPut))
	s.mux.HandleFunc("DELETE /api/v1/settings/{section}", s.auth(s.handleSettingsReset))
	s.mux.HandleFunc("POST /api/v1/settings/{section}/plan", s.auth(s.handleSettingsPlan))
	s.mux.HandleFunc("GET /api/v1/tenants", s.auth(s.handleTenantsList))
	s.mux.HandleFunc("PATCH /api/v1/tenants/{tenant}", s.auth(s.handleTenantUpdate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/subscriptions", s.auth(s.handleSubscriptionsList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/subscriptions", s.auth(s.handleSubscriptionCreate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/subscriptions/{subscription}", s.auth(s.handleSubscriptionGet))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/subscriptions/{subscription}", s.auth(s.handleSubscriptionDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/subscriptions/{subscription}/projects", s.auth(s.handleSubscriptionProjectsList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/subscriptions/{subscription}/projects", s.auth(s.handleSubscriptionProjectCreate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects", s.auth(s.handleProjectsList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/projects", s.auth(s.handleProjectCreate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/projects/{project}", s.auth(s.handleProjectDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups", s.auth(s.handleGroupsList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups", s.auth(s.handleGroupCreate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}", s.auth(s.handleGroupDelete))
	s.mux.HandleFunc("GET /api/v1/catalog", s.auth(s.handleCatalog))
	s.mux.HandleFunc("GET /api/v1/services", s.auth(s.handleServices))
	s.mux.HandleFunc("GET /api/v1/platform/services", s.auth(s.handlePlatformServices))
	s.mux.HandleFunc("GET /api/v1/health", s.auth(s.handleAPIHealth))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/{service}/accounts", s.auth(s.handleSharedServiceAccountsList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/access", s.auth(s.handleSharedServicesAccess))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/chat/credential", s.auth(s.handleSharedChatCredential))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/dbstudio/config", s.auth(s.handleDBStudioConfigGet))
	s.mux.HandleFunc("PUT /api/v1/tenants/{tenant}/dbstudio/config", s.auth(s.handleDBStudioConfigPut))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/dbstudio/client-secret", s.auth(s.handleDBStudioClientSecretRotate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/dbstudio/connections", s.auth(s.handleDBStudioConnections))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/dbstudio/status", s.auth(s.handleDBStudioStatus))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/dbstudio/resync", s.auth(s.handleDBStudioResync))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/dbstudio/activity", s.auth(s.handleDBStudioActivity))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/dbstudio/access", s.auth(s.handleDBStudioAccess))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/meet/meetings", s.auth(s.handleSharedMeetCreate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/meet/meetings", s.auth(s.handleSharedMeetList))
	s.mux.HandleFunc("GET /api/v1/dns/providers", s.auth(s.handleDNSProviders))
	s.mux.HandleFunc("GET /api/v1/pki/status", s.auth(s.handlePKIStatus))
	s.mux.HandleFunc("GET /api/v1/providers/{provider}/types/{type}", s.auth(s.handleCatalogType))
	s.mux.HandleFunc("GET /api/v1/roles", s.auth(s.handleRoles))
	s.mux.HandleFunc("POST /api/v1/roles", s.auth(s.handleRoleCreate))
	s.mux.HandleFunc("PUT /api/v1/roles/{name}", s.auth(s.handleRoleUpdate))
	s.mux.HandleFunc("DELETE /api/v1/roles/{name}", s.auth(s.handleRoleDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/resources", s.auth(s.handleTenantResourcesList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/resources/{uid}", s.auth(s.handleTenantResourceGet))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/resources/{uid}/activity", s.auth(s.handleTenantResourceActivity))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/architecture", s.auth(s.handleTenantArchitecture))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/terraform", s.auth(s.handleTerraformTenant))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/terraform", s.auth(s.handleTerraformProject))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/terraform", s.auth(s.handleTerraformGroup))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/terraform", s.auth(s.handleTerraformResource))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/groups", s.auth(s.handlePrincipalGroupsList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/groups", s.auth(s.handlePrincipalGroupCreate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/groups/{uid}", s.auth(s.handlePrincipalGroupDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/groups/{uid}/members", s.auth(s.handleGroupMembersList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/groups/{uid}/members", s.auth(s.handleGroupMemberAdd))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/groups/{uid}/members/{principalUid}", s.auth(s.handleGroupMemberRemove))
	s.mux.HandleFunc("GET /api/v1/operations/{id}", s.auth(s.handleOperationGet))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/operations", s.auth(s.handleOperationsList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/audit", s.auth(s.handleAuditList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/servicePrincipals", s.auth(s.handleSPList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/servicePrincipals", s.auth(s.handleSPCreate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/servicePrincipals/{uid}", s.auth(s.handleSPDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/roleAssignments", s.auth(s.handleRoleAssignList))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/roleAssignments", s.auth(s.handleRoleAssignCreate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/roleAssignments/{uid}", s.auth(s.handleRoleAssignDelete))
	s.mux.HandleFunc("PUT /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}", s.auth(s.handleResourcePut))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}", s.auth(s.handleResourceGet))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}", s.auth(s.handleResourceDelete))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/plan", s.auth(s.handleResourcePlan))
	s.mux.HandleFunc("PUT /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/locks/{name}", s.auth(s.handleLockPut))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/locks/{name}", s.auth(s.handleLockDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/locks", s.auth(s.handleLocksList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/locks/{name}", s.auth(s.handleLockGet))
	s.mux.HandleFunc("PUT /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/resources/{uid}/locks/{name}", s.auth(s.handleResourceLockPut))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/resources/{uid}/locks/{name}", s.auth(s.handleResourceLockDelete))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/resources/{uid}/locks", s.auth(s.handleResourceLocksList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/resources/{uid}/locks/{name}", s.auth(s.handleResourceLockGet))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/secrets/{secret}/reveal", s.auth(s.handleSecretReveal))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/secrets/{secret}/rotate", s.auth(s.handleSecretRotate))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/actions/{action}", s.auth(s.handleResourceAction))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/backups", s.auth(s.handleResourceBackupCreate))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/backups", s.auth(s.handleResourceBackupsList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/backups/{backupUid}", s.auth(s.handleResourceBackupGet))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/backups/{backupUid}", s.auth(s.handleResourceBackupDelete))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials:issue", s.auth(s.handleCredentialIssue))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials", s.auth(s.handleCredentialList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials/{leaseUID}", s.auth(s.handleCredentialGet))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials/{leaseUID}/rotate", s.auth(s.handleCredentialRotate))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials/{leaseUID}", s.auth(s.handleCredentialRevoke))
	s.mux.HandleFunc("POST /api/v1/credentials/cleanup", s.auth(s.handleCredentialCleanup))
	s.mux.HandleFunc("POST /api/v1/admin/credentials/cleanup", s.auth(s.handleCredentialCleanup))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/credentials/cleanup", s.auth(s.handleCredentialCleanup))
	s.mux.HandleFunc("GET /api/v1/notify/{uid}/messages", s.auth(s.handleNotifyMessagesList))
	s.mux.HandleFunc("POST /api/v1/notify/{uid}/messages", s.auth(s.handleNotifyMessagePublish))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/resources", s.auth(s.handleResourceList))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/identity", s.auth(s.handleIdentityGet))
	s.mux.HandleFunc("PUT /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/identity", s.auth(s.handleIdentityEnable))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/identity", s.auth(s.handleIdentityDelete))
	s.mux.HandleFunc("POST /api/v1/operations/{id}/run", s.auth(s.handleOperationRun))
	for _, prefix := range []string{"/api/v1/storage/objects", "/api/v1/storage/blob", "/api/v1/objects", "/api/v1/blob"} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodHead, http.MethodDelete, http.MethodPost} {
			s.mux.HandleFunc(method+" "+prefix+"/{rest...}", s.auth(s.handleBlob))
		}
	}
	s.mux.HandleFunc("POST /api/v1/sql/token", s.handleSQLToken)
	s.mux.HandleFunc("POST /api/v1/cache/token", s.handleCacheToken)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, pattern := range []string{
			"/api/v1/resources/{rest...}",
			"/subscriptions/{rest...}",
		} {
			s.mux.HandleFunc(method+" "+pattern, s.auth(s.handleResourceAPI))
		}
	}
	s.RegisterSharedVPNRoutes()
	s.RegisterSharedMeetRoutes()
	s.RegisterSharedServicesAdminRoutes()
	s.RegisterJobRoutes()
	s.mux.HandleFunc("POST /api/v1/messaging/token", s.handleMessagingToken)
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"} {
		s.mux.HandleFunc(method+" /api/v1/messaging/{rest...}", s.auth(s.handleMessaging))
		s.mux.HandleFunc(method+" /api/v1/dns/zones/{rest...}", s.auth(s.handleDNS))
	}
	s.RegisterGatewayRoutes()
	s.RegisterMessagingRoutes()
	s.RegisterObservabilityRoutes()
	s.mux.HandleFunc("GET /", s.handlePortal)
}
func addOpenAPIMethod(paths map[string]any, path, method string) {
	path = strings.TrimSpace(path)
	method = strings.ToLower(strings.TrimSpace(method))
	if path == "" || method == "" {
		return
	}
	item, ok := paths[path].(map[string]any)
	if !ok || item == nil {
		item = map[string]any{}
		paths[path] = item
	}
	if _, exists := item[method]; exists {
		return
	}
	item[method] = map[string]any{"responses": map[string]any{"200": map[string]any{"description": "ok"}}}
}

func (s *Server) openAPIPaths() map[string]any {
	paths := map[string]any{}
	for path, methods := range s.mux.openAPIRouteMethods() {
		if path == "/" {
			continue
		}
		for method := range methods {
			addOpenAPIMethod(paths, path, method)
		}
	}
	// Concrete paths for wildcard data-plane aliases and synthetic OpenAPI
	// parameters kept for SDK compatibility.
	extra := map[string][]string{
		"/api/v1/keyvault/{vault}/secrets":                           {http.MethodGet},
		"/api/v1/keyvault/{vault}/secrets/{name}":                    {http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete},
		"/api/v1/keyvault/{vault}/secrets/{name}/versions":           {http.MethodGet},
		"/api/v1/keyvault/{vault}/secrets/{name}/{version}":          {http.MethodGet, http.MethodPatch, http.MethodDelete},
		"/api/v1/keyvault/{vault}/keys":                              {http.MethodGet},
		"/api/v1/keyvault/{vault}/keys/{name}":                       {http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete},
		"/api/v1/keyvault/{vault}/keys/{name}/versions":              {http.MethodGet},
		"/api/v1/keyvault/{vault}/keys/{name}/{version}":             {http.MethodGet, http.MethodPatch},
		"/api/v1/keyvault/{vault}/keys/{name}/{version}/{operation}": {http.MethodPost},
		"/api/v1/keyvault/{vault}/keys/{name}/{version}/encrypt":     {http.MethodPost},
		"/api/v1/keyvault/{vault}/keys/{name}/{version}/decrypt":     {http.MethodPost},
		"/api/v1/keyvault/{vault}/keys/{name}/{version}/wrapKey":     {http.MethodPost},
		"/api/v1/keyvault/{vault}/keys/{name}/{version}/unwrapKey":   {http.MethodPost},
		"/api/v1/keyvault/{vault}/keys/{name}/{version}/sign":        {http.MethodPost},
		"/api/v1/keyvault/{vault}/keys/{name}/{version}/verify":      {http.MethodPost},
		"/api/v1/keyvault/{vault}/certificates":                      {http.MethodGet},
		"/api/v1/keyvault/{vault}/certificates/{name}":               {http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete},
		"/api/v1/keyvault/{vault}/certificates/{name}/versions":      {http.MethodGet},
		"/api/v1/keyvault/{vault}/certificates/{name}/policy":        {http.MethodGet, http.MethodPut, http.MethodPatch},
		"/api/v1/storage/objects/{path...}":                          {http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPost, http.MethodDelete},
		"/api/v1/storage/blob/{path...}":                             {http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPost, http.MethodDelete},
		"/api/v1/storage/{path...}":                                  {http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPost, http.MethodDelete},
		"/api/v1/blob/{path...}":                                     {http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPost, http.MethodDelete},
		"/api/v1/resources/{resourceId...}":                          {http.MethodGet, http.MethodHead},
		"/subscriptions/{resourceId...}":                             {http.MethodGet, http.MethodHead},
		"/api/v1/messaging/":                                         {http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete},
		"/api/v1/dns/zones/":                                         {http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete},
		"/api/v1/gateways":                                           {http.MethodGet, http.MethodHead, http.MethodPost, http.MethodDelete},
		"/api/v1/gateways/{rest...}":                                 {http.MethodGet, http.MethodHead, http.MethodPost, http.MethodDelete},
		"/api/v1/mqtt/endpoints":                                     {http.MethodGet},
		"/api/v1/mqtt/authorize":                                     {http.MethodPost},
	}
	for path, methods := range extra {
		for _, method := range methods {
			addOpenAPIMethod(paths, path, method)
		}
	}
	return paths
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]any{"title": "MiniCloud API", "version": "0.1.0"},
		"paths":   s.openAPIPaths(),
	})
}

func (s *Server) consumeAssertionJTI(jti string, exp time.Time) bool {
	jti = strings.TrimSpace(jti)
	if jti == "" {
		return false
	}
	now := time.Now().UTC()
	if exp.IsZero() || now.After(exp) {
		return false
	}
	if s.deps.Store != nil {
		return s.deps.Store.PutAuthFlow(context.Background(), "assertion-jti", jti, []byte(`{"replay":true}`), exp) == nil
	}
	s.assertionMu.Lock()
	defer s.assertionMu.Unlock()
	for key, expiry := range s.assertionJTIs {
		if now.After(expiry) {
			delete(s.assertionJTIs, key)
		}
	}
	if _, exists := s.assertionJTIs[jti]; exists {
		return false
	}
	s.assertionJTIs[jti] = exp
	return true
}
