package server

import (
	"net/http"
	"strings"
	"sync"
)

// Azure Event Hubs HTTP compatibility alias.
//
// Routes to register in server.go (not modified by this workshop; call
// RegisterAzureEventHubsRoutes from server.New to mount them):
//
//	POST /api/v1/azure/eventhubs/token       -> s.AzureEventHubsTokenHandler()
//	ANY  /api/v1/azure/eventhubs/{rest...}   -> s.AzureEventHubsHandler()
//
// The alias rewrites the /api/v1/azure/eventhubs prefix to
// /api/v1/azure/servicebus and delegates to the existing Service Bus handler
// and token handler. It intentionally adds no messaging engine: Event Hubs
// aliases (eventhubs/consumergroups), queue/topic/subscription management,
// message send/receive/settle, RBAC, audit and CBS/JWT validation remain owned
// by the Service Bus handler and internal/azurecompat. Unsupported operations
// and protocol wire state machines stay explicit refusals documented in
// docs/compatibility/azure-sdk-matrix.md and
// docs/operations/azure-compat-surfaces.md.

const (
	azureEventHubsRoutePrefix      = "/api/v1/azure/eventhubs"
	azureServiceBusRoutePrefix     = "/api/v1/azure/servicebus"
	azureEventHubsTokenRouteSuffix = "/token"
)

type azureEventHubsServerState struct {
	mu               sync.Mutex
	routesRegistered bool
}

var azureEventHubsServerStates sync.Map // map[*Server]*azureEventHubsServerState

func (s *Server) azureEventHubsState() *azureEventHubsServerState {
	if existing, ok := azureEventHubsServerStates.Load(s); ok {
		return existing.(*azureEventHubsServerState)
	}
	state := &azureEventHubsServerState{}
	actual, _ := azureEventHubsServerStates.LoadOrStore(s, state)
	return actual.(*azureEventHubsServerState)
}

// rewriteAzureEventHubsRequest clones r with the Event Hubs base prefix
// rewritten to the Service Bus base prefix. Segments below the prefix
// (eventhubs/consumergroups aliases, namespaces, messages/settle) are kept
// unchanged, as are the method, headers, body and query string. Requests
// outside the Event Hubs prefix are returned unchanged.
func rewriteAzureEventHubsRequest(r *http.Request) *http.Request {
	if r == nil || r.URL == nil {
		return r
	}
	path := r.URL.Path
	if path != azureEventHubsRoutePrefix && !strings.HasPrefix(path, azureEventHubsRoutePrefix+"/") {
		return r
	}
	target := azureServiceBusRoutePrefix
	if len(path) > len(azureEventHubsRoutePrefix) {
		target += path[len(azureEventHubsRoutePrefix):]
	}
	cloned := r.Clone(r.Context())
	u := *r.URL
	u.Path = target
	u.RawPath = ""
	cloned.URL = &u
	return cloned
}

// AzureEventHubsHandler returns the authenticated Event Hubs HTTP alias
// handler. It rewrites /api/v1/azure/eventhubs/... to the Service Bus handler
// while preserving Event Hubs entity aliases (eventhubs/consumergroups).
func (s *Server) AzureEventHubsHandler() http.Handler {
	return s.auth(s.handleAzureEventHubs)
}

func (s *Server) handleAzureEventHubs(w http.ResponseWriter, r *http.Request) {
	s.handleAzureServiceBus(w, rewriteAzureEventHubsRequest(r))
}

// AzureEventHubsTokenHandler validates an MSI/SPN JWT or AMQP CBS put-token
// request through the existing Service Bus token handler and returns only the
// sanitized TokenIdentity (never the raw token).
func (s *Server) AzureEventHubsTokenHandler() http.Handler {
	return http.HandlerFunc(s.handleAzureEventHubsToken)
}

func (s *Server) handleAzureEventHubsToken(w http.ResponseWriter, r *http.Request) {
	s.handleAzureServiceBusToken(w, rewriteAzureEventHubsRequest(r))
}

var azureEventHubsHTTPMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
}

type azureRouteMethodReporter interface {
	openAPIRouteMethods() map[string]map[string]bool
}

func azureEventHubsRoutesPresent(mux any) bool {
	reporter, ok := mux.(azureRouteMethodReporter)
	if !ok {
		return false
	}
	registered := reporter.openAPIRouteMethods()
	if !registered[azureEventHubsRoutePrefix+azureEventHubsTokenRouteSuffix][http.MethodPost] {
		return false
	}
	wildcard := azureEventHubsRoutePrefix + "/{rest...}"
	for _, method := range azureEventHubsHTTPMethods {
		if !registered[wildcard][method] {
			return false
		}
	}
	return true
}

// RegisterAzureEventHubsRoutes mounts the additive Event Hubs HTTP alias
// routes on the server mux. It is idempotent and ready to be called from
// server.New next to RegisterAzureMQTTRoutes. If the same routes are already
// mounted (for example directly in server.go), it leaves them untouched to
// avoid duplicate ServeMux patterns.
func (s *Server) RegisterAzureEventHubsRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	state := s.azureEventHubsState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.routesRegistered {
		return
	}
	if azureEventHubsRoutesPresent(s.mux) {
		state.routesRegistered = true
		return
	}
	handler := s.AzureEventHubsHandler()
	tokenHandler := s.AzureEventHubsTokenHandler()
	s.mux.Handle("POST "+azureEventHubsRoutePrefix+azureEventHubsTokenRouteSuffix, tokenHandler)
	for _, method := range azureEventHubsHTTPMethods {
		s.mux.Handle(method+" "+azureEventHubsRoutePrefix, handler)
		s.mux.Handle(method+" "+azureEventHubsRoutePrefix+"/{rest...}", handler)
	}
	state.routesRegistered = true
}
