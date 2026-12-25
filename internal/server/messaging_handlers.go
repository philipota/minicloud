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
	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/rbac"
)

// Messaging HTTP compatibility handlers.
//
// Routes to register in server.go (not modified by this workshop):
//
//	POST /api/v1/messaging/token        -> s.MessagingTokenHandler()
//	ANY  /api/v1/messaging/             -> s.MessagingHandler()
//
// The authenticated handler exposes a deliberately small HTTP management and
// runtime surface over injectable cloudcompat.MessagingBroker and
// cloudcompat.MessagingAdministrator adapters:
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
// Everything else (sessions, scheduling, rules/filters, transactions, batch,
// renew-lock, full AMQP 1.0 wire state machine) returns 501
// OperationNotSupported with the supported operation matrix.

type messagingBrokerServerState struct {
	mu     sync.Mutex
	broker cloudcompat.MessagingBroker
	admin  cloudcompat.MessagingAdministrator
}

var messagingBrokerServerStates sync.Map // map[*Server]*messagingBrokerServerState

func (s *Server) messagingBrokerState() *messagingBrokerServerState {
	if existing, ok := messagingBrokerServerStates.Load(s); ok {
		return existing.(*messagingBrokerServerState)
	}
	state := &messagingBrokerServerState{}
	actual, _ := messagingBrokerServerStates.LoadOrStore(s, state)
	return actual.(*messagingBrokerServerState)
}

// SetMessagingBroker injects the runtime broker used by the messaging
// handler.
func (s *Server) SetMessagingBroker(broker cloudcompat.MessagingBroker) {
	state := s.messagingBrokerState()
	state.mu.Lock()
	state.broker = broker
	state.mu.Unlock()
}

// SetMessagingAdministrator injects the management-plane administrator.
func (s *Server) SetMessagingAdministrator(admin cloudcompat.MessagingAdministrator) {
	state := s.messagingBrokerState()
	state.mu.Lock()
	state.admin = admin
	state.mu.Unlock()
}

// SetMessagingBackend injects both runtime and management adapters.
func (s *Server) SetMessagingBackend(broker cloudcompat.MessagingBroker, admin cloudcompat.MessagingAdministrator) {
	state := s.messagingBrokerState()
	state.mu.Lock()
	state.broker = broker
	state.admin = admin
	state.mu.Unlock()
}

func (s *Server) messagingBrokerAdapters() (cloudcompat.MessagingBroker, cloudcompat.MessagingAdministrator) {
	state := s.messagingBrokerState()
	state.mu.Lock()
	broker, admin := state.broker, state.admin
	state.mu.Unlock()
	return broker, admin
}

// MessagingHandler returns the authenticated messaging
// management and runtime handler. Mount it on /api/v1/messaging/.
func (s *Server) MessagingHandler() http.Handler {
	return s.auth(s.handleMessaging)
}

// MessagingTokenHandler validates an MSI/SPN JWT or AMQP CBS put-token
// request and returns only a sanitized TokenIdentity (never the raw token).
func (s *Server) MessagingTokenHandler() http.Handler {
	return http.HandlerFunc(s.handleMessagingToken)
}

type messagingBrokerTokenRequest struct {
	Namespace  string `json:"namespace,omitempty"`
	Audience   string `json:"audience,omitempty"`
	TokenType  string `json:"tokenType,omitempty"`
	Token      string `json:"token,omitempty"`
	Operation  string `json:"operation,omitempty"`
	Permission string `json:"permission,omitempty"`
}

type messagingBrokerTokenResponse struct {
	Authenticated bool                      `json:"authenticated"`
	Principal     cloudcompat.TokenIdentity `json:"principal"`
	Operation     string                    `json:"operation,omitempty"`
	Permission    string                    `json:"permission,omitempty"`
	Namespace     string                    `json:"namespace,omitempty"`
}

func (s *Server) messagingBrokerGateway() (*cloudcompat.MessagingTokenGateway, error) {
	return cloudcompat.NewMessagingTokenGateway(cloudcompat.MessagingTokenGatewayConfig{
		Verifier: s.tokenVerifier(),
	})
}

func messagingBrokerHTTPError(err error) (int, string, string) {
	switch {
	case errors.Is(err, cloudcompat.ErrMessagingOperationUnsupported):
		return http.StatusNotImplemented, "OperationNotSupported", "The messaging operation is not supported. Supported operations: " + strings.Join(cloudcompat.MessagingSupportedOperations, ", ") + "."
	case errors.Is(err, cloudcompat.ErrTokenScope):
		return http.StatusForbidden, "AuthorizationFailed", "The access token is not authorized for this service."
	case errors.Is(err, cloudcompat.ErrTokenVerifierMissing):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured."
	case errors.Is(err, cloudcompat.ErrTokenMissing),
		errors.Is(err, cloudcompat.ErrTokenInvalid),
		errors.Is(err, cloudcompat.ErrTokenExpired),
		errors.Is(err, cloudcompat.ErrTokenNotYetValid),
		errors.Is(err, cloudcompat.ErrTokenAudience),
		errors.Is(err, cloudcompat.ErrTokenKind),
		errors.Is(err, cloudcompat.ErrTokenPrincipal):
		return http.StatusUnauthorized, "AuthenticationFailed", "The access token is missing or invalid."
	case errors.Is(err, cloudcompat.ErrCBSTokenType), errors.Is(err, cloudcompat.ErrCBSAudience),
		errors.Is(err, cloudcompat.ErrMessagingInvalidRequest):
		return http.StatusBadRequest, "InvalidRequest", "The messaging request is not valid."
	case errors.Is(err, cloudcompat.ErrMessagingQueueNotFound),
		errors.Is(err, cloudcompat.ErrMessagingTopicNotFound),
		errors.Is(err, cloudcompat.ErrMessagingSubscriptionNotFound):
		return http.StatusNotFound, "NotFound", "The messaging entity could not be found."
	case errors.Is(err, cloudcompat.ErrMessagingMessageNotFound):
		return http.StatusNotFound, "MessageNotFound", "The message could not be found."
	case errors.Is(err, cloudcompat.ErrMessagingLockTokenInvalid):
		return http.StatusGone, "MessageLockLost", "The message lock token is invalid or expired."
	case errors.Is(err, cloudcompat.ErrMessagingEntityExists):
		return http.StatusConflict, "Conflict", "The messaging entity already exists."
	case errors.Is(err, cloudcompat.ErrMessagingBrokerUnavailable),
		errors.Is(err, cloudcompat.ErrMessagingAdminUnavailable):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "The messaging backend is not configured."
	default:
		return http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
}

func (s *Server) writeMessagingError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := messagingBrokerHTTPError(err)
	cloudcompat.WriteErrorForRequest(w, r, status, code, message)
}

func (s *Server) recordMessagingToken(r *http.Request, namespace, operation string, identity *cloudcompat.TokenIdentity, result string, status int) {
	p := auth.Principal{}
	tenantUID := ""
	details := map[string]any{
		"service": "messaging",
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
	s.record(r, p, tenantUID, "", "messaging.token.authenticate", "", "messaging_token", result, details)
}

func (s *Server) handleMessagingToken(w http.ResponseWriter, r *http.Request) {
	recorder := &dnsStatusWriter{ResponseWriter: w}
	var (
		req       messagingBrokerTokenRequest
		namespace string
		operation string
		identity  *cloudcompat.TokenIdentity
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
		s.recordMessagingToken(r, namespace, operation, identity, result, status)
	}()
	w = recorder

	if r.Method != http.MethodPost {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		return
	}
	if err := decodeMessagingJSON(r, &req); err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidRequest", "The request body is invalid.")
		return
	}
	namespace = strings.TrimSpace(req.Namespace)
	operation = strings.TrimSpace(req.Operation)
	if strings.TrimSpace(req.Token) == "" {
		req.Token = auth.BearerToken(r)
	}
	gateway, err := s.messagingBrokerGateway()
	if err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "Token verification is not configured.")
		return
	}

	var parsedOp cloudcompat.MessagingOperation
	hasOperation := operation != ""
	if hasOperation {
		parsedOp, err = cloudcompat.ParseMessagingOperation(operation)
		if err != nil {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusNotImplemented, "OperationNotSupported", "The messaging operation is not supported. Supported operations: "+strings.Join(cloudcompat.MessagingSupportedOperations, ", ")+".")
			return
		}
		operation = string(parsedOp)
	}

	if strings.TrimSpace(req.Audience) != "" || strings.TrimSpace(req.TokenType) != "" {
		tokenType := strings.TrimSpace(req.TokenType)
		if tokenType == "" {
			tokenType = "jwt"
		}
		cbsReq := cloudcompat.MessagingCBSPutTokenRequest{
			Namespace: namespace,
			Audience:  req.Audience,
			TokenType: tokenType,
			Token:     req.Token,
		}
		if hasOperation {
			identityValue, err := gateway.AuthenticateCBSOperation(r.Context(), cbsReq, parsedOp)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			identity = &identityValue
		} else {
			identityValue, err := gateway.AuthenticateCBS(r.Context(), cbsReq)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			identity = &identityValue
		}
	} else {
		permission := strings.TrimSpace(req.Permission)
		var identityValue cloudcompat.TokenIdentity
		if hasOperation {
			identityValue, err = gateway.Authenticate(r.Context(), req.Token, parsedOp)
			if err == nil {
				permission, _ = parsedOp.Permission()
			}
		} else {
			identityValue, err = gateway.AuthenticatePermission(r.Context(), req.Token, permission)
		}
		if err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		identity = &identityValue
		req.Permission = permission
	}

	response := messagingBrokerTokenResponse{
		Authenticated: true,
		Principal:     *identity,
		Operation:     operation,
		Permission:    strings.TrimSpace(req.Permission),
		Namespace:     namespace,
	}
	if response.Permission == "" && hasOperation {
		response.Permission, _ = parsedOp.Permission()
	}
	cloudcompat.SetResponseHeaders(w, r)
	writeJSON(w, http.StatusOK, response)
}

type messagingBrokerRouteKind string

const (
	messagingBrokerRouteUnsupported messagingBrokerRouteKind = "unsupported"
	messagingBrokerRouteQueues      messagingBrokerRouteKind = "queues"
	messagingBrokerRouteQueue       messagingBrokerRouteKind = "queue"
	messagingBrokerRouteQueueMsgs   messagingBrokerRouteKind = "queueMessages"
	messagingBrokerRouteQueueSettle messagingBrokerRouteKind = "queueSettle"
	messagingBrokerRouteTopics      messagingBrokerRouteKind = "topics"
	messagingBrokerRouteTopic       messagingBrokerRouteKind = "topic"
	messagingBrokerRouteTopicMsgs   messagingBrokerRouteKind = "topicMessages"
	messagingBrokerRouteSubs        messagingBrokerRouteKind = "subscriptions"
	messagingBrokerRouteSub         messagingBrokerRouteKind = "subscription"
	messagingBrokerRouteSubMsgs     messagingBrokerRouteKind = "subscriptionMessages"
	messagingBrokerRouteSubSettle   messagingBrokerRouteKind = "subscriptionSettle"
)

type messagingBrokerRoute struct {
	kind         messagingBrokerRouteKind
	namespace    string
	queue        string
	topic        string
	subscription string
	lockToken    string
	action       string
	raw          string
}

func messagingBrokerPath(r *http.Request) string {
	path := r.URL.Path
	for _, prefix := range []string{"/api/v1/messaging"} {
		if path == prefix {
			return "/"
		}
		if strings.HasPrefix(path, prefix+"/") {
			return strings.TrimPrefix(path, prefix)
		}
	}
	return path
}

func parseMessagingRoute(r *http.Request) messagingBrokerRoute {
	route := messagingBrokerRoute{raw: messagingBrokerPath(r)}
	trimmed := strings.Trim(route.raw, "/")
	if trimmed == "" {
		route.kind = messagingBrokerRouteUnsupported
		return route
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) > 0 && strings.EqualFold(parts[0], "namespaces") {
		if len(parts) < 2 {
			route.kind = messagingBrokerRouteUnsupported
			return route
		}
		parts = parts[1:]
	}
	route.namespace = parts[0]
	parts = parts[1:]
	if route.namespace == "" || len(parts) == 0 {
		route.kind = messagingBrokerRouteUnsupported
		return route
	}
	switch strings.ToLower(parts[0]) {
	case "queues", "queue":
		switch {
		case len(parts) == 1:
			route.kind = messagingBrokerRouteQueues
		case len(parts) == 2:
			route.kind = messagingBrokerRouteQueue
			route.queue = parts[1]
		case len(parts) == 3 && strings.EqualFold(parts[2], "messages"):
			route.kind = messagingBrokerRouteQueueMsgs
			route.queue = parts[1]
		case len(parts) == 5 && strings.EqualFold(parts[2], "messages"):
			route.kind = messagingBrokerRouteQueueSettle
			route.queue = parts[1]
			route.lockToken = parts[3]
			route.action = parts[4]
		default:
			route.kind = messagingBrokerRouteUnsupported
		}
	case "topics", "topic":
		switch {
		case len(parts) == 1:
			route.kind = messagingBrokerRouteTopics
		case len(parts) == 2:
			route.kind = messagingBrokerRouteTopic
			route.topic = parts[1]
		case len(parts) == 3 && strings.EqualFold(parts[2], "messages"):
			route.kind = messagingBrokerRouteTopicMsgs
			route.topic = parts[1]
		case len(parts) == 3 && (strings.EqualFold(parts[2], "subscriptions")):
			route.kind = messagingBrokerRouteSubs
			route.topic = parts[1]
		case len(parts) == 4 && (strings.EqualFold(parts[2], "subscriptions")):
			route.kind = messagingBrokerRouteSub
			route.topic = parts[1]
			route.subscription = parts[3]
		case len(parts) == 5 && (strings.EqualFold(parts[2], "subscriptions")) && strings.EqualFold(parts[4], "messages"):
			route.kind = messagingBrokerRouteSubMsgs
			route.topic = parts[1]
			route.subscription = parts[3]
		case len(parts) == 7 && (strings.EqualFold(parts[2], "subscriptions")) && strings.EqualFold(parts[4], "messages"):
			route.kind = messagingBrokerRouteSubSettle
			route.topic = parts[1]
			route.subscription = parts[3]
			route.lockToken = parts[5]
			route.action = parts[6]
		default:
			route.kind = messagingBrokerRouteUnsupported
		}
	default:
		route.kind = messagingBrokerRouteUnsupported
	}
	return route
}

func messagingBrokerAuditDetails(r *http.Request, route *messagingBrokerRoute, status int) map[string]any {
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
	if version := cloudcompat.APIVersion(r); version != "" {
		details["apiVersion"] = version
	}
	return details
}

func messagingBrokerAllowed(s *Server, p auth.Principal, action rbac.Action, scope rbac.Scope) bool {
	if s.scopedAllowed(p, cloudcompat.ServiceMessaging, action, scope) {
		return true
	}
	return s.scopedAllowed(p, cloudcompat.ServiceManagement, action, scope)
}

func messagingBrokerAction(route messagingBrokerRoute, method string) rbac.Action {
	switch route.kind {
	case messagingBrokerRouteQueueMsgs, messagingBrokerRouteTopicMsgs:
		if method == http.MethodPost {
			return rbac.ActionResourcesWrite
		}
		return rbac.ActionResourcesRead
	case messagingBrokerRouteSubMsgs:
		return rbac.ActionResourcesRead
	case messagingBrokerRouteQueueSettle, messagingBrokerRouteSubSettle:
		return rbac.ActionResourcesAction
	case messagingBrokerRouteTopics, messagingBrokerRouteTopic,
		messagingBrokerRouteSubs, messagingBrokerRouteSub:
		switch method {
		case http.MethodGet, http.MethodHead:
			return rbac.ActionResourcesRead
		case http.MethodDelete:
			return rbac.ActionResourcesDelete
		default:
			return rbac.ActionResourcesWrite
		}
	case messagingBrokerRouteQueues, messagingBrokerRouteQueue:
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

func messagingBrokerListTop(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("$top"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("top"))
	}
	if raw == "" {
		return 0, nil
	}
	top, err := strconv.Atoi(raw)
	if err != nil || top <= 0 {
		return 0, cloudcompat.ErrMessagingInvalidRequest
	}
	return top, nil
}

func decodeMessagingJSON(r *http.Request, dst any) error {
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

func decodeOptionalMessagingJSON(r *http.Request, dst any) error {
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

type messagingBrokerReceiveQuery struct {
	MaxMessages int  `json:"maxMessages"`
	Peek        bool `json:"peek"`
}

func parseMessagingReceiveQuery(r *http.Request) (messagingBrokerReceiveQuery, error) {
	var out messagingBrokerReceiveQuery
	q := r.URL.Query()
	rawMax := strings.TrimSpace(q.Get("maxMessages"))
	if rawMax == "" {
		rawMax = strings.TrimSpace(q.Get("max-messages"))
	}
	if rawMax != "" {
		n, err := strconv.Atoi(rawMax)
		if err != nil || n <= 0 || n > 100 {
			return out, cloudcompat.ErrMessagingInvalidRequest
		}
		out.MaxMessages = n
	}
	if raw := strings.TrimSpace(q.Get("peek")); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return out, cloudcompat.ErrMessagingInvalidRequest
		}
		out.Peek = value
	}
	return out, nil
}

func (s *Server) handleMessaging(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "Authentication is required.")
		return
	}
	route := parseMessagingRoute(r)
	recorder := &dnsStatusWriter{ResponseWriter: w}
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
		targetKind := "messaging_queue"
		if route.topic != "" {
			targetUID = route.topic
			targetKind = "messaging_topic"
			if route.subscription != "" {
				targetUID = route.topic + "/" + route.subscription
				targetKind = "messaging_subscription"
			}
		}
		s.record(r, p, p.TenantUID, "", "messaging.request", targetUID, targetKind, result, messagingBrokerAuditDetails(r, &route, status))
	}()
	w = recorder

	if route.kind == messagingBrokerRouteUnsupported {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusNotImplemented, "OperationNotSupported", "The messaging operation is not supported. Supported operations: "+strings.Join(cloudcompat.MessagingSupportedOperations, ", ")+".")
		return
	}
	action := messagingBrokerAction(route, r.Method)
	tenantScope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if !messagingBrokerAllowed(s, p, action, tenantScope) {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The request is not authorized.")
		return
	}

	broker, admin := s.messagingBrokerAdapters()
	ctx := providers.WithMessagingTenant(r.Context(), p.TenantUID)

	switch route.kind {
	case messagingBrokerRouteQueues:
		if admin == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingAdminUnavailable)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleMessagingQueuesList(ctx, w, r, admin, route)
	case messagingBrokerRouteQueue:
		if admin == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingAdminUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			queue, err := admin.GetQueue(ctx, route.namespace, route.queue)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			cloudcompat.SetResponseHeaders(w, r)
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusOK)
				return
			}
			writeJSON(w, http.StatusOK, queue)
		case http.MethodPut:
			var info cloudcompat.MessagingQueueInfo
			if err := decodeMessagingJSON(r, &info); err != nil {
				s.writeMessagingError(w, r, cloudcompat.ErrMessagingInvalidRequest)
				return
			}
			info.Name = route.queue
			info.Namespace = route.namespace
			existed := true
			if _, err := admin.GetQueue(ctx, route.namespace, route.queue); err != nil {
				if errors.Is(err, cloudcompat.ErrMessagingQueueNotFound) {
					existed = false
				} else {
					s.writeMessagingError(w, r, err)
					return
				}
			}
			saved, err := admin.CreateOrUpdateQueue(ctx, info)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			status := http.StatusOK
			if !existed {
				status = http.StatusCreated
			}
			cloudcompat.SetResponseHeaders(w, r)
			writeJSON(w, status, saved)
		case http.MethodDelete:
			if err := admin.DeleteQueue(ctx, route.namespace, route.queue); err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			cloudcompat.SetResponseHeaders(w, r)
			w.WriteHeader(http.StatusNoContent)
		default:
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case messagingBrokerRouteQueueMsgs:
		if broker == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingBrokerUnavailable)
			return
		}
		switch r.Method {
		case http.MethodPost:
			var msg cloudcompat.MessagingMessage
			if err := decodeMessagingJSON(r, &msg); err != nil {
				s.writeMessagingError(w, r, cloudcompat.ErrMessagingInvalidRequest)
				return
			}
			queue, err := broker.Queue(ctx, route.namespace, route.queue)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			if strings.TrimSpace(msg.MessageID) == "" {
				msg.MessageID = cloudcompat.NewRequestID()
			}
			if sent, err := queue.Send(ctx, msg); err != nil {
				s.writeMessagingError(w, r, err)
				return
			} else {
				cloudcompat.SetResponseHeaders(w, r)
				writeJSON(w, http.StatusCreated, sent)
			}
		case http.MethodGet:
			opts, err := parseMessagingReceiveQuery(r)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			queue, err := broker.Queue(ctx, route.namespace, route.queue)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			msgs, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{MaxMessages: opts.MaxMessages, Peek: opts.Peek})
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			cloudcompat.SetResponseHeaders(w, r)
			writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "peek": opts.Peek})
		default:
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case messagingBrokerRouteQueueSettle:
		if broker == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingBrokerUnavailable)
			return
		}
		if r.Method != http.MethodPost {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		settleAction, err := cloudcompat.ParseMessagingSettleAction(route.action)
		if err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		var body struct {
			DeadLetterReason string `json:"deadLetterReason,omitempty"`
		}
		if err := decodeOptionalMessagingJSON(r, &body); err != nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingInvalidRequest)
			return
		}
		queue, err := broker.Queue(ctx, route.namespace, route.queue)
		if err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		if err := queue.Settle(ctx, cloudcompat.MessagingSettleCommand{
			LockToken: route.lockToken, Action: settleAction, DeadLetterReason: body.DeadLetterReason,
		}); err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		cloudcompat.SetResponseHeaders(w, r)
		writeJSON(w, http.StatusOK, map[string]any{"settled": true, "action": settleAction})
	case messagingBrokerRouteTopics:
		if admin == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingAdminUnavailable)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleMessagingTopicsList(ctx, w, r, admin, route)
	case messagingBrokerRouteTopic:
		if admin == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingAdminUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			topic, err := admin.GetTopic(ctx, route.namespace, route.topic)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			cloudcompat.SetResponseHeaders(w, r)
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusOK)
				return
			}
			writeJSON(w, http.StatusOK, topic)
		case http.MethodPut:
			var info cloudcompat.MessagingTopicInfo
			if err := decodeMessagingJSON(r, &info); err != nil {
				s.writeMessagingError(w, r, cloudcompat.ErrMessagingInvalidRequest)
				return
			}
			info.Name = route.topic
			info.Namespace = route.namespace
			existed := true
			if _, err := admin.GetTopic(ctx, route.namespace, route.topic); err != nil {
				if errors.Is(err, cloudcompat.ErrMessagingTopicNotFound) {
					existed = false
				} else {
					s.writeMessagingError(w, r, err)
					return
				}
			}
			saved, err := admin.CreateOrUpdateTopic(ctx, info)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			status := http.StatusOK
			if !existed {
				status = http.StatusCreated
			}
			cloudcompat.SetResponseHeaders(w, r)
			writeJSON(w, status, saved)
		case http.MethodDelete:
			if err := admin.DeleteTopic(ctx, route.namespace, route.topic); err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			cloudcompat.SetResponseHeaders(w, r)
			w.WriteHeader(http.StatusNoContent)
		default:
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case messagingBrokerRouteTopicMsgs:
		if broker == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingBrokerUnavailable)
			return
		}
		if r.Method != http.MethodPost {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		var msg cloudcompat.MessagingMessage
		if err := decodeMessagingJSON(r, &msg); err != nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingInvalidRequest)
			return
		}
		topic, err := broker.Topic(ctx, route.namespace, route.topic)
		if err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		if strings.TrimSpace(msg.MessageID) == "" {
			msg.MessageID = cloudcompat.NewRequestID()
		}
		if published, err := topic.Publish(ctx, msg); err != nil {
			s.writeMessagingError(w, r, err)
			return
		} else {
			cloudcompat.SetResponseHeaders(w, r)
			writeJSON(w, http.StatusCreated, published)
		}
	case messagingBrokerRouteSubs:
		if admin == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingAdminUnavailable)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleMessagingSubscriptionsList(ctx, w, r, admin, route)
	case messagingBrokerRouteSub:
		if admin == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingAdminUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			sub, err := admin.GetSubscription(ctx, route.namespace, route.topic, route.subscription)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			cloudcompat.SetResponseHeaders(w, r)
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusOK)
				return
			}
			writeJSON(w, http.StatusOK, sub)
		case http.MethodPut:
			var info cloudcompat.MessagingSubscriptionInfo
			if err := decodeMessagingJSON(r, &info); err != nil {
				s.writeMessagingError(w, r, cloudcompat.ErrMessagingInvalidRequest)
				return
			}
			info.Name = route.subscription
			info.Namespace = route.namespace
			info.Topic = route.topic
			existed := true
			if _, err := admin.GetSubscription(ctx, route.namespace, route.topic, route.subscription); err != nil {
				if errors.Is(err, cloudcompat.ErrMessagingSubscriptionNotFound) {
					existed = false
				} else {
					s.writeMessagingError(w, r, err)
					return
				}
			}
			saved, err := admin.CreateOrUpdateSubscription(ctx, info)
			if err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			status := http.StatusOK
			if !existed {
				status = http.StatusCreated
			}
			cloudcompat.SetResponseHeaders(w, r)
			writeJSON(w, status, saved)
		case http.MethodDelete:
			if err := admin.DeleteSubscription(ctx, route.namespace, route.topic, route.subscription); err != nil {
				s.writeMessagingError(w, r, err)
				return
			}
			cloudcompat.SetResponseHeaders(w, r)
			w.WriteHeader(http.StatusNoContent)
		default:
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case messagingBrokerRouteSubMsgs:
		if broker == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingBrokerUnavailable)
			return
		}
		if r.Method != http.MethodGet {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		opts, err := parseMessagingReceiveQuery(r)
		if err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		topic, err := broker.Topic(ctx, route.namespace, route.topic)
		if err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		msgs, err := topic.Receive(ctx, route.subscription, cloudcompat.MessagingReceiveOptions{MaxMessages: opts.MaxMessages, Peek: opts.Peek})
		if err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		cloudcompat.SetResponseHeaders(w, r)
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "peek": opts.Peek})
	case messagingBrokerRouteSubSettle:
		if broker == nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingBrokerUnavailable)
			return
		}
		if r.Method != http.MethodPost {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		settleAction, err := cloudcompat.ParseMessagingSettleAction(route.action)
		if err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		var body struct {
			DeadLetterReason string `json:"deadLetterReason,omitempty"`
		}
		if err := decodeOptionalMessagingJSON(r, &body); err != nil {
			s.writeMessagingError(w, r, cloudcompat.ErrMessagingInvalidRequest)
			return
		}
		topic, err := broker.Topic(ctx, route.namespace, route.topic)
		if err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		if err := topic.Settle(ctx, route.subscription, cloudcompat.MessagingSettleCommand{
			LockToken: route.lockToken, Action: settleAction, DeadLetterReason: body.DeadLetterReason,
		}); err != nil {
			s.writeMessagingError(w, r, err)
			return
		}
		cloudcompat.SetResponseHeaders(w, r)
		writeJSON(w, http.StatusOK, map[string]any{"settled": true, "action": settleAction})
	default:
		cloudcompat.WriteErrorForRequest(w, r, http.StatusNotImplemented, "OperationNotSupported", "The messaging operation is not supported. Supported operations: "+strings.Join(cloudcompat.MessagingSupportedOperations, ", ")+".")
	}
}

func (s *Server) handleMessagingQueuesList(ctx context.Context, w http.ResponseWriter, r *http.Request, admin cloudcompat.MessagingAdministrator, route messagingBrokerRoute) {
	top, err := messagingBrokerListTop(r)
	if err != nil {
		s.writeMessagingError(w, r, err)
		return
	}
	items, next, err := admin.ListQueues(ctx, route.namespace, cloudcompat.MessagingListOptions{Top: top, SkipToken: cloudcompat.ContinuationToken(r)})
	if err != nil {
		s.writeMessagingError(w, r, err)
		return
	}
	if items == nil {
		items = []cloudcompat.MessagingQueueInfo{}
	}
	nextLink := ""
	if next != "" {
		nextLink = cloudcompat.BuildNextLink(r, next)
	}
	cloudcompat.WritePage(w, r, items, nextLink)
}

func (s *Server) handleMessagingTopicsList(ctx context.Context, w http.ResponseWriter, r *http.Request, admin cloudcompat.MessagingAdministrator, route messagingBrokerRoute) {
	top, err := messagingBrokerListTop(r)
	if err != nil {
		s.writeMessagingError(w, r, err)
		return
	}
	items, next, err := admin.ListTopics(ctx, route.namespace, cloudcompat.MessagingListOptions{Top: top, SkipToken: cloudcompat.ContinuationToken(r)})
	if err != nil {
		s.writeMessagingError(w, r, err)
		return
	}
	if items == nil {
		items = []cloudcompat.MessagingTopicInfo{}
	}
	nextLink := ""
	if next != "" {
		nextLink = cloudcompat.BuildNextLink(r, next)
	}
	cloudcompat.WritePage(w, r, items, nextLink)
}

func (s *Server) handleMessagingSubscriptionsList(ctx context.Context, w http.ResponseWriter, r *http.Request, admin cloudcompat.MessagingAdministrator, route messagingBrokerRoute) {
	top, err := messagingBrokerListTop(r)
	if err != nil {
		s.writeMessagingError(w, r, err)
		return
	}
	items, next, err := admin.ListSubscriptions(ctx, route.namespace, route.topic, cloudcompat.MessagingListOptions{Top: top, SkipToken: cloudcompat.ContinuationToken(r)})
	if err != nil {
		s.writeMessagingError(w, r, err)
		return
	}
	if items == nil {
		items = []cloudcompat.MessagingSubscriptionInfo{}
	}
	nextLink := ""
	if next != "" {
		nextLink = cloudcompat.BuildNextLink(r, next)
	}
	cloudcompat.WritePage(w, r, items, nextLink)
}
