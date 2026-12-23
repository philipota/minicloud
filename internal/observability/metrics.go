package observability

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// DefaultHistoryLimit is the default number of health snapshots kept in the
// bounded in-memory history.
const DefaultHistoryLimit = 50

// CounterSample is one labeled monotonic counter exposed in the Prometheus
// text exposition format. Labels must contain fixed, non-secret metadata such
// as operation and outcome names; values are rendered after secret redaction.
type CounterSample struct {
	Operation string `json:"operation"`
	Outcome   string `json:"outcome,omitempty"`
	Value     uint64 `json:"value"`
}

// KeyVaultCounterSource injects Key Vault request counters.
type KeyVaultCounterSource interface {
	KeyVaultCounters() []CounterSample
}

// BlobCounterSource injects Blob storage request counters.
type BlobCounterSource interface {
	BlobCounters() []CounterSample
}

// GatewayCounterSource injects SQL/cache/network gateway counters.
type GatewayCounterSource interface {
	GatewayCounters() []CounterSample
}

// CredentialsCounterSource injects database credential lease counters.
type CredentialsCounterSource interface {
	CredentialsCounters() []CounterSample
}

// SharedServicesCounterSource injects shared-services counters (Chat, Drive,
// Meet, VPN).
type SharedServicesCounterSource interface {
	SharedServicesCounters() []CounterSample
}

// MetricSources groups the optional injectable counter sources rendered by an
// Exporter. A nil source emits only the metric family metadata.
type MetricSources struct {
	KeyVault       KeyVaultCounterSource
	Blob           BlobCounterSource
	Gateway        GatewayCounterSource
	Credentials    CredentialsCounterSource
	SharedServices SharedServicesCounterSource
}

// Exporter renders health reports and injected counters as Prometheus text
// exposition format (version 0.0.4). It never renders health messages, request
// payloads or raw errors; labels pass through RedactSecrets.
type Exporter struct {
	mu      sync.RWMutex
	sources MetricSources
	secrets []string
	now     func() time.Time
}

// NewExporter creates a Prometheus text exporter with optional redaction
// secrets and clock taken from opts.
func NewExporter(opts Options, sources MetricSources) *Exporter {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Exporter{
		sources: sources,
		secrets: append([]string(nil), opts.Secrets...),
		now:     now,
	}
}

// SetSources replaces the injected counter sources.
func (e *Exporter) SetSources(sources MetricSources) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.sources = sources
	e.mu.Unlock()
}

// Render formats a health report and the injected counters as valid
// Prometheus text exposition. The output is deterministic and never contains
// component messages or secret values.
func (e *Exporter) Render(report HealthReport) string {
	if e == nil {
		e = &Exporter{now: time.Now}
	}
	e.mu.RLock()
	sources := e.sources
	secrets := append([]string(nil), e.secrets...)
	now := e.now
	e.mu.RUnlock()
	if now == nil {
		now = time.Now
	}

	var b strings.Builder
	writeHealthMetrics(&b, report, secrets, now())
	writeCounterMetrics(&b, sources, secrets)
	return b.String()
}

func writeHealthMetrics(b *strings.Builder, report HealthReport, secrets []string, now time.Time) {
	overall := normalizeStatus(report.Status)
	b.WriteString("# HELP minicloud_health_status Overall health status (1 for the active status).\n")
	b.WriteString("# TYPE minicloud_health_status gauge\n")
	for _, status := range []Status{StatusOK, StatusDegraded, StatusUnavailable} {
		fmt.Fprintf(b, "minicloud_health_status{status=\"%s\"} %d\n", status, boolInt(status == overall))
	}

	components := uniqueComponents(report.Components, secrets)

	b.WriteString("# HELP minicloud_health_component_status Health status per component (1 for the active status).\n")
	b.WriteString("# TYPE minicloud_health_component_status gauge\n")
	for _, component := range components {
		label := prometheusLabelValue(component.Name, secrets)
		status := normalizeStatus(component.Status)
		for _, candidate := range []Status{StatusOK, StatusDegraded, StatusUnavailable} {
			fmt.Fprintf(b, "minicloud_health_component_status{component=\"%s\",status=\"%s\"} %d\n",
				label, candidate, boolInt(status == candidate))
		}
	}

	b.WriteString("# HELP minicloud_health_component_latency_milliseconds Last probe latency per component in milliseconds.\n")
	b.WriteString("# TYPE minicloud_health_component_latency_milliseconds gauge\n")
	for _, component := range components {
		label := prometheusLabelValue(component.Name, secrets)
		latency := component.LatencyMS
		if latency < 0 {
			latency = 0
		}
		fmt.Fprintf(b, "minicloud_health_component_latency_milliseconds{component=\"%s\"} %d\n", label, latency)
	}

	timestamp := report.Timestamp
	if timestamp.IsZero() {
		timestamp = now
	}
	b.WriteString("# HELP minicloud_health_timestamp_seconds Unix timestamp of the health report.\n")
	b.WriteString("# TYPE minicloud_health_timestamp_seconds gauge\n")
	fmt.Fprintf(b, "minicloud_health_timestamp_seconds %s\n", prometheusTimestamp(timestamp))
}

func writeCounterMetrics(b *strings.Builder, sources MetricSources, secrets []string) {
	families := []struct {
		metric  string
		help    string
		collect func() []CounterSample
	}{
		{
			metric: "minicloud_keyvault_requests_total",
			help:   "Total Key Vault data-plane requests by operation and outcome.",
			collect: func() []CounterSample {
				if sources.KeyVault == nil {
					return nil
				}
				return callCounterSource(sources.KeyVault.KeyVaultCounters)
			},
		},
		{
			metric: "minicloud_blob_requests_total",
			help:   "Total Blob storage requests by operation and outcome.",
			collect: func() []CounterSample {
				if sources.Blob == nil {
					return nil
				}
				return callCounterSource(sources.Blob.BlobCounters)
			},
		},
		{
			metric: "minicloud_gateway_requests_total",
			help:   "Total SQL/cache gateway requests by operation and outcome.",
			collect: func() []CounterSample {
				if sources.Gateway == nil {
					return nil
				}
				return callCounterSource(sources.Gateway.GatewayCounters)
			},
		},
		{
			metric: "minicloud_credentials_requests_total",
			help:   "Total database credential requests by operation and outcome.",
			collect: func() []CounterSample {
				if sources.Credentials == nil {
					return nil
				}
				return callCounterSource(sources.Credentials.CredentialsCounters)
			},
		},
		{
			metric: "minicloud_shared_services_requests_total",
			help:   "Total shared-service requests by operation and outcome.",
			collect: func() []CounterSample {
				if sources.SharedServices == nil {
					return nil
				}
				return callCounterSource(sources.SharedServices.SharedServicesCounters)
			},
		},
	}

	for _, family := range families {
		b.WriteString("# HELP " + family.metric + " " + family.help + "\n")
		b.WriteString("# TYPE " + family.metric + " counter\n")
		samples := family.collect()
		if len(samples) == 0 {
			continue
		}
		type key struct {
			operation string
			outcome   string
		}
		values := make(map[key]uint64, len(samples))
		for _, sample := range samples {
			operation := prometheusLabelValue(sample.Operation, secrets)
			if operation == "" {
				operation = "unknown"
			}
			outcome := prometheusLabelValue(sample.Outcome, secrets)
			if outcome == "" {
				outcome = "unknown"
			}
			values[key{operation: operation, outcome: outcome}] += sample.Value
		}
		keys := make([]key, 0, len(values))
		for k := range values {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].operation != keys[j].operation {
				return keys[i].operation < keys[j].operation
			}
			return keys[i].outcome < keys[j].outcome
		})
		for _, k := range keys {
			fmt.Fprintf(b, "%s{operation=\"%s\",outcome=\"%s\"} %d\n",
				family.metric, k.operation, k.outcome, values[k])
		}
	}
}

func callCounterSource(collect func() []CounterSample) (samples []CounterSample) {
	defer func() {
		if recover() != nil {
			samples = nil
		}
	}()
	return collect()
}

func normalizeStatus(status Status) Status {
	switch status {
	case StatusOK, StatusDegraded, StatusUnavailable:
		return status
	default:
		return StatusUnavailable
	}
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func uniqueComponents(components []ComponentHealth, secrets []string) []ComponentHealth {
	if len(components) == 0 {
		return nil
	}
	order := make([]string, 0, len(components))
	byName := make(map[string]ComponentHealth, len(components))
	for _, component := range components {
		name := RedactSecrets(strings.TrimSpace(component.Name), secrets...)
		if name == "" {
			name = "component"
		}
		component.Name = name
		existing, ok := byName[name]
		if !ok {
			order = append(order, name)
			byName[name] = component
			continue
		}
		// Duplicate component names are merged to keep Prometheus series unique:
		// keep the worst status and the highest observed latency.
		existing.Status = worseStatus(existing.Status, component.Status)
		if component.LatencyMS > existing.LatencyMS {
			existing.LatencyMS = component.LatencyMS
		}
		byName[name] = existing
	}
	out := make([]ComponentHealth, 0, len(order))
	for _, name := range order {
		out = append(out, byName[name])
	}
	return out
}

func worseStatus(a, b Status) Status {
	rank := func(status Status) int {
		switch normalizeStatus(status) {
		case StatusOK:
			return 0
		case StatusDegraded:
			return 1
		default:
			return 2
		}
	}
	if rank(b) > rank(a) {
		return normalizeStatus(b)
	}
	return normalizeStatus(a)
}

func prometheusLabelValue(raw string, secrets []string) string {
	value := RedactSecrets(strings.TrimSpace(raw), secrets...)
	const maxLabelBytes = 256
	if len(value) > maxLabelBytes {
		value = value[:maxLabelBytes]
		for !utf8.ValidString(value) && len(value) > 0 {
			value = value[:len(value)-1]
		}
	}
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				b.WriteByte(' ')
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

func prometheusTimestamp(timestamp time.Time) string {
	timestamp = timestamp.UTC()
	if timestamp.Nanosecond() == 0 {
		return strconv.FormatInt(timestamp.Unix(), 10)
	}
	value := float64(timestamp.Unix()) + float64(timestamp.Nanosecond())/float64(time.Second)
	return strconv.FormatFloat(value, 'f', 3, 64)
}

// FilterReportComponent returns a copy of report restricted to the matching
// component (case-insensitive). An empty component returns the report copy
// unchanged. When no component matches, the filtered status is unavailable.
func FilterReportComponent(report HealthReport, component string) HealthReport {
	out := cloneHealthReport(report)
	component = strings.TrimSpace(component)
	if component == "" {
		return out
	}
	filtered := make([]ComponentHealth, 0, 1)
	for _, candidate := range report.Components {
		if strings.EqualFold(strings.TrimSpace(candidate.Name), component) {
			filtered = append(filtered, candidate)
		}
	}
	out.Components = filtered
	out.Status = aggregateStatus(filtered)
	return out
}

// ReportHistory is a bounded, concurrency-safe in-memory history of health
// snapshots. The zero value uses DefaultHistoryLimit.
type ReportHistory struct {
	mu      sync.Mutex
	limit   int
	reports []HealthReport
}

// NewReportHistory creates a bounded history. Non-positive limits default to
// DefaultHistoryLimit.
func NewReportHistory(limit int) *ReportHistory {
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	return &ReportHistory{limit: limit}
}

// Add appends a defensive copy of report and trims the oldest snapshots when
// the configured bound is exceeded.
func (h *ReportHistory) Add(report HealthReport) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.limit <= 0 {
		h.limit = DefaultHistoryLimit
	}
	h.reports = append(h.reports, cloneHealthReport(report))
	if overflow := len(h.reports) - h.limit; overflow > 0 {
		copy(h.reports, h.reports[overflow:])
		h.reports = h.reports[:h.limit]
	}
}

// Snapshots returns a chronological copy (oldest first) of the retained
// snapshots.
func (h *ReportHistory) Snapshots() []HealthReport {
	if h == nil {
		return []HealthReport{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]HealthReport, len(h.reports))
	for i, report := range h.reports {
		out[i] = cloneHealthReport(report)
	}
	return out
}

// SnapshotsForComponent returns retained snapshots filtered to component.
func (h *ReportHistory) SnapshotsForComponent(component string) []HealthReport {
	snapshots := h.Snapshots()
	if strings.TrimSpace(component) == "" {
		return snapshots
	}
	for i, snapshot := range snapshots {
		snapshots[i] = FilterReportComponent(snapshot, component)
	}
	return snapshots
}

// Len returns the number of retained snapshots.
func (h *ReportHistory) Len() int {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.reports)
}

// Limit returns the configured maximum number of snapshots.
func (h *ReportHistory) Limit() int {
	if h == nil {
		return DefaultHistoryLimit
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.limit <= 0 {
		return DefaultHistoryLimit
	}
	return h.limit
}

func cloneHealthReport(report HealthReport) HealthReport {
	out := report
	if report.Components != nil {
		out.Components = append([]ComponentHealth(nil), report.Components...)
	}
	return out
}
