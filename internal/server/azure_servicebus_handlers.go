package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

// Azure Service Bus / Event Hubs HTTP compatibility handlers.
//
// Routes to register in server.go (not modified by this workshop):
//
//	POST /api/v1/azure/servicebus/token        -> s.AzureServiceBusTokenHandler()
//	ANY  /api/v1/azure/servicebus/             -> s.AzureServiceBusHandler()
//
// The authenticated handler exposes a deliberately small HTTP management and
// runtime surface over injectable azurecompat.ServiceBusBroker and
// azurecompat.ServiceBusAdministrator adapters:
//
//	GET/PUT/DELETE  /{namespace}/queues[/{queue}]
//	GET/PUT/DELETE  /{namespace}/topics[/{topic}]
//	GET/PUT/DELETE  /{namespace}/topics/{topic}/subscriptions[/{sub}]
//	POST            /{namespace}/queues/{queue}/messages                 (send)
//	GET             /{namespace}/queues/{queue}/messages                 (receive/peek)
//	POST            /{namespace}/queues/{queue}/messages/{lock}/{action} (complete|abandon|deadletter)
//	POST            /{namespace}/topics/{topic}/messages                 (publish)
//	GET             /{namespace}/topics/{topic}/subscriptions/{sub}/messages (receive/peek)
//	POST            /{namespace}/topics/{topic}/subscriptions/{sub}/messages/{lock}/{action}
//
// Event Hubs aliases eventhubs->topics and consumergroups->subscriptions.
// Everything else (sessions, scheduling, rules/filters, transactions, batch,
// renew-lock, full AMQP 1.0 wire state machine) returns 501
// OperationNotSupported with the supported operation matrix.

type azureServiceBusServerState struct {
	mu     sync.Mutex
	broker azurecompat.ServiceBusBroker
	admin  azurecompat.ServiceBusAdministrator
}

var azureServiceBusServerStates sync.Map // map[*Server]*azureServiceBusServerState

func (s *Server) azureServiceBusState() *azureServiceBusServerState {
	if existing, ok := azureServiceBusServerStates.Load(s); ok {
		return existing.(*azureServiceBusServerState)
	}
	state := &azureServiceBusServerState{}
	actual, _ := azureServiceBusServerStates.LoadOrStore(s, state)
	return actual.(*azureServiceBusServerState)
}

// SetAzureServiceBusBroker injects the runtime broker used by the Service Bus
// handler.
func (s *Server) SetAzureServiceBusBroker(broker azurecompat.ServiceBusBroker) {
	state := s.azureServiceBusState()
	state.mu.Lock()
	state.broker = broker
	state.mu.Unlock()
}

// SetAzureServiceBusAdministrator injects the management-plane administrator.
func (s *Server) SetAzureServiceBusAdministrator(admin azurecompat.ServiceBusAdministrator) {
	state := s.azureServiceBusState()
	state.mu.Lock()
	state.admin = admin
	state.mu.Unlock()
}

// SetAzureServiceBusBackend injects both runtime and management adapters.
func (s *Server) SetAzureServiceBusBackend(broker azurecompat.ServiceBusBroker, admin azurecompat.ServiceBusAdministrator) {
	state := s.azureServiceBusState()
	state.mu.Lock()
	state.broker = broker
	state.admin = admin
	state.mu.Unlock()
}

func (s *Server) azureServiceBusAdapters() (azurecompat.ServiceBusBroker, azurecompat.ServiceBusAdministrator) {
	state := s.azureServiceBusState()
	state.mu.Lock()
	broker, admin := state.broker, state.admin
	state.mu.Unlock()
	return broker, admin
}

// AzureServiceBusHandler returns the authenticated Service Bus/Event Hubs
// management and runtime handler. Mount it on /api/v1/azure/servicebus/.
func (s *Server) AzureServiceBusHandler() http.Handler {
	return s.auth(s.handleAzureServiceBus)
}

// AzureServiceBusTokenHandler validates an MSI/SPN JWT or AMQP CBS put-token
// request and returns only a sanitized TokenIdentity (never the raw token).
func (s *Server) AzureServiceBusTokenHandler() http.Handler {
	return http.HandlerFunc(s.handleAzureServiceBusToken)
}

type azureServiceBusTokenRequest struct {
	Namespace  string `json:"namespace,omitempty"`
	Audience   string `json:"audience,omitempty"`
	TokenType  string `json:"tokenType,omitempty"`
	Token      string `json:"token,omitempty"`
	Operation  string `json:"operation,omitempty"`
	Permission string `json:"permission,omitempty"`
}

type azureServiceBusTokenResponse struct {
	Authenticated bool                      `json:"authenticated"`
	Principal     azurecompat.TokenIdentity `json:"principal"`
	Operation     string                    `json:"operation,omitempty"`
	Permission    string                    `json:"permission,omitempty"`
	Namespace     string                    `json:"namespace,omitempty"`
}

func (s *Server) azureServiceBusGateway() (*azurecompat.ServiceBusTokenGateway, error) {
	return azurecompat.NewServiceBusTokenGateway(azurecompat.ServiceBusTokenGatewayConfig{
		Verifier: s.azureTokenVerifier(),
	})
}

func azureServiceBusHTTPError(err error) (int, string, string) {
	switch {
	case errors.Is(err, azurecompat.ErrServiceBusOperationUnsupported):
		return http.StatusNotImplemented, "OperationNotSupported", "The messaging operation is not supported. Supported operations: " + strings.Join(azurecompat.ServiceBusSupportedOperations, ", ") + "."
	case errors.Is(err, azurecompat.ErrTokenScope):
		return http.StatusForbidden, "AuthorizationFailed", "The access token is not authorized for this service."
	case errors.Is(err, azurecompat.ErrTokenVerifierMissing):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured."
	case errors.Is(err, azurecompat.ErrTokenMissing),
		errors.Is(err, azurecompat.ErrTokenInvalid),
		errors.Is(err, azurecompat.ErrTokenExpired),
		errors.Is(err, azurecompat.ErrTokenNotYetValid),
		errors.Is(err, azurecompat.ErrTokenAudience),
		errors.Is(err, azurecompat.ErrTokenKind),
		errors.Is(err, azurecompat.ErrTokenPrincipal):
		return http.StatusUnauthorized, "AuthenticationFailed", "The access token is missing or invalid."
	case errors.Is(err, azurecompat.ErrCBSTokenType), errors.Is(err, azurecompat.ErrCBSAudience),
		errors.Is(err, azurecompat.ErrServiceBusInvalidRequest):
		return http.StatusBadRequest, "InvalidRequest", "The messaging request is not valid."
	case errors.Is(err, azurecompat.ErrServiceBusQueueNotFound),
		errors.Is(err, azurecompat.ErrServiceBusTopicNotFound),
		errors.Is(err, azurecompat.ErrServiceBusSubscriptionNotFound):
		return http.StatusNotFound, "NotFound", "The messaging entity could not be found."
	case errors.Is(err, azurecompat.ErrServiceBusMessageNotFound):
		return http.StatusNotFound, "MessageNotFound", "The message could not be found."
	case errors.Is(err, azurecompat.ErrServiceBusLockTokenInvalid):
		return http.StatusGone, "MessageLockLost", "The message lock token is invalid or expired."
	case errors.Is(err, azurecompat.ErrServiceBusEntityExists):
		return http.StatusConflict, "Conflict", "The messaging entity already exists."
	case errors.Is(err, azurecompat.ErrServiceBusBrokerUnavailable),
		errors.Is(err, azurecompat.ErrServiceBusAdminUnavailable):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "The messaging backend is not configured."
	default:
		return http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
}

func (s *Server) writeAzureServiceBusError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := azureServiceBusHTTPError(err)
	azurecompat.WriteErrorForRequest(w, r, status, code, message)
}

func (s *Server) recordAzureServiceBusToken(r *http.Request, namespace, operation string, identity *azurecompat.TokenIdentity, result string, status int) {
	p := auth.Principal{}
	tenantUID := ""
	details := map[string]any{
		"service": "servicebus",
		"status":  status,
	}
	if namespace != "" {
		details["namespace"] = namespace
	}
	if operation != "" {
		details["operation"] = operation
	}
	if identity != nil {
		p.UID = identity.PrincipalID
		p.TenantUID = identity.TenantID
		tenantUID = identity.TenantID
		details["principalKind"] = identity.Kind
	}
	s.record(r, p, tenantUID, "", "azure.servicebus.token.authenticate", "", "servicebus_token", result, details)
}

func (s *Server) handleAzureServiceBusToken(w http.ResponseWriter, r *http.Request) {
	recorder := &azureDNSStatusWriter{ResponseWriter: w}
	var (
		req       azureServiceBusTokenRequest
		namespace string
		operation string
		identity  *azurecompat.TokenIdentity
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
		s.recordAzureServiceBusToken(r, namespace, operation, identity, result, status)
	}()
	w = recorder

	if r.Method != http.MethodPost {
		azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		return
	}
	if err := decodeServiceBusJSON(r, &req); err != nil {
		azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
		return
	}
	namespace = strings.TrimSpace(req.Namespace)
	operation = strings.TrimSpace(req.Operation)
	if strings.TrimSpace(req.Token) == "" {
		req.Token = auth.BearerToken(r)
	}
	gateway, err := s.azureServiceBusGateway()
	if err != nil {
		azurecompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured.")
		return
	}

	var parsedOp azurecompat.ServiceBusOperation
	hasOperation := operation != ""
	if hasOperation {
		parsedOp, err = azurecompat.ParseServiceBusOperation(operation)
		if err != nil {
			azurecompat.WriteErrorForRequest(w, r, http.StatusNotImplemented, "OperationNotSupported", "The messaging operation is not supported. Supported operations: "+strings.Join(azurecompat.ServiceBusSupportedOperations, ", ")+".")
			return
		}
		operation = string(parsedOp)
	}

	if strings.TrimSpace(req.Audience) != "" || strings.TrimSpace(req.TokenType) != "" {
		tokenType := strings.TrimSpace(req.TokenType)
		if tokenType == "" {
			tokenType = "jwt"
		}
		cbsReq := azurecompat.ServiceBusCBSPutTokenRequest{
			Namespace: namespace,
			Audience:  req.Audience,
			TokenType: tokenType,
			Token:     req.Token,
		}
		if hasOperation {
			identityValue, err := gateway.AuthenticateCBSOperation(r.Context(), cbsReq, parsedOp)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			identity = &identityValue
		} else {
			identityValue, err := gateway.AuthenticateCBS(r.Context(), cbsReq)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			identity = &identityValue
		}
	} else {
		permission := strings.TrimSpace(req.Permission)
		var identityValue azurecompat.TokenIdentity
		if hasOperation {
			identityValue, err = gateway.Authenticate(r.Context(), req.Token, parsedOp)
			if err == nil {
				permission, _ = parsedOp.Permission()
			}
		} else {
			identityValue, err = gateway.AuthenticatePermission(r.Context(), req.Token, permission)
		}
		if err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		identity = &identityValue
		req.Permission = permission
	}

	response := azureServiceBusTokenResponse{
		Authenticated: true,
		Principal:     *identity,
		Operation:     operation,
		Permission:    strings.TrimSpace(req.Permission),
		Namespace:     namespace,
	}
	if response.Permission == "" && hasOperation {
		response.Permission, _ = parsedOp.Permission()
	}
	azurecompat.SetAzureResponseHeaders(w, r)
	writeJSON(w, http.StatusOK, response)
}

type azureServiceBusRouteKind string

const (
	azureServiceBusRouteUnsupported azureServiceBusRouteKind = "unsupported"
	azureServiceBusRouteQueues      azureServiceBusRouteKind = "queues"
	azureServiceBusRouteQueue       azureServiceBusRouteKind = "queue"
	azureServiceBusRouteQueueMsgs   azureServiceBusRouteKind = "queueMessages"
	azureServiceBusRouteQueueSettle azureServiceBusRouteKind = "queueSettle"
	azureServiceBusRouteTopics      azureServiceBusRouteKind = "topics"
	azureServiceBusRouteTopic       azureServiceBusRouteKind = "topic"
	azureServiceBusRouteTopicMsgs   azureServiceBusRouteKind = "topicMessages"
	azureServiceBusRouteSubs        azureServiceBusRouteKind = "subscriptions"
	azureServiceBusRouteSub         azureServiceBusRouteKind = "subscription"
	azureServiceBusRouteSubMsgs     azureServiceBusRouteKind = "subscriptionMessages"
	azureServiceBusRouteSubSettle   azureServiceBusRouteKind = "subscriptionSettle"
)

type azureServiceBusRoute struct {
	kind         azureServiceBusRouteKind
	namespace    string
	queue        string
	topic        string
	subscription string
	lockToken    string
	action       string
	raw          string
}

func azureServiceBusPath(r *http.Request) string {
	path := r.URL.Path
	for _, prefix := range []string{"/api/v1/azure/servicebus", "/api/v1/azure/eventhubs"} {
		if path == prefix {
			return "/"
		}
		if strings.HasPrefix(path, prefix+"/") {
			return strings.TrimPrefix(path, prefix)
		}
	}
	return path
}

func parseAzureServiceBusRoute(r *http.Request) azureServiceBusRoute {
	route := azureServiceBusRoute{raw: azureServiceBusPath(r)}
	trimmed := strings.Trim(route.raw, "/")
	if trimmed == "" {
		route.kind = azureServiceBusRouteUnsupported
		return route
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) > 0 && strings.EqualFold(parts[0], "namespaces") {
		if len(parts) < 2 {
			route.kind = azureServiceBusRouteUnsupported
			return route
		}
		parts = parts[1:]
	}
	route.namespace = parts[0]
	parts = parts[1:]
	if route.namespace == "" || len(parts) == 0 {
		route.kind = azureServiceBusRouteUnsupported
		return route
	}
	switch strings.ToLower(parts[0]) {
	case "queues", "queue":
		switch {
		case len(parts) == 1:
			route.kind = azureServiceBusRouteQueues
		case len(parts) == 2:
			route.kind = azureServiceBusRouteQueue
			route.queue = parts[1]
		case len(parts) == 3 && strings.EqualFold(parts[2], "messages"):
			route.kind = azureServiceBusRouteQueueMsgs
			route.queue = parts[1]
		case len(parts) == 5 && strings.EqualFold(parts[2], "messages"):
			route.kind = azureServiceBusRouteQueueSettle
			route.queue = parts[1]
			route.lockToken = parts[3]
			route.action = parts[4]
		default:
			route.kind = azureServiceBusRouteUnsupported
		}
	case "topics", "topic", "eventhubs", "eventhub", "hubs", "hub":
		switch {
		case len(parts) == 1:
			route.kind = azureServiceBusRouteTopics
		case len(parts) == 2:
			route.kind = azureServiceBusRouteTopic
			route.topic = parts[1]
		case len(parts) == 3 && strings.EqualFold(parts[2], "messages"):
			route.kind = azureServiceBusRouteTopicMsgs
			route.topic = parts[1]
		case len(parts) == 3 && (strings.EqualFold(parts[2], "subscriptions") || strings.EqualFold(parts[2], "consumergroups")):
			route.kind = azureServiceBusRouteSubs
			route.topic = parts[1]
		case len(parts) == 4 && (strings.EqualFold(parts[2], "subscriptions") || strings.EqualFold(parts[2], "consumergroups")):
			route.kind = azureServiceBusRouteSub
			route.topic = parts[1]
			route.subscription = parts[3]
		case len(parts) == 5 && (strings.EqualFold(parts[2], "subscriptions") || strings.EqualFold(parts[2], "consumergroups")) && strings.EqualFold(parts[4], "messages"):
			route.kind = azureServiceBusRouteSubMsgs
			route.topic = parts[1]
			route.subscription = parts[3]
		case len(parts) == 7 && (strings.EqualFold(parts[2], "subscriptions") || strings.EqualFold(parts[2], "consumergroups")) && strings.EqualFold(parts[4], "messages"):
			route.kind = azureServiceBusRouteSubSettle
			route.topic = parts[1]
			route.subscription = parts[3]
			route.lockToken = parts[5]
			route.action = parts[6]
		default:
			route.kind = azureServiceBusRouteUnsupported
		}
	default:
		route.kind = azureServiceBusRouteUnsupported
	}
	return route
}

func azureServiceBusAuditDetails(r *http.Request, route *azureServiceBusRoute, status int) map[string]any {
	details := map[string]any{
		"method": r.Method,
		"status": status,
	}
	if route != nil {
		details["routeKind"] = string(route.kind)
		if route.namespace != "" {
			details["namespace"] = route.namespace
		}
		if route.queue != "" {
			details["queue"] = route.queue
		}
		if route.topic != "" {
			details["topic"] = route.topic
		}
		if route.subscription != "" {
			details["subscription"] = route.subscription
		}
		if route.action != "" {
			details["action"] = route.action
		}
	}
	if version := azurecompat.APIVersion(r); version != "" {
		details["apiVersion"] = version
	}
	return details
}

func azureServiceBusAllowed(s *Server, p auth.Principal, action rbac.Action, scope rbac.Scope) bool {
	if s.azureScopedAllowed(p, azurecompat.ServiceServiceBus, action, scope) {
		return true
	}
	return s.azureScopedAllowed(p, azurecompat.ServiceManagement, action, scope)
}

func azureServiceBusAction(route azureServiceBusRoute, method string) rbac.Action {
	switch route.kind {
	case azureServiceBusRouteQueueMsgs, azureServiceBusRouteTopicMsgs:
		if method == http.MethodPost {
			return rbac.ActionResourcesWrite
		}
		return rbac.ActionResourcesRead
	case azureServiceBusRouteSubMsgs:
		return rbac.ActionResourcesRead
	case azureServiceBusRouteQueueSettle, azureServiceBusRouteSubSettle:
		return rbac.ActionResourcesAction
	case azureServiceBusRouteTopics, azureServiceBusRouteTopic,
		azureServiceBusRouteSubs, azureServiceBusRouteSub:
		switch method {
		case http.MethodGet, http.MethodHead:
			return rbac.ActionResourcesRead
		case http.MethodDelete:
			return rbac.ActionResourcesDelete
		default:
			return rbac.ActionResourcesWrite
		}
	case azureServiceBusRouteQueues, azureServiceBusRouteQueue:
		switch method {
		case http.MethodGet, http.MethodHead:
			return rbac.ActionResourcesRead
		case http.MethodDelete:
			return rbac.ActionResourcesDelete
		default:
			return rbac.ActionResourcesWrite
		}
	default:
		return rbac.ActionResourcesRead
	}
}

func azureServiceBusListTop(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("$top"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("top"))
	}
	if raw == "" {
		return 0, nil
	}
	top, err := strconv.Atoi(raw)
	if err != nil || top <= 0 {
		return 0, azurecompat.ErrServiceBusInvalidRequest
	}
	return top, nil
}

func decodeServiceBusJSON(r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return errors.New("application/json required")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return errors.New("request body is empty")
	}
	return decodeJSONBody(body, dst)
}

func decodeOptionalServiceBusJSON(r *http.Request, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return errors.New("application/json required")
	}
	return decodeJSONBody(body, dst)
}

type azureServiceBusReceiveQuery struct {
	MaxMessages int  `json:"maxMessages"`
	Peek        bool `json:"peek"`
}

func parseAzureServiceBusReceiveQuery(r *http.Request) (azureServiceBusReceiveQuery, error) {
	var out azureServiceBusReceiveQuery
	q := r.URL.Query()
	rawMax := strings.TrimSpace(q.Get("maxMessages"))
	if rawMax == "" {
		rawMax = strings.TrimSpace(q.Get("max-messages"))
	}
	if rawMax != "" {
		n, err := strconv.Atoi(rawMax)
		if err != nil || n <= 0 || n > 100 {
			return out, azurecompat.ErrServiceBusInvalidRequest
		}
		out.MaxMessages = n
	}
	if raw := strings.TrimSpace(q.Get("peek")); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return out, azurecompat.ErrServiceBusInvalidRequest
		}
		out.Peek = value
	}
	return out, nil
}

func (s *Server) handleAzureServiceBus(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		azurecompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "Authentication is required.")
		return
	}
	route := parseAzureServiceBusRoute(r)
	recorder := &azureDNSStatusWriter{ResponseWriter: w}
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
		targetUID := route.queue
		targetKind := "servicebus_queue"
		if route.topic != "" {
			targetUID = route.topic
			targetKind = "servicebus_topic"
			if route.subscription != "" {
				targetUID = route.topic + "/" + route.subscription
				targetKind = "servicebus_subscription"
			}
		}
		s.record(r, p, p.TenantUID, "", "azure.servicebus.request", targetUID, targetKind, result, azureServiceBusAuditDetails(r, &route, status))
	}()
	w = recorder

	if route.kind == azureServiceBusRouteUnsupported {
		azurecompat.WriteErrorForRequest(w, r, http.StatusNotImplemented, "OperationNotSupported", "The messaging operation is not supported. Supported operations: "+strings.Join(azurecompat.ServiceBusSupportedOperations, ", ")+".")
		return
	}
	action := azureServiceBusAction(route, r.Method)
	tenantScope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if !azureServiceBusAllowed(s, p, action, tenantScope) {
		azurecompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The request is not authorized.")
		return
	}

	broker, admin := s.azureServiceBusAdapters()
	ctx := r.Context()

	switch route.kind {
	case azureServiceBusRouteQueues:
		if admin == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusAdminUnavailable)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleAzureServiceBusQueuesList(ctx, w, r, admin, route)
	case azureServiceBusRouteQueue:
		if admin == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusAdminUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			queue, err := admin.GetQueue(ctx, route.namespace, route.queue)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusOK)
				return
			}
			writeJSON(w, http.StatusOK, queue)
		case http.MethodPut:
			var info azurecompat.ServiceBusQueueInfo
			if err := decodeServiceBusJSON(r, &info); err != nil {
				s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusInvalidRequest)
				return
			}
			info.Name = route.queue
			info.Namespace = route.namespace
			existed := true
			if _, err := admin.GetQueue(ctx, route.namespace, route.queue); err != nil {
				if errors.Is(err, azurecompat.ErrServiceBusQueueNotFound) {
					existed = false
				} else {
					s.writeAzureServiceBusError(w, r, err)
					return
				}
			}
			saved, err := admin.CreateOrUpdateQueue(ctx, info)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			status := http.StatusOK
			if !existed {
				status = http.StatusCreated
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			writeJSON(w, status, saved)
		case http.MethodDelete:
			if err := admin.DeleteQueue(ctx, route.namespace, route.queue); err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			w.WriteHeader(http.StatusNoContent)
		default:
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case azureServiceBusRouteQueueMsgs:
		if broker == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusBrokerUnavailable)
			return
		}
		switch r.Method {
		case http.MethodPost:
			var msg azurecompat.ServiceBusMessage
			if err := decodeServiceBusJSON(r, &msg); err != nil {
				s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusInvalidRequest)
				return
			}
			queue, err := broker.Queue(ctx, route.namespace, route.queue)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			if strings.TrimSpace(msg.MessageID) == "" {
				msg.MessageID = azurecompat.NewRequestID()
			}
			if sent, err := queue.Send(ctx, msg); err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			} else {
				azurecompat.SetAzureResponseHeaders(w, r)
				writeJSON(w, http.StatusCreated, sent)
			}
		case http.MethodGet:
			opts, err := parseAzureServiceBusReceiveQuery(r)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			queue, err := broker.Queue(ctx, route.namespace, route.queue)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			msgs, err := queue.Receive(ctx, azurecompat.ServiceBusReceiveOptions{MaxMessages: opts.MaxMessages, Peek: opts.Peek})
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "peek": opts.Peek})
		default:
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case azureServiceBusRouteQueueSettle:
		if broker == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusBrokerUnavailable)
			return
		}
		if r.Method != http.MethodPost {
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		settleAction, err := azurecompat.ParseServiceBusSettleAction(route.action)
		if err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		var body struct {
			DeadLetterReason string `json:"deadLetterReason,omitempty"`
		}
		if err := decodeOptionalServiceBusJSON(r, &body); err != nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusInvalidRequest)
			return
		}
		queue, err := broker.Queue(ctx, route.namespace, route.queue)
		if err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		if err := queue.Settle(ctx, azurecompat.ServiceBusSettleCommand{
			LockToken: route.lockToken, Action: settleAction, DeadLetterReason: body.DeadLetterReason,
		}); err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		azurecompat.SetAzureResponseHeaders(w, r)
		writeJSON(w, http.StatusOK, map[string]any{"settled": true, "action": settleAction})
	case azureServiceBusRouteTopics:
		if admin == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusAdminUnavailable)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleAzureServiceBusTopicsList(ctx, w, r, admin, route)
	case azureServiceBusRouteTopic:
		if admin == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusAdminUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			topic, err := admin.GetTopic(ctx, route.namespace, route.topic)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusOK)
				return
			}
			writeJSON(w, http.StatusOK, topic)
		case http.MethodPut:
			var info azurecompat.ServiceBusTopicInfo
			if err := decodeServiceBusJSON(r, &info); err != nil {
				s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusInvalidRequest)
				return
			}
			info.Name = route.topic
			info.Namespace = route.namespace
			existed := true
			if _, err := admin.GetTopic(ctx, route.namespace, route.topic); err != nil {
				if errors.Is(err, azurecompat.ErrServiceBusTopicNotFound) {
					existed = false
				} else {
					s.writeAzureServiceBusError(w, r, err)
					return
				}
			}
			saved, err := admin.CreateOrUpdateTopic(ctx, info)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			status := http.StatusOK
			if !existed {
				status = http.StatusCreated
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			writeJSON(w, status, saved)
		case http.MethodDelete:
			if err := admin.DeleteTopic(ctx, route.namespace, route.topic); err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			w.WriteHeader(http.StatusNoContent)
		default:
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case azureServiceBusRouteTopicMsgs:
		if broker == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusBrokerUnavailable)
			return
		}
		if r.Method != http.MethodPost {
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		var msg azurecompat.ServiceBusMessage
		if err := decodeServiceBusJSON(r, &msg); err != nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusInvalidRequest)
			return
		}
		topic, err := broker.Topic(ctx, route.namespace, route.topic)
		if err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		if strings.TrimSpace(msg.MessageID) == "" {
			msg.MessageID = azurecompat.NewRequestID()
		}
		if published, err := topic.Publish(ctx, msg); err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		} else {
			azurecompat.SetAzureResponseHeaders(w, r)
			writeJSON(w, http.StatusCreated, published)
		}
	case azureServiceBusRouteSubs:
		if admin == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusAdminUnavailable)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleAzureServiceBusSubscriptionsList(ctx, w, r, admin, route)
	case azureServiceBusRouteSub:
		if admin == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusAdminUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			sub, err := admin.GetSubscription(ctx, route.namespace, route.topic, route.subscription)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusOK)
				return
			}
			writeJSON(w, http.StatusOK, sub)
		case http.MethodPut:
			var info azurecompat.ServiceBusSubscriptionInfo
			if err := decodeServiceBusJSON(r, &info); err != nil {
				s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusInvalidRequest)
				return
			}
			info.Name = route.subscription
			info.Namespace = route.namespace
			info.Topic = route.topic
			existed := true
			if _, err := admin.GetSubscription(ctx, route.namespace, route.topic, route.subscription); err != nil {
				if errors.Is(err, azurecompat.ErrServiceBusSubscriptionNotFound) {
					existed = false
				} else {
					s.writeAzureServiceBusError(w, r, err)
					return
				}
			}
			saved, err := admin.CreateOrUpdateSubscription(ctx, info)
			if err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			status := http.StatusOK
			if !existed {
				status = http.StatusCreated
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			writeJSON(w, status, saved)
		case http.MethodDelete:
			if err := admin.DeleteSubscription(ctx, route.namespace, route.topic, route.subscription); err != nil {
				s.writeAzureServiceBusError(w, r, err)
				return
			}
			azurecompat.SetAzureResponseHeaders(w, r)
			w.WriteHeader(http.StatusNoContent)
		default:
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case azureServiceBusRouteSubMsgs:
		if broker == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusBrokerUnavailable)
			return
		}
		if r.Method != http.MethodGet {
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		opts, err := parseAzureServiceBusReceiveQuery(r)
		if err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		topic, err := broker.Topic(ctx, route.namespace, route.topic)
		if err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		msgs, err := topic.Receive(ctx, route.subscription, azurecompat.ServiceBusReceiveOptions{MaxMessages: opts.MaxMessages, Peek: opts.Peek})
		if err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		azurecompat.SetAzureResponseHeaders(w, r)
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "peek": opts.Peek})
	case azureServiceBusRouteSubSettle:
		if broker == nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusBrokerUnavailable)
			return
		}
		if r.Method != http.MethodPost {
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		settleAction, err := azurecompat.ParseServiceBusSettleAction(route.action)
		if err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		var body struct {
			DeadLetterReason string `json:"deadLetterReason,omitempty"`
		}
		if err := decodeOptionalServiceBusJSON(r, &body); err != nil {
			s.writeAzureServiceBusError(w, r, azurecompat.ErrServiceBusInvalidRequest)
			return
		}
		topic, err := broker.Topic(ctx, route.namespace, route.topic)
		if err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		if err := topic.Settle(ctx, route.subscription, azurecompat.ServiceBusSettleCommand{
			LockToken: route.lockToken, Action: settleAction, DeadLetterReason: body.DeadLetterReason,
		}); err != nil {
			s.writeAzureServiceBusError(w, r, err)
			return
		}
		azurecompat.SetAzureResponseHeaders(w, r)
		writeJSON(w, http.StatusOK, map[string]any{"settled": true, "action": settleAction})
	default:
		azurecompat.WriteErrorForRequest(w, r, http.StatusNotImplemented, "OperationNotSupported", "The messaging operation is not supported. Supported operations: "+strings.Join(azurecompat.ServiceBusSupportedOperations, ", ")+".")
	}
}

func (s *Server) handleAzureServiceBusQueuesList(ctx context.Context, w http.ResponseWriter, r *http.Request, admin azurecompat.ServiceBusAdministrator, route azureServiceBusRoute) {
	top, err := azureServiceBusListTop(r)
	if err != nil {
		s.writeAzureServiceBusError(w, r, err)
		return
	}
	items, next, err := admin.ListQueues(ctx, route.namespace, azurecompat.ServiceBusListOptions{Top: top, SkipToken: azurecompat.ContinuationToken(r)})
	if err != nil {
		s.writeAzureServiceBusError(w, r, err)
		return
	}
	if items == nil {
		items = []azurecompat.ServiceBusQueueInfo{}
	}
	nextLink := ""
	if next != "" {
		nextLink = azurecompat.BuildNextLink(r, next)
	}
	azurecompat.WriteAzurePage(w, r, items, nextLink)
}

func (s *Server) handleAzureServiceBusTopicsList(ctx context.Context, w http.ResponseWriter, r *http.Request, admin azurecompat.ServiceBusAdministrator, route azureServiceBusRoute) {
	top, err := azureServiceBusListTop(r)
	if err != nil {
		s.writeAzureServiceBusError(w, r, err)
		return
	}
	items, next, err := admin.ListTopics(ctx, route.namespace, azurecompat.ServiceBusListOptions{Top: top, SkipToken: azurecompat.ContinuationToken(r)})
	if err != nil {
		s.writeAzureServiceBusError(w, r, err)
		return
	}
	if items == nil {
		items = []azurecompat.ServiceBusTopicInfo{}
	}
	nextLink := ""
	if next != "" {
		nextLink = azurecompat.BuildNextLink(r, next)
	}
	azurecompat.WriteAzurePage(w, r, items, nextLink)
}

func (s *Server) handleAzureServiceBusSubscriptionsList(ctx context.Context, w http.ResponseWriter, r *http.Request, admin azurecompat.ServiceBusAdministrator, route azureServiceBusRoute) {
	top, err := azureServiceBusListTop(r)
	if err != nil {
		s.writeAzureServiceBusError(w, r, err)
		return
	}
	items, next, err := admin.ListSubscriptions(ctx, route.namespace, route.topic, azurecompat.ServiceBusListOptions{Top: top, SkipToken: azurecompat.ContinuationToken(r)})
	if err != nil {
		s.writeAzureServiceBusError(w, r, err)
		return
	}
	if items == nil {
		items = []azurecompat.ServiceBusSubscriptionInfo{}
	}
	nextLink := ""
	if next != "" {
		nextLink = azurecompat.BuildNextLink(r, next)
	}
	azurecompat.WriteAzurePage(w, r, items, nextLink)
}
