package server

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/observability"
	"github.com/philipota/minicloud/internal/rbac"
)

// Prometheus metrics and detailed health endpoints.
//
// Routes are ready to mount from server.New via RegisterObservabilityRoutes:
//
//	GET /metrics                       -> s.ObservabilityMetricsHandler()
//	GET /api/v1/health/details        -> s.HealthDetailsHandler()
//	GET /api/v1/health/history        -> s.HealthDetailsHandler()
//
// Both handlers require authentication and settings/read on the caller tenant.
// The health details handler accepts ?component=<name> to filter components
// and keeps a bounded in-memory history (DefaultHistoryLimit, 50 snapshots).
// Metrics contain only statuses, latencies and non-secret counter labels;
// component messages are never exported. Platform-wide edge gauges are only
// appended for direct loopback scrapes with settings/manage (never through the
// public Corvus/ingress path, which carries forwarding headers).

type observabilityServerState struct {
	mu               sync.Mutex
	sources          observability.MetricSources
	exporter         *observability.Exporter
	history          *observability.ReportHistory
	routesRegistered bool
}

var observabilityServerStates sync.Map // map[*Server]*observabilityServerState

func newObservabilityServerState() *observabilityServerState {
	sources := observability.MetricSources{}
	return &observabilityServerState{
		sources:  sources,
		exporter: observability.NewExporter(observability.Options{}, sources),
		history:  observability.NewReportHistory(observability.DefaultHistoryLimit),
	}
}

func (s *Server) observabilityState() *observabilityServerState {
	if existing, ok := observabilityServerStates.Load(s); ok {
		return existing.(*observabilityServerState)
	}
	state := newObservabilityServerState()
	actual, _ := observabilityServerStates.LoadOrStore(s, state)
	return actual.(*observabilityServerState)
}

// ConfigureObservabilityMetrics injects the optional Key Vault, Blob, gateway,
// credential and shared-service counter sources rendered by /metrics.
func (s *Server) ConfigureObservabilityMetrics(sources observability.MetricSources) {
	if s == nil {
		return
	}
	state := s.observabilityState()
	state.mu.Lock()
	state.sources = sources
	state.exporter.SetSources(sources)
	state.mu.Unlock()
}

// SetObservabilityMetricSources is an alias for ConfigureObservabilityMetrics.
func (s *Server) SetObservabilityMetricSources(sources observability.MetricSources) {
	s.ConfigureObservabilityMetrics(sources)
}

func (s *Server) mutateObservabilityMetrics(mutate func(*observability.MetricSources)) {
	if s == nil {
		return
	}
	state := s.observabilityState()
	state.mu.Lock()
	mutate(&state.sources)
	state.exporter.SetSources(state.sources)
	state.mu.Unlock()
}

// SetKeyVaultMetricsSource injects Key Vault request counters.
func (s *Server) SetKeyVaultMetricsSource(source observability.KeyVaultCounterSource) {
	s.mutateObservabilityMetrics(func(sources *observability.MetricSources) {
		sources.KeyVault = source
	})
}

// SetBlobMetricsSource injects Blob storage request counters.
func (s *Server) SetBlobMetricsSource(source observability.BlobCounterSource) {
	s.mutateObservabilityMetrics(func(sources *observability.MetricSources) {
		sources.Blob = source
	})
}

// SetGatewayMetricsSource injects SQL/cache gateway counters.
func (s *Server) SetGatewayMetricsSource(source observability.GatewayCounterSource) {
	s.mutateObservabilityMetrics(func(sources *observability.MetricSources) {
		sources.Gateway = source
	})
}

// SetCredentialsMetricsSource injects database credential counters.
func (s *Server) SetCredentialsMetricsSource(source observability.CredentialsCounterSource) {
	s.mutateObservabilityMetrics(func(sources *observability.MetricSources) {
		sources.Credentials = source
	})
}

// SetSharedServicesMetricsSource injects shared-services counters.
func (s *Server) SetSharedServicesMetricsSource(source observability.SharedServicesCounterSource) {
	s.mutateObservabilityMetrics(func(sources *observability.MetricSources) {
		sources.SharedServices = source
	})
}

func (s *Server) observabilityExporter() *observability.Exporter {
	state := s.observabilityState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.exporter == nil {
		state.exporter = observability.NewExporter(observability.Options{}, state.sources)
	}
	return state.exporter
}

func (s *Server) observabilityHistory() *observability.ReportHistory {
	state := s.observabilityState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.history == nil {
		state.history = observability.NewReportHistory(observability.DefaultHistoryLimit)
	}
	return state.history
}

func (s *Server) observabilityHealthAggregator(ctx context.Context, tenantUID string) *observability.Aggregator {
	pkiProbe := observability.NewPKIProbe(func(context.Context) ([]observability.CertificateMetadata, error) {
		if s == nil || s.pki == nil {
			return nil, context.Canceled
		}
		st, err := s.pki.Status()
		if err != nil {
			return nil, err
		}
		out := []observability.CertificateMetadata{
			{Name: "root", NotBefore: st.Root.NotBefore, NotAfter: st.Root.NotAfter},
			{Name: "intermediate", NotBefore: st.Intermediate.NotBefore, NotAfter: st.Intermediate.NotAfter},
		}
		for _, leaf := range st.Leaves {
			out = append(out, observability.CertificateMetadata{Name: leaf.Name, NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter})
		}
		return out, nil
	}, 30*24*time.Hour)
	storeProbe := healthProbe{name: "store", check: func(context.Context) observability.ComponentStatus {
		if s == nil || s.deps.Store == nil {
			return observability.ComponentStatus{Status: observability.StatusUnavailable, Message: "store indisponible"}
		}
		return observability.ComponentStatus{Status: observability.StatusOK}
	}}
	sharedProbe := healthProbe{name: "sharedServices", check: func(ctx context.Context) observability.ComponentStatus {
		if s == nil || s.deps.Store == nil {
			return observability.ComponentStatus{Status: observability.StatusUnavailable, Message: "registre partagé indisponible"}
		}
		accounts, err := s.deps.Store.ListSharedServiceAccounts(ctx, tenantUID, "")
		if err != nil {
			return observability.ComponentStatus{Status: observability.StatusDegraded, Message: "registre des comptes partagés indisponible"}
		}
		return observability.ComponentStatus{Status: observability.StatusOK, Message: "comptes partagés actifs: " + itoa(int64(len(accounts)))}
	}}
	probes := []observability.Probe{pkiProbe, storeProbe, sharedProbe}
	if edgeProbe, ok := s.edgeHealthProbe(ctx); ok {
		probes = append(probes, edgeProbe)
	}
	return observability.NewAggregator(observability.Options{Timeout: 2 * time.Second}, probes...)
}

// ObservabilityMetricsHandler returns the authenticated Prometheus text
// metrics handler. Mount it on GET /metrics or call RegisterObservabilityRoutes.
func (s *Server) ObservabilityMetricsHandler() http.Handler {
	return s.auth(s.handleObservabilityMetrics)
}

// HealthDetailsHandler returns the authenticated health details handler with
// component filtering and bounded history. Mount it on
// GET /api/v1/health/details or call RegisterObservabilityRoutes.
func (s *Server) HealthDetailsHandler() http.Handler {
	return s.auth(s.handleHealthDetails)
}

// RegisterObservabilityRoutes mounts /metrics, /api/v1/health/details and
// /api/v1/health/history on the server mux. It is idempotent and ready to call
// from server.New.
func (s *Server) RegisterObservabilityRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	state := s.observabilityState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.routesRegistered {
		return
	}
	s.mux.Handle("GET /metrics", s.ObservabilityMetricsHandler())
	s.mux.Handle("GET /api/v1/health/details", s.HealthDetailsHandler())
	s.mux.Handle("GET /api/v1/health/history", s.HealthDetailsHandler())
	state.routesRegistered = true
}

func (s *Server) handleObservabilityMetrics(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthenticated", "authentification requise", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	report := s.observabilityHealthAggregator(r.Context(), p.TenantUID).Check(r.Context())
	payload := s.observabilityExporter().Render(report)
	if s.allowed(p, rbac.ActionSettingsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) && directLoopbackRequest(r) {
		payload += s.edgeMetricsText(r.Context())
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, payload)
}

type healthDetailsResponse struct {
	observability.HealthReport
	Component    string                       `json:"component,omitempty"`
	History      []observability.HealthReport `json:"history"`
	HistoryLimit int                          `json:"historyLimit"`
}

func (s *Server) handleHealthDetails(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthenticated", "authentification requise", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}

	component := strings.TrimSpace(r.URL.Query().Get("component"))
	report := s.observabilityHealthAggregator(r.Context(), p.TenantUID).Check(r.Context())
	history := s.observabilityHistory()
	history.Add(report)

	includeHistory, limit := healthHistoryQuery(r)
	snapshots := []observability.HealthReport{}
	if includeHistory {
		snapshots = history.SnapshotsForComponent(component)
		if limit > 0 && len(snapshots) > limit {
			snapshots = snapshots[len(snapshots)-limit:]
		}
	}
	if snapshots == nil {
		snapshots = []observability.HealthReport{}
	}

	writeJSON(w, http.StatusOK, healthDetailsResponse{
		HealthReport: observability.FilterReportComponent(report, component),
		Component:    component,
		History:      snapshots,
		HistoryLimit: history.Limit(),
	})
}

func healthHistoryQuery(r *http.Request) (include bool, limit int) {
	query := r.URL.Query()
	rawHistory := strings.ToLower(strings.TrimSpace(query.Get("history")))
	switch rawHistory {
	case "false", "no", "off":
		return false, 0
	}

	parseLimit := func(raw string) (int, bool) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return 0, true
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return 0, true
		}
		if n <= 0 {
			return 0, false
		}
		if n > observability.DefaultHistoryLimit {
			n = observability.DefaultHistoryLimit
		}
		return n, true
	}

	if parsedLimit, ok := parseLimit(query.Get("limit")); !ok {
		return false, 0
	} else {
		limit = parsedLimit
	}
	if raw := strings.TrimSpace(query.Get("historyLimit")); raw != "" && limit == 0 {
		if parsed, ok := parseLimit(raw); ok {
			limit = parsed
		}
	}
	if rawHistory != "" && rawHistory != "true" && rawHistory != "yes" && rawHistory != "on" {
		parsed, ok := parseLimit(rawHistory)
		if !ok {
			return false, 0
		}
		if parsed > 0 && (limit == 0 || parsed < limit) {
			limit = parsed
		}
	}
	return true, limit
}
