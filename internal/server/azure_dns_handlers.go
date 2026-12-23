package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

// Azure DNS management-plane handlers.
//
// Mount AzureDNSHandler on /api/v1/azure/dns/ (or /api/v1/azure/arm/ for
// DNS-specific paths). It accepts Azure DNS ARM paths such as:
//
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones/{zone}
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones/{zone}/recordsets
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones/{zone}/{type}/{name}
//
// Supported methods are GET/HEAD (zone and record set reads, lists), PUT
// (zone or record set create/update), PATCH (tags/metadata/record update) and
// DELETE. Lists return Azure value/nextLink envelopes with $top and
// $skiptoken. Authentication, RBAC and audit are enforced before calling the
// injected azurecompat.DNSBackend.

type azureDNSServerState struct {
	mu      sync.Mutex
	backend azurecompat.DNSBackend
}

var azureDNSStates sync.Map // map[*Server]*azureDNSServerState

func (s *Server) azureDNSState() *azureDNSServerState {
	if existing, ok := azureDNSStates.Load(s); ok {
		return existing.(*azureDNSServerState)
	}
	state := &azureDNSServerState{}
	actual, _ := azureDNSStates.LoadOrStore(s, state)
	return actual.(*azureDNSServerState)
}

// SetAzureDNSBackend injects the DNS management backend used by
// AzureDNSHandler. Passing nil makes the handler reply 503 until a backend is
// configured.
func (s *Server) SetAzureDNSBackend(backend azurecompat.DNSBackend) {
	state := s.azureDNSState()
	state.mu.Lock()
	state.backend = backend
	state.mu.Unlock()
}

func (s *Server) azureDNSBackend() azurecompat.DNSBackend {
	state := s.azureDNSState()
	state.mu.Lock()
	backend := state.backend
	state.mu.Unlock()
	return backend
}

// AzureDNSHandler returns the Azure DNS management handler wrapped in
// MiniCloud authentication.
func (s *Server) AzureDNSHandler() http.Handler {
	return s.auth(s.handleAzureDNS)
}

type azureDNSStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *azureDNSStatusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *azureDNSStatusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

func azureDNSPath(r *http.Request) string {
	path := r.URL.Path
	for _, prefix := range []string{"/api/v1/azure/dns", "/api/v1/dns/azure", "/api/v1/azure/arm"} {
		if path == prefix {
			return "/"
		}
		if strings.HasPrefix(path, prefix+"/") {
			return strings.TrimPrefix(path, prefix)
		}
	}
	return path
}

func azureDNSAuditDetails(r *http.Request, route *azurecompat.DNSRoute, status int) map[string]any {
	details := map[string]any{
		"method": r.Method,
		"status": status,
	}
	if route != nil {
		if route.Scope.SubscriptionID != "" {
			details["subscriptionId"] = route.Scope.SubscriptionID
		}
		if route.Scope.ResourceGroupName != "" {
			details["resourceGroupName"] = route.Scope.ResourceGroupName
		}
		if route.Zone != "" {
			details["zone"] = route.Zone
		}
		if route.RecordType != "" {
			details["recordType"] = route.RecordType
		}
		if route.RecordName != "" {
			details["recordName"] = route.RecordName
		}
		details["routeKind"] = string(route.Kind)
	}
	if version := azurecompat.APIVersion(r); version != "" {
		details["apiVersion"] = version
	}
	return details
}

func azureDNSAction(method string) rbac.Action {
	switch method {
	case http.MethodGet, http.MethodHead:
		return rbac.ActionResourcesRead
	case http.MethodDelete:
		return rbac.ActionResourcesDelete
	default:
		return rbac.ActionResourcesWrite
	}
}

func azureDNSTop(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("$top"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("top"))
	}
	if raw == "" {
		return 0, nil
	}
	top, err := strconv.Atoi(raw)
	if err != nil || top <= 0 {
		return 0, azurecompat.ErrDNSInvalidRequest
	}
	return top, nil
}

func azureDNSErrorStatus(err error) (int, string, string) {
	switch {
	case errors.Is(err, azurecompat.ErrDNSZoneNotFound), errors.Is(err, azurecompat.ErrDNSRecordSetNotFound):
		return http.StatusNotFound, "NotFound", "The DNS resource could not be found."
	case errors.Is(err, azurecompat.ErrDNSZoneExists), errors.Is(err, azurecompat.ErrDNSRecordSetExists):
		return http.StatusConflict, "Conflict", "The DNS resource already exists."
	case errors.Is(err, azurecompat.ErrDNSInvalidRequest), errors.Is(err, azurecompat.ErrDNSInvalidListToken):
		return http.StatusBadRequest, "InvalidRequest", "The DNS request is not valid."
	case errors.Is(err, azurecompat.ErrDNSBackendNotConfigured):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "The DNS backend is not configured."
	default:
		return http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
}

func (s *Server) writeAzureDNSError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := azureDNSErrorStatus(err)
	azurecompat.WriteErrorForRequest(w, r, status, code, message)
}

func azureDNSEtagHeader(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if normalized, err := azurecompat.NormalizeETag(raw); err == nil {
		return normalized
	}
	return azurecompat.FormatETag(strings.Trim(raw, `"`))
}

func azureDNSIfMatch(r *http.Request, currentETag string) (bool, error) {
	precondition, err := azurecompat.IfMatchFromRequest(r)
	if err != nil {
		return false, azurecompat.ErrDNSInvalidRequest
	}
	if !precondition.Present() {
		return true, nil
	}
	current := azureDNSEtagHeader(currentETag)
	if current == "" {
		return false, nil
	}
	return precondition.Matches(current), nil
}

func writeAzureDNSJSON(w http.ResponseWriter, r *http.Request, status int, etag string, payload any) {
	azurecompat.SetAzureResponseHeaders(w, r)
	if header := azureDNSEtagHeader(etag); header != "" {
		w.Header().Set(azurecompat.HeaderETag, header)
	}
	writeJSON(w, status, payload)
}

func decodeAzureDNSJSON(r *http.Request, dst any) error {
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

func (s *Server) handleAzureDNS(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		azurecompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "Authentication is required.")
		return
	}

	var route *azurecompat.DNSRoute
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
		targetUID := ""
		targetKind := "dns"
		if route != nil {
			targetKind = "dns_" + string(route.Kind)
			targetUID = route.Zone
			if route.Kind == azurecompat.DNSRouteRecordSet {
				targetUID = route.Zone + "/" + strings.ToUpper(route.RecordType) + "/" + route.RecordName
			}
		}
		s.record(r, p, p.TenantUID, "", "azure.dns.request", targetUID, targetKind, result, azureDNSAuditDetails(r, route, status))
	}()
	w = recorder

	if _, err := azurecompat.RequireAPIVersion(r, azurecompat.DNSAPIVersions...); err != nil {
		code := "InvalidApiVersionParameter"
		if errors.Is(err, azurecompat.ErrMissingAPIVersion) {
			code = "MissingApiVersionParameter"
		}
		azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, code, "A supported api-version is required.")
		return
	}

	parsed, err := azurecompat.ParseDNSPath(azureDNSPath(r))
	if err != nil {
		azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidResourceId", "The DNS resource path is not valid.")
		return
	}
	route = &parsed

	query := r.URL.Query()
	if route.Scope.SubscriptionID == "" {
		route.Scope.SubscriptionID = strings.TrimSpace(query.Get("subscriptionId"))
	}
	if route.Scope.SubscriptionID == "" {
		route.Scope.SubscriptionID = "default"
	}
	if route.Scope.ResourceGroupName == "" {
		route.Scope.ResourceGroupName = strings.TrimSpace(query.Get("resourceGroupName"))
	}
	if route.Scope.ResourceGroupName == "" && route.Kind != azurecompat.DNSRouteZones {
		route.Scope.ResourceGroupName = "default"
	}

	action := azureDNSAction(r.Method)
	tenantScope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if !s.azureScopedAllowed(p, azurecompat.ServiceManagement, action, tenantScope) {
		azurecompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The request is not authorized.")
		return
	}

	backend := s.azureDNSBackend()
	if backend == nil {
		azurecompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "The DNS backend is not configured.")
		return
	}

	ctx := WithAzureDNSTenant(r.Context(), p.TenantUID)
	// method gating first so unsupported verbs are refused before body/state work.
	switch route.Kind {
	case azurecompat.DNSRouteZones:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleAzureDNSZoneList(ctx, w, r, backend, *route)
	case azurecompat.DNSRouteZone:
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.handleAzureDNSZoneGet(ctx, w, r, backend, *route)
		case http.MethodPut:
			s.handleAzureDNSZonePut(ctx, w, r, backend, *route)
		case http.MethodPatch:
			s.handleAzureDNSZonePatch(ctx, w, r, backend, *route)
		case http.MethodDelete:
			s.handleAzureDNSZoneDelete(ctx, w, r, backend, *route)
		default:
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case azurecompat.DNSRouteRecordSets:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleAzureDNSRecordSetList(ctx, w, r, backend, *route)
	case azurecompat.DNSRouteRecordSet:
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.handleAzureDNSRecordSetGet(ctx, w, r, backend, *route)
		case http.MethodPut:
			s.handleAzureDNSRecordSetPut(ctx, w, r, backend, *route)
		case http.MethodPatch:
			s.handleAzureDNSRecordSetPatch(ctx, w, r, backend, *route)
		case http.MethodDelete:
			s.handleAzureDNSRecordSetDelete(ctx, w, r, backend, *route)
		default:
			azurecompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	default:
		azurecompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidResourceId", "The DNS resource path is not valid.")
	}
}

func (s *Server) handleAzureDNSZoneList(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	top, err := azureDNSTop(r)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	zones, next, err := backend.ListZones(ctx, route.Scope, azurecompat.DNSListOptions{
		Top:       top,
		SkipToken: azurecompat.ContinuationToken(r),
	})
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	if zones == nil {
		zones = []azurecompat.DNSZone{}
	}
	nextLink := ""
	if next != "" {
		nextLink = azurecompat.BuildNextLink(r, next)
	}
	azurecompat.WriteAzurePage(w, r, zones, nextLink)
}

func (s *Server) handleAzureDNSZoneGet(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	zone, err := backend.GetZone(ctx, route.Scope, route.Zone)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	azurecompat.SetAzureResponseHeaders(w, r)
	if header := azureDNSEtagHeader(zone.ETag); header != "" {
		w.Header().Set(azurecompat.HeaderETag, header)
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, zone)
}

func (s *Server) handleAzureDNSZonePut(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	var zone azurecompat.DNSZone
	if err := decodeAzureDNSJSON(r, &zone); err != nil {
		s.writeAzureDNSError(w, r, azurecompat.ErrDNSInvalidRequest)
		return
	}
	zone.Name = route.Zone
	zone.ID = ""
	zone.Type = ""
	zone.ETag = ""
	existed := true
	current, err := backend.GetZone(ctx, route.Scope, route.Zone)
	if err != nil {
		if errors.Is(err, azurecompat.ErrDNSZoneNotFound) {
			existed = false
			current = azurecompat.DNSZone{}
		} else {
			s.writeAzureDNSError(w, r, err)
			return
		}
	}
	matches, err := azureDNSIfMatch(r, current.ETag)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	if !matches {
		azurecompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	saved, err := backend.CreateOrUpdateZone(ctx, route.Scope, zone)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	status := http.StatusOK
	if !existed {
		status = http.StatusCreated
	}
	writeAzureDNSJSON(w, r, status, saved.ETag, saved)
}

func (s *Server) handleAzureDNSZonePatch(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	var patch azurecompat.DNSZonePatch
	if err := decodeAzureDNSJSON(r, &patch); err != nil {
		s.writeAzureDNSError(w, r, azurecompat.ErrDNSInvalidRequest)
		return
	}
	current, err := backend.GetZone(ctx, route.Scope, route.Zone)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	matches, err := azureDNSIfMatch(r, current.ETag)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	if !matches {
		azurecompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	saved, err := backend.UpdateZone(ctx, route.Scope, route.Zone, patch)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	writeAzureDNSJSON(w, r, http.StatusOK, saved.ETag, saved)
}

func (s *Server) handleAzureDNSZoneDelete(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	current, err := backend.GetZone(ctx, route.Scope, route.Zone)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	matches, err := azureDNSIfMatch(r, current.ETag)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	if !matches {
		azurecompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	if err := backend.DeleteZone(ctx, route.Scope, route.Zone); err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	azurecompat.SetAzureResponseHeaders(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAzureDNSRecordSetList(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	top, err := azureDNSTop(r)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	recordType := strings.TrimSpace(route.RecordType)
	if recordType != "" {
		normalized, err := azurecompat.NormalizeDNSRecordType(recordType)
		if err != nil {
			s.writeAzureDNSError(w, r, err)
			return
		}
		recordType = normalized
	}
	records, next, err := backend.ListRecordSets(ctx, route.Scope, route.Zone, azurecompat.DNSListOptions{
		Top:        top,
		SkipToken:  azurecompat.ContinuationToken(r),
		RecordType: recordType,
	})
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	if records == nil {
		records = []azurecompat.DNSRecordSet{}
	}
	nextLink := ""
	if next != "" {
		nextLink = azurecompat.BuildNextLink(r, next)
	}
	azurecompat.WriteAzurePage(w, r, records, nextLink)
}

func (s *Server) handleAzureDNSRecordSetGet(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	recordType, err := azurecompat.NormalizeDNSRecordType(route.RecordType)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	record, err := backend.GetRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	azurecompat.SetAzureResponseHeaders(w, r)
	if header := azureDNSEtagHeader(record.ETag); header != "" {
		w.Header().Set(azurecompat.HeaderETag, header)
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (s *Server) handleAzureDNSRecordSetPut(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	recordType, err := azurecompat.NormalizeDNSRecordType(route.RecordType)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	var record azurecompat.DNSRecordSet
	if err := decodeAzureDNSJSON(r, &record); err != nil {
		s.writeAzureDNSError(w, r, azurecompat.ErrDNSInvalidRequest)
		return
	}
	record.Name = route.RecordName
	record.Type = azurecompat.DNSRecordSetResourceType(recordType)
	record.ID = ""
	record.ETag = ""
	existed := true
	current, err := backend.GetRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName)
	if err != nil {
		if errors.Is(err, azurecompat.ErrDNSRecordSetNotFound) {
			existed = false
			current = azurecompat.DNSRecordSet{}
		} else {
			s.writeAzureDNSError(w, r, err)
			return
		}
	}
	matches, err := azureDNSIfMatch(r, current.ETag)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	if !matches {
		azurecompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	saved, err := backend.CreateOrUpdateRecordSet(ctx, route.Scope, route.Zone, record)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	status := http.StatusOK
	if !existed {
		status = http.StatusCreated
	}
	writeAzureDNSJSON(w, r, status, saved.ETag, saved)
}

func (s *Server) handleAzureDNSRecordSetPatch(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	recordType, err := azurecompat.NormalizeDNSRecordType(route.RecordType)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	var body azurecompat.DNSRecordSet
	if err := decodeAzureDNSJSON(r, &body); err != nil {
		s.writeAzureDNSError(w, r, azurecompat.ErrDNSInvalidRequest)
		return
	}
	current, err := backend.GetRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	matches, err := azureDNSIfMatch(r, current.ETag)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	if !matches {
		azurecompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	saved, err := backend.UpdateRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName, body.Properties)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	writeAzureDNSJSON(w, r, http.StatusOK, saved.ETag, saved)
}

func (s *Server) handleAzureDNSRecordSetDelete(ctx context.Context, w http.ResponseWriter, r *http.Request, backend azurecompat.DNSBackend, route azurecompat.DNSRoute) {
	recordType, err := azurecompat.NormalizeDNSRecordType(route.RecordType)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	current, err := backend.GetRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	matches, err := azureDNSIfMatch(r, current.ETag)
	if err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	if !matches {
		azurecompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	if err := backend.DeleteRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName); err != nil {
		s.writeAzureDNSError(w, r, err)
		return
	}
	azurecompat.SetAzureResponseHeaders(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// decodeJSONBody is a small helper shared by DNS/Service Bus handlers. It
// enforces JSON syntax, rejects unknown fields and trailing data.
func decodeJSONBody(body []byte, dst any) error {
	if len(body) == 0 {
		return errors.New("empty body")
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}
