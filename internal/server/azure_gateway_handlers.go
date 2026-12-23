package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/gatewayruntime"
	"github.com/philipota/minicloud/internal/rbac"
)

// Azure SQL/cache network gateway runtime tooling.
//
// Routes to register in server.go (or via RegisterAzureGatewayRoutes, ready to
// call from server.New):
//
//	GET    /api/v1/azure/gateways                     -> list gateway statuses
//	GET    /api/v1/azure/gateways/{resourceUid}       -> status for one resource
//	POST   /api/v1/azure/gateways                     -> start from a config body
//	POST   /api/v1/azure/gateways/start               -> start from a config body
//	POST   /api/v1/azure/gateways/{resourceUid}/start -> start/update a resource
//	POST   /api/v1/azure/gateways/{resourceUid}/stop  -> stop a resource
//	POST   /api/v1/azure/gateways/stop                -> stop by resourceUid body/query
//	DELETE /api/v1/azure/gateways/{resourceUid}       -> stop a resource
//
// The handler only exposes runtime plumbing (protocol, backend, listener,
// quotas/timeouts); token authorization is always delegated to the existing
// SQL/cache token gateways configured on the manager. Responses never include
// authorizer configuration, tokens or passwords.

type azureGatewayServerState struct {
	mu               sync.Mutex
	manager          *gatewayruntime.Manager
	owned            bool
	managerErr       error
	routesRegistered bool
}

var azureGatewayServerStates sync.Map // map[*Server]*azureGatewayServerState

func (s *Server) azureGatewayState() *azureGatewayServerState {
	if existing, ok := azureGatewayServerStates.Load(s); ok {
		return existing.(*azureGatewayServerState)
	}
	state := &azureGatewayServerState{}
	actual, _ := azureGatewayServerStates.LoadOrStore(s, state)
	return actual.(*azureGatewayServerState)
}

// AttachAzureGatewayManager injects the gateway manager used by
// AzureGatewayHandler. Passing nil clears the attachment and falls back to a
// lazily built manager backed by the server's Azure token verifier.
func (s *Server) AttachAzureGatewayManager(manager *gatewayruntime.Manager) {
	state := s.azureGatewayState()
	state.mu.Lock()
	previous := state.manager
	previousOwned := state.owned
	state.manager = manager
	state.owned = false
	state.managerErr = nil
	state.mu.Unlock()
	if previous != nil && previousOwned && previous != manager {
		_ = previous.Close()
	}
}

// NewAzureGatewayManager builds a manager configured with the server's
// MSI/SPN token verifier and the SQL/cache gateway permissions already used by
// the token handlers. Callers can attach it with AttachAzureGatewayManager.
func (s *Server) NewAzureGatewayManager() (*gatewayruntime.Manager, error) {
	return gatewayruntime.NewManager(gatewayruntime.ManagerConfig{
		TokenVerifier:           s.azureTokenVerifier(),
		SQLRequiredPermission:   string(rbac.ActionResourcesAction),
		CacheRequiredPermission: string(rbac.ActionResourcesRead),
	})
}

func (s *Server) ensureAzureGatewayManager() (*gatewayruntime.Manager, error) {
	state := s.azureGatewayState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.manager != nil {
		return state.manager, nil
	}
	if state.managerErr != nil {
		return nil, state.managerErr
	}
	manager, err := s.NewAzureGatewayManager()
	if err != nil {
		state.managerErr = err
		return nil, err
	}
	state.manager = manager
	state.owned = true
	return manager, nil
}

// AzureGatewayManager returns the attached manager or lazily builds the
// default one backed by the server's token verifier.
func (s *Server) AzureGatewayManager() *gatewayruntime.Manager {
	manager, _ := s.ensureAzureGatewayManager()
	return manager
}

// AzureGatewayHandler returns the authenticated runtime handler. Mount it on
// /api/v1/azure/gateways/ or call RegisterAzureGatewayRoutes.
func (s *Server) AzureGatewayHandler() http.Handler {
	return s.auth(s.handleAzureGateway)
}

// RegisterAzureGatewayRoutes mounts the gateway runtime API on the server
// mux. It is idempotent and can be called from server.New.
func (s *Server) RegisterAzureGatewayRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	state := s.azureGatewayState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.routesRegistered {
		return
	}
	handler := s.AzureGatewayHandler()
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodDelete} {
		s.mux.Handle(method+" /api/v1/azure/gateways", handler)
		s.mux.Handle(method+" /api/v1/azure/gateways/{rest...}", handler)
	}
	state.routesRegistered = true
}

type azureGatewayDuration time.Duration

func (d *azureGatewayDuration) UnmarshalJSON(data []byte) error {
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
		*d = azureGatewayDuration(duration)
		return nil
	}
	var nanoseconds int64
	if err := json.Unmarshal(data, &nanoseconds); err != nil {
		return err
	}
	if nanoseconds < 0 {
		return errors.New("duration must be non-negative")
	}
	*d = azureGatewayDuration(nanoseconds)
	return nil
}

type azureGatewayConfigRequest struct {
	ResourceUID        string                      `json:"resourceUid"`
	Protocol           azurecompat.GatewayProtocol `json:"protocol"`
	BackendAddress     string                      `json:"backendAddress"`
	BackendNetwork     string                      `json:"backendNetwork,omitempty"`
	ListenAddress      string                      `json:"listenAddress,omitempty"`
	DisableTLS         bool                        `json:"disableTls,omitempty"`
	HandshakeTimeout   azureGatewayDuration        `json:"handshakeTimeout,omitempty"`
	DialTimeout        azureGatewayDuration        `json:"dialTimeout,omitempty"`
	IdleTimeout        azureGatewayDuration        `json:"idleTimeout,omitempty"`
	MaxSessionDuration azureGatewayDuration        `json:"maxSessionDuration,omitempty"`
	MaxConnections     int                         `json:"maxConnections,omitempty"`
}

func (req azureGatewayConfigRequest) gatewayConfig() gatewayruntime.GatewayConfig {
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

type azureGatewayStopRequest struct {
	ResourceUID string `json:"resourceUid"`
	Resource    string `json:"resource,omitempty"`
}

func decodeAzureGatewayJSON(r *http.Request, dst any, allowEmpty bool) error {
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

func azureGatewayRequestPath(r *http.Request) string {
	path := strings.Trim(r.URL.Path, "/")
	for _, prefix := range []string{
		"api/v1/azure/gateways",
		"api/v1/azure/gateway",
		"azure/gateways",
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

func azureGatewayHTTPError(err error) (int, string, string) {
	switch {
	case errors.Is(err, gatewayruntime.ErrResourceUIDRequired),
		errors.Is(err, azurecompat.ErrGatewayProtocol),
		errors.Is(err, azurecompat.ErrGatewayBackendMissing),
		errors.Is(err, azurecompat.ErrGatewayListenerMissing):
		return http.StatusBadRequest, "InvalidRequest", "The gateway configuration is not valid."
	case errors.Is(err, gatewayruntime.ErrGatewayNotFound):
		return http.StatusNotFound, "NotFound", "The gateway could not be found."
	case errors.Is(err, gatewayruntime.ErrGatewayAlreadyRunning):
		return http.StatusConflict, "Conflict", "The gateway is already running."
	case errors.Is(err, gatewayruntime.ErrManagerClosed),
		errors.Is(err, azurecompat.ErrTokenVerifierMissing),
		errors.Is(err, azurecompat.ErrGatewayAuthorizerMissing):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "The gateway runtime is not configured."
	case errors.Is(err, gatewayruntime.ErrShutdownTimeout):
		return http.StatusGatewayTimeout, "Timeout", "The gateway did not stop in time."
	default:
		return http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
}

func (s *Server) writeAzureGatewayError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := azureGatewayHTTPError(err)
	azurecompat.WriteErrorForRequest(w, r, status, code, message)
}

func (s *Server) handleAzureGateway(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		azurecompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "Authentication is required.")
		return
	}
	action := rbac.ActionResourcesRead
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		action = rbac.ActionResourcesAction
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if !s.allowed(p, action, scope) {
		azurecompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The request is not authorized.")
		return
	}
	manager, err := s.ensureAzureGatewayManager()
	if err != nil {
		s.writeAzureGatewayError(w, r, err)
		return
	}

	relative := azureGatewayRequestPath(r)
	var parts []string
	if relative != "" {
		parts = strings.Split(relative, "/")
	}
	switch len(parts) {
	case 0:
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			writeJSON(w, http.StatusOK, map[string]any{"gateways": manager.List()})
		case http.MethodPost:
			s.startAzureGatewayFromBody(w, r, manager, "")
		default:
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case 1:
		key := parts[0]
		switch {
		case strings.EqualFold(key, "start") && r.Method == http.MethodPost:
			s.startAzureGatewayFromBody(w, r, manager, "")
		case strings.EqualFold(key, "stop") && r.Method == http.MethodPost:
			s.stopAzureGatewayFromRequest(w, r, manager, "")
		case r.Method == http.MethodGet || r.Method == http.MethodHead:
			status, found := manager.Status(key)
			if !found {
				s.writeAzureGatewayError(w, r, gatewayruntime.ErrGatewayNotFound)
				return
			}
			writeJSON(w, http.StatusOK, status)
		case r.Method == http.MethodDelete:
			s.stopAzureGateway(w, r, manager, key)
		default:
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case 2:
		uid, verb := parts[0], strings.ToLower(parts[1])
		switch verb {
		case "start":
			if r.Method != http.MethodPost {
				azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
				return
			}
			s.startAzureGatewayFromBody(w, r, manager, uid)
		case "stop":
			if r.Method != http.MethodPost && r.Method != http.MethodDelete {
				azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
				return
			}
			s.stopAzureGateway(w, r, manager, uid)
		default:
			s.writeAzureGatewayError(w, r, gatewayruntime.ErrGatewayNotFound)
		}
	default:
		s.writeAzureGatewayError(w, r, gatewayruntime.ErrGatewayNotFound)
	}
}

func (s *Server) startAzureGatewayFromBody(w http.ResponseWriter, r *http.Request, manager *gatewayruntime.Manager, pathUID string) {
	var req azureGatewayConfigRequest
	if err := decodeAzureGatewayJSON(r, &req, false); err != nil {
		azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
		return
	}
	bodyUID := strings.TrimSpace(req.ResourceUID)
	if pathUID != "" {
		if bodyUID != "" && bodyUID != pathUID {
			azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The gateway configuration is not valid.")
			return
		}
		req.ResourceUID = pathUID
	}
	status, err := manager.Start(req.gatewayConfig())
	if err != nil {
		s.writeAzureGatewayError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) stopAzureGatewayFromRequest(w http.ResponseWriter, r *http.Request, manager *gatewayruntime.Manager, pathUID string) {
	uid := strings.TrimSpace(pathUID)
	if uid == "" {
		uid = strings.TrimSpace(r.URL.Query().Get("resourceUid"))
	}
	if uid == "" {
		uid = strings.TrimSpace(r.URL.Query().Get("resource"))
	}
	if uid == "" {
		var req azureGatewayStopRequest
		if err := decodeAzureGatewayJSON(r, &req, true); err != nil {
			azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
			return
		}
		uid = strings.TrimSpace(req.ResourceUID)
		if uid == "" {
			uid = strings.TrimSpace(req.Resource)
		}
	}
	s.stopAzureGateway(w, r, manager, uid)
}

func (s *Server) stopAzureGateway(w http.ResponseWriter, r *http.Request, manager *gatewayruntime.Manager, resourceUID string) {
	if err := manager.Stop(resourceUID); err != nil {
		s.writeAzureGatewayError(w, r, err)
		return
	}
	status, found := manager.Status(resourceUID)
	if !found {
		status = gatewayruntime.GatewayStatus{ResourceUID: resourceUID, Running: false}
	}
	writeJSON(w, http.StatusOK, status)
}
