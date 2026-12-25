package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/gatewayruntime"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/store"
)

// Cloud SQL/cache network gateway runtime tooling.
//
// Routes to register in server.go (or via RegisterGatewayRoutes, ready to
// call from server.New):
//
//	GET    /api/v1/gateways                     -> list gateway statuses
//	GET    /api/v1/gateways/{resourceUid}       -> status for one resource
//	POST   /api/v1/gateways                     -> start from a config body
//	POST   /api/v1/gateways/start               -> start from a config body
//	POST   /api/v1/gateways/{resourceUid}/start -> start/update a resource
//	POST   /api/v1/gateways/{resourceUid}/stop  -> stop a resource
//	POST   /api/v1/gateways/stop                -> stop by resourceUid body/query
//	DELETE /api/v1/gateways/{resourceUid}       -> stop a resource
//
// The handler only exposes runtime plumbing (protocol, backend, listener,
// quotas/timeouts); token authorization is always delegated to the existing
// SQL/cache token gateways configured on the manager. Responses never include
// authorizer configuration, tokens or passwords.

type gatewayServerState struct {
	mu               sync.Mutex
	manager          *gatewayruntime.Manager
	owned            bool
	managerErr       error
	routesRegistered bool
	claimsMu         sync.Mutex
	claims           map[string]string
}

var gatewayServerStates sync.Map // map[*Server]*gatewayServerState

func (s *Server) gatewayState() *gatewayServerState {
	if existing, ok := gatewayServerStates.Load(s); ok {
		return existing.(*gatewayServerState)
	}
	state := &gatewayServerState{}
	actual, _ := gatewayServerStates.LoadOrStore(s, state)
	return actual.(*gatewayServerState)
}

// AttachGatewayManager injects the gateway manager used by
// GatewayHandler. Passing nil clears the attachment and falls back to a
// lazily built manager backed by the server's Cloud token verifier.
func (s *Server) AttachGatewayManager(manager *gatewayruntime.Manager) {
	state := s.gatewayState()
	state.mu.Lock()
	previous := state.manager
	previousOwned := state.owned
	state.manager = manager
	state.owned = false
	state.managerErr = nil
	state.mu.Unlock()
	if previous != manager {
		state.claimsMu.Lock()
		state.claims = nil
		state.claimsMu.Unlock()
	}
	if previous != nil && previousOwned && previous != manager {
		_ = previous.Close()
	}
}

// NewGatewayManager builds a manager configured with the server's
// MSI/SPN token verifier and the SQL/cache gateway permissions already used by
// the token handlers. Callers can attach it with AttachGatewayManager.
func (s *Server) NewGatewayManager() (*gatewayruntime.Manager, error) {
	return gatewayruntime.NewManager(gatewayruntime.ManagerConfig{
		TokenVerifier:            s.tokenVerifier(),
		TokenVerifierForResource: s.gatewayTokenVerifier,
		SQLRequiredPermission:    string(rbac.ActionResourcesAction),
		CacheRequiredPermission:  string(rbac.ActionResourcesRead),
	})
}

func (s *Server) gatewayTokenVerifier(resourceUID string, protocol cloudcompat.GatewayProtocol) cloudcompat.TokenVerifier {
	return cloudcompat.TokenVerifierFunc(func(ctx context.Context, raw string) (cloudcompat.TokenClaims, error) {
		claims, err := s.tokenVerifier().VerifyToken(ctx, raw)
		if err != nil {
			return cloudcompat.TokenClaims{}, err
		}
		principalID := firstNonEmpty(claims.ObjectID, claims.ClientID, claims.Subject)
		identity := cloudcompat.TokenIdentity{
			Kind: claims.Kind, PrincipalID: strings.TrimSpace(principalID), TenantID: claims.TenantID,
		}
		action := rbac.ActionResourcesAction
		if protocol == cloudcompat.GatewayProtocolValkey {
			action = rbac.ActionResourcesRead
		}
		if !s.authorizeCloudToken(ctx, identity, action, resourceUID) {
			return cloudcompat.TokenClaims{}, cloudcompat.ErrTokenScope
		}
		return claims, nil
	})
}

func (s *Server) ensureGatewayManager() (*gatewayruntime.Manager, error) {
	state := s.gatewayState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.manager != nil {
		return state.manager, nil
	}
	if state.managerErr != nil {
		return nil, state.managerErr
	}
	manager, err := s.NewGatewayManager()
	if err != nil {
		state.managerErr = err
		return nil, err
	}
	state.manager = manager
	state.owned = true
	return manager, nil
}

// GatewayManager returns the attached manager or lazily builds the
// default one backed by the server's token verifier.
func (s *Server) GatewayManager() *gatewayruntime.Manager {
	manager, _ := s.ensureGatewayManager()
	return manager
}

// GatewayHandler returns the authenticated runtime handler. Mount it on
// /api/v1/gateways/ or call RegisterGatewayRoutes.
func (s *Server) GatewayHandler() http.Handler {
	return s.auth(s.handleGateway)
}

// RegisterGatewayRoutes mounts the gateway runtime API on the server
// mux. It is idempotent and can be called from server.New.
func (s *Server) RegisterGatewayRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	state := s.gatewayState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.routesRegistered {
		return
	}
	handler := s.GatewayHandler()
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodDelete} {
		s.mux.Handle(method+" /api/v1/gateways", handler)
		s.mux.Handle(method+" /api/v1/gateways/{rest...}", handler)
	}
	state.routesRegistered = true
}

type gatewayDuration time.Duration

func (d *gatewayDuration) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*d = 0
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		if strings.TrimSpace(raw) == "" {
			*d = 0
			return nil
		}
		duration, err := time.ParseDuration(raw)
		if err != nil {
			return err
		}
		if duration < 0 {
			return errors.New("duration must be non-negative")
		}
		*d = gatewayDuration(duration)
		return nil
	}
	var nanoseconds int64
	if err := json.Unmarshal(data, &nanoseconds); err != nil {
		return err
	}
	if nanoseconds < 0 {
		return errors.New("duration must be non-negative")
	}
	*d = gatewayDuration(nanoseconds)
	return nil
}

type gatewayConfigRequest struct {
	ResourceUID        string                      `json:"resourceUid"`
	Protocol           cloudcompat.GatewayProtocol `json:"protocol"`
	BackendAddress     string                      `json:"backendAddress"`
	BackendNetwork     string                      `json:"backendNetwork,omitempty"`
	ListenAddress      string                      `json:"listenAddress,omitempty"`
	DisableTLS         bool                        `json:"disableTls,omitempty"`
	HandshakeTimeout   gatewayDuration             `json:"handshakeTimeout,omitempty"`
	DialTimeout        gatewayDuration             `json:"dialTimeout,omitempty"`
	IdleTimeout        gatewayDuration             `json:"idleTimeout,omitempty"`
	MaxSessionDuration gatewayDuration             `json:"maxSessionDuration,omitempty"`
	MaxConnections     int                         `json:"maxConnections,omitempty"`
}

func (req gatewayConfigRequest) gatewayConfig() gatewayruntime.GatewayConfig {
	return gatewayruntime.GatewayConfig{
		ResourceUID:        strings.TrimSpace(req.ResourceUID),
		Protocol:           req.Protocol,
		BackendAddress:     strings.TrimSpace(req.BackendAddress),
		BackendNetwork:     strings.TrimSpace(req.BackendNetwork),
		ListenAddress:      strings.TrimSpace(req.ListenAddress),
		DisableTLS:         req.DisableTLS,
		HandshakeTimeout:   time.Duration(req.HandshakeTimeout),
		DialTimeout:        time.Duration(req.DialTimeout),
		IdleTimeout:        time.Duration(req.IdleTimeout),
		MaxSessionDuration: time.Duration(req.MaxSessionDuration),
		MaxConnections:     req.MaxConnections,
	}
}

type gatewayStopRequest struct {
	ResourceUID string `json:"resourceUid"`
	Resource    string `json:"resource,omitempty"`
}

func validateGatewayConfig(req gatewayConfigRequest) error {
	if host, _, err := net.SplitHostPort(strings.TrimSpace(req.ListenAddress)); req.ListenAddress != "" && err == nil {
		if !isLoopbackHost(host) {
			return errors.New("listenAddress doit être une adresse de boucle locale")
		}
	} else if strings.TrimSpace(req.ListenAddress) != "" {
		return errors.New("listenAddress invalide")
	}
	backend := strings.TrimSpace(req.BackendAddress)
	if backend == "" {
		return errors.New("backendAddress requis")
	}
	host, _, err := net.SplitHostPort(backend)
	if err != nil {
		return errors.New("backendAddress invalide")
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()) {
		return errors.New("backendAddress interdit")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return ip != nil && ip.IsLoopback()
}

func decodeGatewayJSON(r *http.Request, dst any, allowEmpty bool) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return errors.New("application/json required")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(body)) == "" {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is empty")
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

func gatewayRequestPath(r *http.Request) string {
	path := strings.Trim(r.URL.Path, "/")
	for _, prefix := range []string{
		"api/v1/gateways",
		"api/v1/gateways",
		"api/v1/gateway",
		"gateways",
	} {
		if path == prefix {
			return ""
		}
		if strings.HasPrefix(path, prefix+"/") {
			return strings.TrimPrefix(path, prefix+"/")
		}
	}
	return path
}

func gatewayHTTPError(err error) (int, string, string) {
	switch {
	case errors.Is(err, gatewayruntime.ErrResourceUIDRequired),
		errors.Is(err, cloudcompat.ErrGatewayProtocol),
		errors.Is(err, cloudcompat.ErrGatewayBackendMissing),
		errors.Is(err, cloudcompat.ErrGatewayListenerMissing):
		return http.StatusBadRequest, "InvalidRequest", "The gateway configuration is not valid."
	case errors.Is(err, gatewayruntime.ErrGatewayNotFound):
		return http.StatusNotFound, "NotFound", "The gateway could not be found."
	case errors.Is(err, gatewayruntime.ErrGatewayAlreadyRunning):
		return http.StatusConflict, "Conflict", "The gateway is already running."
	case errors.Is(err, gatewayruntime.ErrManagerClosed),
		errors.Is(err, cloudcompat.ErrTokenVerifierMissing),
		errors.Is(err, cloudcompat.ErrGatewayAuthorizerMissing):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "The gateway runtime is not configured."
	case errors.Is(err, gatewayruntime.ErrShutdownTimeout):
		return http.StatusGatewayTimeout, "Timeout", "The gateway did not stop in time."
	default:
		return http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
}

func (s *Server) writeGatewayError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := gatewayHTTPError(err)
	cloudcompat.WriteErrorForRequest(w, r, status, code, message)
}

func (s *Server) claimGatewayResource(resourceUID, tenantUID string) {
	resourceUID = strings.TrimSpace(resourceUID)
	tenantUID = strings.TrimSpace(tenantUID)
	if resourceUID == "" || tenantUID == "" {
		return
	}
	state := s.gatewayState()
	state.claimsMu.Lock()
	if state.claims == nil {
		state.claims = map[string]string{}
	}
	state.claims[resourceUID] = tenantUID
	state.claimsMu.Unlock()
}

func (s *Server) claimedGatewayTenant(resourceUID string) (string, bool) {
	state := s.gatewayState()
	state.claimsMu.Lock()
	owner, ok := state.claims[strings.TrimSpace(resourceUID)]
	state.claimsMu.Unlock()
	return owner, ok
}

func gatewayResourceScope(res domain.Resource) rbac.Scope {
	return rbac.Scope{
		Type:             domain.ScopeResource,
		TenantUID:        res.TenantUID,
		ProjectUID:       res.ProjectUID,
		ResourceGroupUID: res.GroupUID,
		ResourceUID:      res.UID,
	}
}

// authorizeGatewayResource ensures a gateway resource UID belongs to the
// caller's tenant and scope. Runtime-only UIDs that are not registered in the
// store remain accepted for backward compatibility, but only for one tenant:
// the first tenant claiming them excludes every other tenant.
func (s *Server) authorizeGatewayResource(w http.ResponseWriter, r *http.Request, p auth.Principal, resourceUID string) bool {
	resourceUID = strings.TrimSpace(resourceUID)
	if resourceUID == "" {
		return true
	}
	if s.deps.Store != nil {
		res, err := s.deps.Store.GetResource(r.Context(), resourceUID)
		switch {
		case err == nil:
			if strings.TrimSpace(res.TenantUID) != strings.TrimSpace(p.TenantUID) {
				s.writeGatewayError(w, r, gatewayruntime.ErrGatewayNotFound)
				return false
			}
			if !s.allowed(p, rbac.ActionProvidersManage, gatewayResourceScope(res)) {
				cloudcompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The request is not authorized.")
				return false
			}
			return true
		case errors.Is(err, store.ErrNotFound):
			// fall through to runtime-only claim check
		default:
			s.writeGatewayError(w, r, gatewayruntime.ErrGatewayNotFound)
			return false
		}
	}
	if owner, ok := s.claimedGatewayTenant(resourceUID); ok && owner != strings.TrimSpace(p.TenantUID) {
		s.writeGatewayError(w, r, gatewayruntime.ErrGatewayNotFound)
		return false
	}
	return true
}

func (s *Server) filteredGateways(ctx context.Context, p auth.Principal, all []gatewayruntime.GatewayStatus) []gatewayruntime.GatewayStatus {
	owned := map[string]bool{}
	if s.deps.Store != nil {
		if resources, err := s.deps.Store.ListResources(ctx, p.TenantUID, "", ""); err == nil {
			for _, res := range resources {
				if s.allowed(p, rbac.ActionProvidersManage, gatewayResourceScope(res)) {
					owned[res.UID] = true
				}
			}
		}
	}
	out := make([]gatewayruntime.GatewayStatus, 0, len(all))
	for _, status := range all {
		uid := strings.TrimSpace(status.ResourceUID)
		if owned[uid] {
			out = append(out, status)
			continue
		}
		if s.deps.Store != nil {
			if _, err := s.deps.Store.GetResource(ctx, uid); err == nil || !errors.Is(err, store.ErrNotFound) {
				continue
			}
		}
		if owner, ok := s.claimedGatewayTenant(uid); ok && owner == strings.TrimSpace(p.TenantUID) {
			out = append(out, status)
		}
	}
	return out
}

func (s *Server) handleGateway(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "Authentication is required.")
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if !s.allowed(p, rbac.ActionProvidersManage, scope) {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The request is not authorized.")
		return
	}
	manager, err := s.ensureGatewayManager()
	if err != nil {
		s.writeGatewayError(w, r, err)
		return
	}

	relative := gatewayRequestPath(r)
	var parts []string
	if relative != "" {
		parts = strings.Split(relative, "/")
	}
	switch len(parts) {
	case 0:
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			writeJSON(w, http.StatusOK, map[string]any{"gateways": s.filteredGateways(r.Context(), p, manager.List())})
		case http.MethodPost:
			s.startGatewayFromBody(w, r, manager, "")
		default:
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case 1:
		key := parts[0]
		switch {
		case strings.EqualFold(key, "start") && r.Method == http.MethodPost:
			s.startGatewayFromBody(w, r, manager, "")
		case strings.EqualFold(key, "stop") && r.Method == http.MethodPost:
			s.stopGatewayFromRequest(w, r, manager, "")
		case r.Method == http.MethodGet || r.Method == http.MethodHead:
			if !s.authorizeGatewayResource(w, r, p, key) {
				return
			}
			status, found := manager.Status(key)
			if !found {
				s.writeGatewayError(w, r, gatewayruntime.ErrGatewayNotFound)
				return
			}
			writeJSON(w, http.StatusOK, status)
		case r.Method == http.MethodDelete:
			s.stopGateway(w, r, manager, key)
		default:
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case 2:
		uid, verb := parts[0], strings.ToLower(parts[1])
		switch verb {
		case "start":
			if r.Method != http.MethodPost {
				cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
				return
			}
			s.startGatewayFromBody(w, r, manager, uid)
		case "stop":
			if r.Method != http.MethodPost && r.Method != http.MethodDelete {
				cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
				return
			}
			s.stopGateway(w, r, manager, uid)
		default:
			s.writeGatewayError(w, r, gatewayruntime.ErrGatewayNotFound)
		}
	default:
		s.writeGatewayError(w, r, gatewayruntime.ErrGatewayNotFound)
	}
}

func (s *Server) startGatewayFromBody(w http.ResponseWriter, r *http.Request, manager *gatewayruntime.Manager, pathUID string) {
	var req gatewayConfigRequest
	if err := decodeGatewayJSON(r, &req, false); err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
		return
	}
	bodyUID := strings.TrimSpace(req.ResourceUID)
	if pathUID != "" {
		if bodyUID != "" && bodyUID != pathUID {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The gateway configuration is not valid.")
			return
		}
		req.ResourceUID = pathUID
	}
	if err := validateGatewayConfig(req); err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", err.Error())
		return
	}
	p, _ := s.principal(r)
	if !s.authorizeGatewayResource(w, r, p, req.ResourceUID) {
		return
	}
	status, err := manager.Start(req.gatewayConfig())
	if err != nil {
		s.writeGatewayError(w, r, err)
		return
	}
	s.claimGatewayResource(req.ResourceUID, p.TenantUID)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) stopGatewayFromRequest(w http.ResponseWriter, r *http.Request, manager *gatewayruntime.Manager, pathUID string) {
	uid := strings.TrimSpace(pathUID)
	if uid == "" {
		uid = strings.TrimSpace(r.URL.Query().Get("resourceUid"))
	}
	if uid == "" {
		uid = strings.TrimSpace(r.URL.Query().Get("resource"))
	}
	if uid == "" {
		var req gatewayStopRequest
		if err := decodeGatewayJSON(r, &req, true); err != nil {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
			return
		}
		uid = strings.TrimSpace(req.ResourceUID)
		if uid == "" {
			uid = strings.TrimSpace(req.Resource)
		}
	}
	s.stopGateway(w, r, manager, uid)
}

func (s *Server) stopGateway(w http.ResponseWriter, r *http.Request, manager *gatewayruntime.Manager, resourceUID string) {
	p, _ := s.principal(r)
	if !s.authorizeGatewayResource(w, r, p, resourceUID) {
		return
	}
	if err := manager.Stop(resourceUID); err != nil {
		s.writeGatewayError(w, r, err)
		return
	}
	status, found := manager.Status(resourceUID)
	if !found {
		status = gatewayruntime.GatewayStatus{ResourceUID: resourceUID, Running: false}
	}
	writeJSON(w, http.StatusOK, status)
}
