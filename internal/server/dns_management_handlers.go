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

	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

// Cloud DNS management-plane handlers.
//
// Mount DNSHandler on /api/v1/dns/zones/ (or /api/v1/resources/ for
// DNS-specific paths). It accepts Cloud DNS resource paths such as:
//
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones/{zone}
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones/{zone}/recordsets
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones/{zone}/{type}/{name}
//
// Supported methods are GET/HEAD (zone and record set reads, lists), PUT
// (zone or record set create/update), PATCH (tags/metadata/record update) and
// DELETE. Lists return Cloud value/nextLink envelopes with $top and
// $skiptoken. Authentication, RBAC and audit are enforced before calling the
// injected cloudcompat.DNSBackend.

type dnsServerState struct {
	mu      sync.Mutex
	backend cloudcompat.DNSBackend
}

var dnsStates sync.Map // map[*Server]*dnsServerState

func (s *Server) dnsState() *dnsServerState {
	if existing, ok := dnsStates.Load(s); ok {
		return existing.(*dnsServerState)
	}
	state := &dnsServerState{}
	actual, _ := dnsStates.LoadOrStore(s, state)
	return actual.(*dnsServerState)
}

// SetDNSBackend injects the DNS management backend used by
// DNSHandler. Passing nil makes the handler reply 503 until a backend is
// configured.
func (s *Server) SetDNSBackend(backend cloudcompat.DNSBackend) {
	state := s.dnsState()
	state.mu.Lock()
	state.backend = backend
	state.mu.Unlock()
}

func (s *Server) dnsBackend() cloudcompat.DNSBackend {
	state := s.dnsState()
	state.mu.Lock()
	backend := state.backend
	state.mu.Unlock()
	return backend
}

// DNSHandler returns the Cloud DNS management handler wrapped in
// MiniCloud authentication.
func (s *Server) DNSHandler() http.Handler {
	return s.auth(s.handleDNS)
}

type dnsStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *dnsStatusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *dnsStatusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

func dnsPath(r *http.Request) string {
	path := r.URL.Path
	for _, prefix := range []string{"/api/v1/dns/zones", "/api/v1/resources"} {
		if path == prefix {
			return "/"
		}
		if strings.HasPrefix(path, prefix+"/") {
			return strings.TrimPrefix(path, prefix)
		}
	}
	return path
}

func dnsAuditDetails(r *http.Request, route *cloudcompat.DNSRoute, status int) map[string]any {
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
	if version := cloudcompat.APIVersion(r); version != "" {
		details["apiVersion"] = version
	}
	return details
}

func dnsAction(method string) rbac.Action {
	switch method {
	case http.MethodGet, http.MethodHead:
		return rbac.ActionResourcesRead
	case http.MethodDelete:
		return rbac.ActionResourcesDelete
	default:
		return rbac.ActionResourcesWrite
	}
}

func dnsTop(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("$top"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("top"))
	}
	if raw == "" {
		return 0, nil
	}
	top, err := strconv.Atoi(raw)
	if err != nil || top <= 0 {
		return 0, cloudcompat.ErrDNSInvalidRequest
	}
	return top, nil
}

func dnsErrorStatus(err error) (int, string, string) {
	switch {
	case errors.Is(err, cloudcompat.ErrDNSZoneNotFound), errors.Is(err, cloudcompat.ErrDNSRecordSetNotFound):
		return http.StatusNotFound, "NotFound", "The DNS resource could not be found."
	case errors.Is(err, cloudcompat.ErrDNSZoneExists), errors.Is(err, cloudcompat.ErrDNSRecordSetExists):
		return http.StatusConflict, "Conflict", "The DNS resource already exists."
	case errors.Is(err, cloudcompat.ErrDNSInvalidRequest), errors.Is(err, cloudcompat.ErrDNSInvalidListToken):
		return http.StatusBadRequest, "InvalidRequest", "The DNS request is not valid."
	case errors.Is(err, cloudcompat.ErrDNSBackendNotConfigured):
		return http.StatusServiceUnavailable, "ServiceUnavailable", "The DNS backend is not configured."
	default:
		return http.StatusInternalServerError, "InternalError", "The server encountered an internal error."
	}
}

func (s *Server) writeDNSError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := dnsErrorStatus(err)
	cloudcompat.WriteErrorForRequest(w, r, status, code, message)
}

func dnsEtagHeader(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if normalized, err := cloudcompat.NormalizeETag(raw); err == nil {
		return normalized
	}
	return cloudcompat.FormatETag(strings.Trim(raw, `"`))
}

func dnsIfMatch(r *http.Request, currentETag string) (bool, error) {
	precondition, err := cloudcompat.IfMatchFromRequest(r)
	if err != nil {
		return false, cloudcompat.ErrDNSInvalidRequest
	}
	if !precondition.Present() {
		return true, nil
	}
	current := dnsEtagHeader(currentETag)
	if current == "" {
		return false, nil
	}
	return precondition.Matches(current), nil
}

func writeDNSJSON(w http.ResponseWriter, r *http.Request, status int, etag string, payload any) {
	cloudcompat.SetResponseHeaders(w, r)
	if header := dnsEtagHeader(etag); header != "" {
		w.Header().Set(cloudcompat.HeaderETag, header)
	}
	writeJSON(w, status, payload)
}

func decodeDNSJSON(r *http.Request, dst any) error {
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

func (s *Server) handleDNS(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusUnauthorized, "AuthenticationFailed", "Authentication is required.")
		return
	}

	var route *cloudcompat.DNSRoute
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
		targetUID := ""
		targetKind := "dns"
		if route != nil {
			targetKind = "dns_" + string(route.Kind)
			targetUID = route.Zone
			if route.Kind == cloudcompat.DNSRouteRecordSet {
				targetUID = route.Zone + "/" + strings.ToUpper(route.RecordType) + "/" + route.RecordName
			}
		}
		s.record(r, p, p.TenantUID, "", "dns.request", targetUID, targetKind, result, dnsAuditDetails(r, route, status))
	}()
	w = recorder

	if _, err := cloudcompat.RequireAPIVersion(r, cloudcompat.DNSAPIVersions...); err != nil {
		code := "InvalidApiVersionParameter"
		if errors.Is(err, cloudcompat.ErrMissingAPIVersion) {
			code = "MissingApiVersionParameter"
		}
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, code, "A supported api-version is required.")
		return
	}

	parsed, err := cloudcompat.ParseDNSPath(dnsPath(r))
	if err != nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidResourceId", "The DNS resource path is not valid.")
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
	if route.Scope.ResourceGroupName == "" && route.Kind != cloudcompat.DNSRouteZones {
		route.Scope.ResourceGroupName = "default"
	}

	action := dnsAction(r.Method)
	tenantScope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}
	if !s.scopedAllowed(p, cloudcompat.ServiceManagement, action, tenantScope) {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusForbidden, "AuthorizationFailed", "The request is not authorized.")
		return
	}

	backend := s.dnsBackend()
	if backend == nil {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusServiceUnavailable, "ServiceUnavailable", "The DNS backend is not configured.")
		return
	}

	ctx := WithDNSTenant(r.Context(), p.TenantUID)
	// method gating first so unsupported verbs are refused before body/state work.
	switch route.Kind {
	case cloudcompat.DNSRouteZones:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleDNSZoneList(ctx, w, r, backend, *route)
	case cloudcompat.DNSRouteZone:
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.handleDNSZoneGet(ctx, w, r, backend, *route)
		case http.MethodPut:
			s.handleDNSZonePut(ctx, w, r, backend, *route)
		case http.MethodPatch:
			s.handleDNSZonePatch(ctx, w, r, backend, *route)
		case http.MethodDelete:
			s.handleDNSZoneDelete(ctx, w, r, backend, *route)
		default:
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	case cloudcompat.DNSRouteRecordSets:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
			return
		}
		s.handleDNSRecordSetList(ctx, w, r, backend, *route)
	case cloudcompat.DNSRouteRecordSet:
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.handleDNSRecordSetGet(ctx, w, r, backend, *route)
		case http.MethodPut:
			s.handleDNSRecordSetPut(ctx, w, r, backend, *route)
		case http.MethodPatch:
			s.handleDNSRecordSetPatch(ctx, w, r, backend, *route)
		case http.MethodDelete:
			s.handleDNSRecordSetDelete(ctx, w, r, backend, *route)
		default:
			cloudcompat.WriteErrorForRequest(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The HTTP method is not allowed.")
		}
	default:
		cloudcompat.WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidResourceId", "The DNS resource path is not valid.")
	}
}

func (s *Server) handleDNSZoneList(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	top, err := dnsTop(r)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	zones, next, err := backend.ListZones(ctx, route.Scope, cloudcompat.DNSListOptions{
		Top:       top,
		SkipToken: cloudcompat.ContinuationToken(r),
	})
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	if zones == nil {
		zones = []cloudcompat.DNSZone{}
	}
	nextLink := ""
	if next != "" {
		nextLink = cloudcompat.BuildNextLink(r, next)
	}
	cloudcompat.WritePage(w, r, zones, nextLink)
}

func (s *Server) handleDNSZoneGet(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	zone, err := backend.GetZone(ctx, route.Scope, route.Zone)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	cloudcompat.SetResponseHeaders(w, r)
	if header := dnsEtagHeader(zone.ETag); header != "" {
		w.Header().Set(cloudcompat.HeaderETag, header)
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, zone)
}

func (s *Server) handleDNSZonePut(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	var zone cloudcompat.DNSZone
	if err := decodeDNSJSON(r, &zone); err != nil {
		s.writeDNSError(w, r, cloudcompat.ErrDNSInvalidRequest)
		return
	}
	zone.Name = route.Zone
	zone.ID = ""
	zone.Type = ""
	zone.ETag = ""
	existed := true
	current, err := backend.GetZone(ctx, route.Scope, route.Zone)
	if err != nil {
		if errors.Is(err, cloudcompat.ErrDNSZoneNotFound) {
			existed = false
			current = cloudcompat.DNSZone{}
		} else {
			s.writeDNSError(w, r, err)
			return
		}
	}
	matches, err := dnsIfMatch(r, current.ETag)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	if !matches {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	saved, err := backend.CreateOrUpdateZone(ctx, route.Scope, zone)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	status := http.StatusOK
	if !existed {
		status = http.StatusCreated
	}
	writeDNSJSON(w, r, status, saved.ETag, saved)
}

func (s *Server) handleDNSZonePatch(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	var patch cloudcompat.DNSZonePatch
	if err := decodeDNSJSON(r, &patch); err != nil {
		s.writeDNSError(w, r, cloudcompat.ErrDNSInvalidRequest)
		return
	}
	current, err := backend.GetZone(ctx, route.Scope, route.Zone)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	matches, err := dnsIfMatch(r, current.ETag)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	if !matches {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	saved, err := backend.UpdateZone(ctx, route.Scope, route.Zone, patch)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	writeDNSJSON(w, r, http.StatusOK, saved.ETag, saved)
}

func (s *Server) handleDNSZoneDelete(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	current, err := backend.GetZone(ctx, route.Scope, route.Zone)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	matches, err := dnsIfMatch(r, current.ETag)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	if !matches {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	if err := backend.DeleteZone(ctx, route.Scope, route.Zone); err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	cloudcompat.SetResponseHeaders(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDNSRecordSetList(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	top, err := dnsTop(r)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	recordType := strings.TrimSpace(route.RecordType)
	if recordType != "" {
		normalized, err := cloudcompat.NormalizeDNSRecordType(recordType)
		if err != nil {
			s.writeDNSError(w, r, err)
			return
		}
		recordType = normalized
	}
	records, next, err := backend.ListRecordSets(ctx, route.Scope, route.Zone, cloudcompat.DNSListOptions{
		Top:        top,
		SkipToken:  cloudcompat.ContinuationToken(r),
		RecordType: recordType,
	})
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	if records == nil {
		records = []cloudcompat.DNSRecordSet{}
	}
	nextLink := ""
	if next != "" {
		nextLink = cloudcompat.BuildNextLink(r, next)
	}
	cloudcompat.WritePage(w, r, records, nextLink)
}

func (s *Server) handleDNSRecordSetGet(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	recordType, err := cloudcompat.NormalizeDNSRecordType(route.RecordType)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	record, err := backend.GetRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	cloudcompat.SetResponseHeaders(w, r)
	if header := dnsEtagHeader(record.ETag); header != "" {
		w.Header().Set(cloudcompat.HeaderETag, header)
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (s *Server) handleDNSRecordSetPut(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	recordType, err := cloudcompat.NormalizeDNSRecordType(route.RecordType)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	var record cloudcompat.DNSRecordSet
	if err := decodeDNSJSON(r, &record); err != nil {
		s.writeDNSError(w, r, cloudcompat.ErrDNSInvalidRequest)
		return
	}
	record.Name = route.RecordName
	record.Type = cloudcompat.DNSRecordSetResourceType(recordType)
	record.ID = ""
	record.ETag = ""
	existed := true
	current, err := backend.GetRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName)
	if err != nil {
		if errors.Is(err, cloudcompat.ErrDNSRecordSetNotFound) {
			existed = false
			current = cloudcompat.DNSRecordSet{}
		} else {
			s.writeDNSError(w, r, err)
			return
		}
	}
	matches, err := dnsIfMatch(r, current.ETag)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	if !matches {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	saved, err := backend.CreateOrUpdateRecordSet(ctx, route.Scope, route.Zone, record)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	status := http.StatusOK
	if !existed {
		status = http.StatusCreated
	}
	writeDNSJSON(w, r, status, saved.ETag, saved)
}

func (s *Server) handleDNSRecordSetPatch(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	recordType, err := cloudcompat.NormalizeDNSRecordType(route.RecordType)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	var body cloudcompat.DNSRecordSet
	if err := decodeDNSJSON(r, &body); err != nil {
		s.writeDNSError(w, r, cloudcompat.ErrDNSInvalidRequest)
		return
	}
	current, err := backend.GetRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	matches, err := dnsIfMatch(r, current.ETag)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	if !matches {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	saved, err := backend.UpdateRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName, body.Properties)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	writeDNSJSON(w, r, http.StatusOK, saved.ETag, saved)
}

func (s *Server) handleDNSRecordSetDelete(ctx context.Context, w http.ResponseWriter, r *http.Request, backend cloudcompat.DNSBackend, route cloudcompat.DNSRoute) {
	recordType, err := cloudcompat.NormalizeDNSRecordType(route.RecordType)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	current, err := backend.GetRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	matches, err := dnsIfMatch(r, current.ETag)
	if err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	if !matches {
		cloudcompat.WriteErrorForRequest(w, r, http.StatusPreconditionFailed, "PreconditionFailed", "The DNS resource ETag does not match.")
		return
	}
	if err := backend.DeleteRecordSet(ctx, route.Scope, route.Zone, recordType, route.RecordName); err != nil {
		s.writeDNSError(w, r, err)
		return
	}
	cloudcompat.SetResponseHeaders(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// decodeJSONBody is a small helper shared by DNS/messaging handlers. It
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
