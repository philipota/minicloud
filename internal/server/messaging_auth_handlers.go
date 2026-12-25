package server

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/messagingendpoint"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/rbac"
)

// Cloud messaging MQTT 5 / multi-protocol access bridge.
//
// Routes to register in server.go (not modified by this workshop; call
// RegisterMessagingRoutes from server.New to mount them):
//
//	POST /api/v1/mqtt/authorize -> s.MQTTHandler()
//	POST /api/v1/messaging/authorize -> s.MessagingAuthorizeHandler()
//	GET  /api/v1/mqtt/endpoints       -> s.MessagingEndpointsHandler()
//
// Authentication is delegated to existing managed accounts/clients (injected
// credential verifier), verified client certificates and the shared Service
// Bus MSI/SPN/JWT token gateway; authorization always goes through the same
// messagingendpoint.AccessController (tenant, RBAC, ACL, quotas) for AMQP, JMS,
// MQTT 5 and HTTP management. Responses and audit never contain tokens,
// passwords, certificates or verifier diagnostics.
//
// Limits: Artemis remains the broker and wire engine. This HTTP bridge validates
// MQTT 5 connections and broker operations for adapters; it does not implement
// the MQTT 5 wire protocol or publish messages by itself, and native clients
// still connect directly to the Artemis MQTT 5/TLS acceptor.

type messagingAccessServerState struct {
	mu               sync.Mutex
	controller       *messagingendpoint.AccessController
	credentials      MQTTCredentialVerifier
	routesRegistered bool
}

var messagingAccessServerStates sync.Map // map[*Server]*messagingAccessServerState

func (s *Server) messagingAccessState() *messagingAccessServerState {
	if existing, ok := messagingAccessServerStates.Load(s); ok {
		return existing.(*messagingAccessServerState)
	}
	state := &messagingAccessServerState{}
	actual, _ := messagingAccessServerStates.LoadOrStore(s, state)
	return actual.(*messagingAccessServerState)
}

// MQTTCredentialVerifier validates managed messaging accounts/clients and
// verified client certificates. Implementations must not return secret
// material in errors; this handler never echoes verifier diagnostics.
type MQTTCredentialVerifier interface {
	AuthenticatePassword(ctx context.Context, namespace, username, password string) (messagingendpoint.Identity, error)
	AuthenticateClientCertificate(ctx context.Context, namespace, clientID string, cert *x509.Certificate) (messagingendpoint.Identity, error)
}

// SetMessagingAccessController injects the shared multi-protocol access
// controller used by the MQTT/messaging authorization bridge.
func (s *Server) SetMessagingAccessController(controller *messagingendpoint.AccessController) {
	state := s.messagingAccessState()
	state.mu.Lock()
	state.controller = controller
	state.mu.Unlock()
}

// SetMessagingCredentialVerifier injects the managed account/client and
// client-certificate verifier used by the MQTT/messaging authorization bridge.
func (s *Server) SetMessagingCredentialVerifier(verifier MQTTCredentialVerifier) {
	state := s.messagingAccessState()
	state.mu.Lock()
	state.credentials = verifier
	state.mu.Unlock()
}

func (s *Server) messagingAccessAdapters() (*messagingendpoint.AccessController, MQTTCredentialVerifier) {
	state := s.messagingAccessState()
	state.mu.Lock()
	controller, credentials := state.controller, state.credentials
	state.mu.Unlock()
	return controller, credentials
}

// MQTTHandler returns the MQTT 5 authorization bridge handler. It enforces
// MQTT 5 protocol version and mandatory TLS before delegating access checks to
// the shared multi-protocol controller. Mount it on
// POST /api/v1/mqtt/authorize.
func (s *Server) MQTTHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleMessagingAuthorize(w, r, messagingendpoint.ProtocolMQTT5)
	})
}

// MessagingAuthorizeHandler returns the generic protocol authorization
// handler used for parity across AMQP, JMS, MQTT 5 and HTTP management.
func (s *Server) MessagingAuthorizeHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleMessagingAuthorize(w, r, "")
	})
}

// MessagingEndpointsHandler returns the authenticated endpoint discovery
// handler for a messaging/broker resource to be wired on
// GET /api/v1/mqtt/endpoints.
func (s *Server) MessagingEndpointsHandler() http.Handler {
	return s.auth(s.handleMessagingEndpoints)
}

// RegisterMessagingRoutes mounts the additive messaging bridge routes on the
// server mux. It is idempotent and ready to be called from server.New.
func (s *Server) RegisterMessagingRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	state := s.messagingAccessState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.routesRegistered {
		return
	}
	s.mux.Handle("POST /api/v1/mqtt/authorize", s.MQTTHandler())
	s.mux.Handle("POST /api/v1/messaging/authorize", s.MessagingAuthorizeHandler())
	s.mux.Handle("GET /api/v1/mqtt/endpoints", s.MessagingEndpointsHandler())
	state.routesRegistered = true
}

type messagingAuthorizeRequest struct {
	Protocol        string `json:"protocol,omitempty"`
	Namespace       string `json:"namespace,omitempty"`
	ClientID        string `json:"clientId,omitempty"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	Token           string `json:"token,omitempty"`
	AuthMethod      string `json:"authMethod,omitempty"`
	Operation       string `json:"operation,omitempty"`
	DestinationKind string `json:"destinationKind,omitempty"`
	Destination     string `json:"destination,omitempty"`
	Subscription    string `json:"subscription,omitempty"`
	ProtocolVersion int    `json:"protocolVersion,omitempty"`
	TLS             *bool  `json:"tls,omitempty"`
}

type messagingAuthorizePrincipal struct {
	Kind        string `json:"kind,omitempty"`
	PrincipalID string `json:"principalId"`
	TenantID    string `json:"tenantId"`
}

type messagingAuthorizeResponse struct {
	Authenticated   bool                              `json:"authenticated"`
	Allowed         bool                              `json:"allowed"`
	Protocol        messagingendpoint.Protocol        `json:"protocol"`
	Namespace       string                            `json:"namespace"`
	Operation       string                            `json:"operation"`
	AuthMethod      string                            `json:"authMethod"`
	TLS             bool                              `json:"tls"`
	DestinationKind messagingendpoint.DestinationKind `json:"destinationKind,omitempty"`
	Destination     string                            `json:"destination,omitempty"`
	Subscription    string                            `json:"subscription,omitempty"`
	Principal       messagingAuthorizePrincipal       `json:"principal"`
}

func messagingRequestTLS(r *http.Request, explicit *bool) bool {
	if explicit != nil {
		return *explicit
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func messagingAuthorizeHTTPError(err error) (int, string, string) {
	switch {
	case errors.Is(err, messagingendpoint.ErrTLSRequired):
		return http.StatusBadRequest, "InvalidRequest", "TLS is required for MQTT 5."
	case errors.Is(err, messagingendpoint.ErrUnsupportedProtocol),
		errors.Is(err, messagingendpoint.ErrInvalidAuthMethod),
		errors.Is(err, messagingendpoint.ErrInvalidAccessRequest):
		return http.StatusBadRequest, "InvalidRequest", "The messaging request is not valid."
	case errors.Is(err, messagingendpoint.ErrNamespaceNotFound):
		return http.StatusNotFound, "NotFound", "The messaging namespace could not be found."
	case errors.Is(err, messagingendpoint.ErrUnauthenticated):
		return http.StatusUnauthorized, "AuthenticationFailed", "The messaging authentication is missing or invalid."
	case errors.Is(err, messagingendpoint.ErrTenantMismatch),
		errors.Is(err, messagingendpoint.ErrNotAuthorized),
		errors.Is(err, messagingendpoint.ErrACLDenied):
		return http.StatusForbidden, "AuthorizationFailed", "The request is not authorized for this messaging operation."
	case errors.Is(err, messagingendpoint.ErrQuotaExceeded):
		return http.StatusTooManyRequests, "TooManyRequests", "The messaging quota has been exceeded."
	case errors.Is(err, messagingendpoint.ErrAuthorizerMissing):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "Messaging access control is not configured."
	default:
		return http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
}

func (s *Server) handleMessagingAuthorize(w http.ResponseWriter, r *http.Request, forcedProtocol messagingendpoint.Protocol) {
	recorder := &dnsStatusWriter{ResponseWriter: w}
	var (
		identity    *messagingendpoint.Identity
		protocol    messagingendpoint.Protocol
		namespace   string
		operation   string
		authMethod  string
		destination messagingendpoint.Destination
	)
	defer func() {
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		result := "Succeeded"
		if status >= 400 {
			result = "Failed"
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			result = "Denied"
		}
		principal := auth.Principal{}
		tenantUID := ""
		if identity != nil {
			principal.UID = identity.PrincipalID
			principal.TenantUID = identity.TenantID
			principal.Kind = identity.Kind
			tenantUID = identity.TenantID
		}
		details := map[string]any{
			"status":   status,
			"protocol": string(protocol),
		}
		if namespace != "" {
			details["namespace"] = namespace
		}
		if operation != "" {
			details["operation"] = operation
		}
		if authMethod != "" {
			details["authMethod"] = authMethod
		}
		if destination.Name != "" {
			details["destinationKind"] = string(destination.Kind)
			details["destination"] = destination.Name
		}
		s.record(r, principal, tenantUID, "", "messaging.authorize", "", "messaging_namespace", result, details)
	}()
	w = recorder

	if r.Method != http.MethodPost {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		return
	}
	var req messagingAuthorizeRequest
	if err := decodeMessagingJSON(r, &req); err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
		return
	}
	namespace = strings.TrimSpace(req.Namespace)
	if forcedProtocol != "" {
		protocol, _ = messagingendpoint.NormalizeProtocol(string(forcedProtocol))
	} else {
		parsed, err := messagingendpoint.NormalizeProtocol(req.Protocol)
		if err != nil {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The messaging protocol is not supported.")
			return
		}
		protocol = parsed
	}
	if protocol == messagingendpoint.ProtocolMQTT5 && req.ProtocolVersion != 0 && req.ProtocolVersion != 5 {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "MQTT 5 requires protocolVersion 5.")
		return
	}
	rawOperation := strings.TrimSpace(req.Operation)
	if rawOperation == "" {
		rawOperation = string(messagingendpoint.OperationConnect)
	}
	op, err := messagingendpoint.ParseOperation(rawOperation)
	if err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The messaging operation is not supported.")
		return
	}
	operation = string(op)

	credential := strings.TrimSpace(req.Token)
	if credential == "" {
		credential = auth.BearerToken(r)
	}
	rawMethod := strings.TrimSpace(req.AuthMethod)
	if rawMethod == "" {
		switch {
		case credential != "":
			rawMethod = string(messagingendpoint.AuthMethodToken)
		case strings.TrimSpace(req.Username) != "" || strings.TrimSpace(req.Password) != "":
			rawMethod = string(messagingendpoint.AuthMethodPassword)
		case r.TLS != nil && len(r.TLS.PeerCertificates) > 0:
			rawMethod = string(messagingendpoint.AuthMethodClientCertificate)
		}
	}
	if rawMethod == "" {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "The messaging authentication is missing or invalid.")
		return
	}
	method, err := messagingendpoint.ParseAuthMethod(rawMethod)
	if err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The messaging authentication method is not valid.")
		return
	}
	authMethod = string(method)
	tls := messagingRequestTLS(r, req.TLS)

	var resolved messagingendpoint.Identity
	switch method {
	case messagingendpoint.AuthMethodToken:
		if credential == "" {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "The messaging authentication is missing or invalid.")
			return
		}
		action, actionErr := op.RBACAction()
		if actionErr != nil {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The messaging operation is not supported.")
			return
		}
		gateway, gatewayErr := s.messagingBrokerGateway()
		if gatewayErr != nil {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured.")
			return
		}
		tok, authErr := gateway.AuthenticatePermission(r.Context(), credential, string(action))
		if authErr != nil {
			s.writeMessagingError(w, r, authErr)
			return
		}
		principalID := strings.TrimSpace(tok.PrincipalID)
		if principalID == "" {
			principalID = strings.TrimSpace(tok.ObjectID)
		}
		resolved = messagingendpoint.Identity{
			PrincipalID: principalID,
			TenantID:    strings.TrimSpace(tok.TenantID),
			Kind:        strings.TrimSpace(tok.Kind),
		}
	case messagingendpoint.AuthMethodPassword:
		_, credentials := s.messagingAccessAdapters()
		if credentials == nil {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Messaging credential verification is not configured.")
			return
		}
		if strings.TrimSpace(req.Username) == "" || strings.TrimSpace(req.Password) == "" {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "The messaging authentication is missing or invalid.")
			return
		}
		resolved, err = credentials.AuthenticatePassword(r.Context(), namespace, req.Username, req.Password)
		if err != nil || strings.TrimSpace(resolved.PrincipalID) == "" || strings.TrimSpace(resolved.TenantID) == "" {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "The messaging authentication is missing or invalid.")
			return
		}
	case messagingendpoint.AuthMethodClientCertificate:
		_, credentials := s.messagingAccessAdapters()
		if credentials == nil {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Messaging credential verification is not configured.")
			return
		}
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "The messaging authentication is missing or invalid.")
			return
		}
		resolved, err = credentials.AuthenticateClientCertificate(r.Context(), namespace, strings.TrimSpace(req.ClientID), r.TLS.PeerCertificates[0])
		if err != nil || strings.TrimSpace(resolved.PrincipalID) == "" || strings.TrimSpace(resolved.TenantID) == "" {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "The messaging authentication is missing or invalid.")
			return
		}
	}
	resolved.PrincipalID = strings.TrimSpace(resolved.PrincipalID)
	resolved.TenantID = strings.TrimSpace(resolved.TenantID)
	if resolved.PrincipalID == "" || resolved.TenantID == "" {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "The messaging authentication is missing or invalid.")
		return
	}
	identity = &resolved

	kind, kindErr := messagingendpoint.ParseDestinationKind(req.DestinationKind)
	if kindErr != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The messaging destination is not valid.")
		return
	}
	destination = messagingendpoint.Destination{
		Kind:         kind,
		Name:         strings.TrimSpace(req.Destination),
		Subscription: strings.TrimSpace(req.Subscription),
	}
	controller, _ := s.messagingAccessAdapters()
	if controller == nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Messaging access control is not configured.")
		return
	}
	accessErr := controller.Authorize(r.Context(), messagingendpoint.AccessRequest{
		Protocol:    protocol,
		Namespace:   namespace,
		Identity:    resolved,
		AuthMethod:  method,
		Operation:   op,
		Destination: destination,
		TLS:         tls,
	})
	if accessErr != nil {
		status, code, message := messagingAuthorizeHTTPError(accessErr)
		cloudcompat.WriteErrorForRequest(w, r, status, code, message)
		return
	}
	response := messagingAuthorizeResponse{
		Authenticated:   true,
		Allowed:         true,
		Protocol:        protocol,
		Namespace:       namespace,
		Operation:       string(op),
		AuthMethod:      string(method),
		TLS:             tls,
		DestinationKind: destination.Kind,
		Destination:     destination.Name,
		Subscription:    destination.Subscription,
		Principal: messagingAuthorizePrincipal{
			Kind:        resolved.Kind,
			PrincipalID: resolved.PrincipalID,
			TenantID:    resolved.TenantID,
		},
	}
	cloudcompat.SetResponseHeaders(w, r)
	writeJSON(w, http.StatusOK, response)
}

type messagingEndpointsResponse struct {
	Namespace   string                       `json:"namespace"`
	ResourceUID string                       `json:"resourceUid"`
	Protocols   []string                     `json:"protocols"`
	Endpoints   []messagingendpoint.Endpoint `json:"endpoints"`
	Legacy      map[string]any               `json:"legacy,omitempty"`
}

func (s *Server) handleMessagingEndpoints(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "Authentication is required.")
		return
	}
	recorder := &dnsStatusWriter{ResponseWriter: w}
	namespace := strings.TrimSpace(r.URL.Query().Get("namespace"))
	resourceUID := ""
	defer func() {
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		result := "Succeeded"
		if status >= 400 {
			result = "Failed"
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			result = "Denied"
		}
		details := map[string]any{"status": status}
		if namespace != "" {
			details["namespace"] = namespace
		}
		s.record(r, p, p.TenantUID, "", "messaging.endpoints.read", resourceUID, "messaging_broker", result, details)
	}()
	w = recorder

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		return
	}
	if namespace == "" {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The messaging namespace is required.")
		return
	}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if !messagingBrokerAllowed(s, p, rbac.ActionResourcesRead, scope) {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The request is not authorized.")
		return
	}
	if s.deps.Store == nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "The messaging store is not configured.")
		return
	}
	resource, err := resolveMessagingArtemisResource(providers.WithMessagingTenant(r.Context(), p.TenantUID), s.deps.Store, namespace)
	if err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusNotFound, "NotFound", "The messaging namespace could not be found.")
		return
	}
	resourceUID = resource.UID
	endpoints, err := providers.MessagingEndpointsFromResource(resource)
	if err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusInternalServerError, "InternalError", "The server encountered an internal error.")
		return
	}
	legacy := map[string]any{}
	if resource.Outputs != nil {
		if value, ok := resource.Outputs["host"].(string); ok && strings.TrimSpace(value) != "" {
			legacy["host"] = value
		}
		switch port := resource.Outputs["port"].(type) {
		case int:
			legacy["port"] = port
		case int64:
			legacy["port"] = port
		case float64:
			legacy["port"] = port
		}
	}
	if len(legacy) == 0 {
		legacy = nil
	}
	response := messagingEndpointsResponse{
		Namespace:   namespace,
		ResourceUID: resource.UID,
		Protocols:   messagingendpoint.EndpointProtocols(endpoints),
		Endpoints:   endpoints,
		Legacy:      legacy,
	}
	cloudcompat.SetResponseHeaders(w, r)
	writeJSON(w, http.StatusOK, response)
}
