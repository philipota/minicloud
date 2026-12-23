package observability

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fakeKeyVaultCounterSource struct{ samples []CounterSample }

func (f fakeKeyVaultCounterSource) KeyVaultCounters() []CounterSample { return f.samples }

type fakeBlobCounterSource struct{ samples []CounterSample }

func (f fakeBlobCounterSource) BlobCounters() []CounterSample { return f.samples }

type fakeGatewayCounterSource struct{ samples []CounterSample }

func (f fakeGatewayCounterSource) GatewayCounters() []CounterSample { return f.samples }

type fakeCredentialsCounterSource struct{ samples []CounterSample }

func (f fakeCredentialsCounterSource) CredentialsCounters() []CounterSample { return f.samples }

type fakeSharedServicesCounterSource struct{ samples []CounterSample }

func (f fakeSharedServicesCounterSource) SharedServicesCounters() []CounterSample {
	return f.samples
}

type panicCounterSource struct{}

func (panicCounterSource) KeyVaultCounters() []CounterSample { panic("secret" + "=" + "panic-secret") }

func TestMetricsExporterPrometheusTextAndNoSecrets(t *testing.T) {
	const explicitSecret = "explicit-metric-secret"
	timestamp := time.Date(2026, 12, 23, 10, 30, 0, 0, time.UTC)
	report := HealthReport{
		Status:    StatusDegraded,
		Timestamp: timestamp,
		Components: []ComponentHealth{
			{
				Name:      "pki",
				Status:    StatusOK,
				LatencyMS: 12,
				Message:   "certificat valide password" + "=" + explicitSecret,
			},
			{
				Name:      "store",
				Status:    StatusDegraded,
				LatencyMS: 34,
				Message:   "token" + "=" + "store-secret-value contenu interne",
			},
		},
	}
	exporter := NewExporter(Options{Secrets: []string{explicitSecret}}, MetricSources{
		KeyVault: fakeKeyVaultCounterSource{samples: []CounterSample{
			{Operation: "secret_get", Outcome: "success", Value: 4},
			{Operation: "password" + "=" + "kv-label-secret", Outcome: "token" + "=" + "kv-outcome-secret", Value: 1},
		}},
		Blob:           fakeBlobCounterSource{samples: []CounterSample{{Operation: "blob_put", Outcome: "success", Value: 7}}},
		Gateway:        fakeGatewayCounterSource{samples: []CounterSample{{Operation: "sql_connect", Outcome: "denied", Value: 2}}},
		Credentials:    fakeCredentialsCounterSource{samples: []CounterSample{{Operation: "lease_issue", Outcome: "success", Value: 5}}},
		SharedServices: fakeSharedServicesCounterSource{samples: []CounterSample{{Operation: "meet_create", Outcome: "success", Value: 3}}},
	})

	body := exporter.Render(report)
	validatePrometheusText(t, body)

	for _, want := range []string{
		`minicloud_health_status{status="degraded"} 1`,
		`minicloud_health_status{status="ok"} 0`,
		`minicloud_health_status{status="unavailable"} 0`,
		`minicloud_health_component_status{component="pki",status="ok"} 1`,
		`minicloud_health_component_status{component="store",status="degraded"} 1`,
		`minicloud_health_component_latency_milliseconds{component="pki"} 12`,
		`minicloud_health_component_latency_milliseconds{component="store"} 34`,
		`minicloud_health_timestamp_seconds 1798021800`,
		`minicloud_keyvault_requests_total{operation="secret_get",outcome="success"} 4`,
		`minicloud_blob_requests_total{operation="blob_put",outcome="success"} 7`,
		`minicloud_gateway_requests_total{operation="sql_connect",outcome="denied"} 2`,
		`minicloud_credentials_requests_total{operation="lease_issue",outcome="success"} 5`,
		`minicloud_shared_services_requests_total{operation="meet_create",outcome="success"} 3`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %q:\n%s", want, body)
		}
	}

	for _, leaked := range []string{
		explicitSecret,
		"store-secret-value",
		"kv-label-secret",
		"kv-outcome-secret",
		"contenu interne",
		"certificat valide",
	} {
		if strings.Contains(body, leaked) {
			t.Fatalf("secret or health message %q leaked in metrics:\n%s", leaked, body)
		}
	}
	if !strings.Contains(body, `operation="password=[REDACTED]"`) {
		t.Fatalf("redaction marker missing from sanitized operation label:\n%s", body)
	}
	if !strings.Contains(body, "# HELP minicloud_health_status ") || !strings.Contains(body, "# TYPE minicloud_keyvault_requests_total counter") {
		t.Fatalf("Prometheus metadata missing:\n%s", body)
	}
}

func TestMetricsExporterEscapingDuplicatesNilAndPanic(t *testing.T) {
	exporter := NewExporter(Options{}, MetricSources{
		KeyVault: fakeKeyVaultCounterSource{samples: []CounterSample{
			{Operation: "op\"quoted\\slash\nline", Outcome: "ok\ttab", Value: 2},
			{Operation: "op\"quoted\\slash\nline", Outcome: "ok\ttab", Value: 3},
			{Operation: "", Outcome: "", Value: 1},
		}},
	})
	body := exporter.Render(HealthReport{
		Status: Status("unexpected"),
		Components: []ComponentHealth{
			{Name: "comp\"x\\y", Status: Status("bad"), LatencyMS: -5},
			{Name: "comp\"x\\y", Status: StatusUnavailable, LatencyMS: 8},
			{Name: "", Status: StatusOK, LatencyMS: 1},
		},
	})
	validatePrometheusText(t, body)

	if !strings.Contains(body, `minicloud_keyvault_requests_total{operation="op\"quoted\\slash\nline",outcome="ok\ttab"} 5`) {
		t.Fatalf("escaped/aggregated counter missing:\n%s", body)
	}
	if !strings.Contains(body, `minicloud_keyvault_requests_total{operation="unknown",outcome="unknown"} 1`) {
		t.Fatalf("default labels missing:\n%s", body)
	}
	if !strings.Contains(body, `minicloud_health_status{status="unavailable"} 1`) {
		t.Fatalf("unknown report status not normalized:\n%s", body)
	}
	if !strings.Contains(body, `minicloud_health_component_latency_milliseconds{component="comp\"x\\y"} 8`) {
		t.Fatalf("merged duplicate component missing:\n%s", body)
	}

	panicExporter := NewExporter(Options{}, MetricSources{KeyVault: panicCounterSource{}})
	panicBody := panicExporter.Render(HealthReport{Status: StatusOK})
	validatePrometheusText(t, panicBody)
	if strings.Contains(panicBody, "panic-secret") {
		t.Fatalf("panic payload leaked:\n%s", panicBody)
	}
	if !strings.Contains(panicBody, "# TYPE minicloud_keyvault_requests_total counter") {
		t.Fatalf("metric family metadata missing when source panics:\n%s", panicBody)
	}
}

func TestHealthReportFilterAndHistoryBounded(t *testing.T) {
	report := HealthReport{
		Status:    StatusUnavailable,
		Timestamp: time.Unix(10, 0).UTC(),
		Components: []ComponentHealth{
			{Name: "pki", Status: StatusOK, LatencyMS: 1, Message: "ok"},
			{Name: "store", Status: StatusUnavailable, LatencyMS: 2, Message: "down"},
		},
	}
	filtered := FilterReportComponent(report, "PKI")
	if filtered.Status != StatusOK || len(filtered.Components) != 1 || filtered.Components[0].Name != "pki" {
		t.Fatalf("filtered = %+v, want only pki ok", filtered)
	}
	if len(report.Components) != 2 {
		t.Fatalf("FilterReportComponent mutated input: %+v", report.Components)
	}
	unknown := FilterReportComponent(report, "missing")
	if unknown.Status != StatusUnavailable || len(unknown.Components) != 0 {
		t.Fatalf("unknown filtered = %+v, want unavailable empty", unknown)
	}
	if unchanged := FilterReportComponent(report, ""); unchanged.Status != report.Status || len(unchanged.Components) != 2 {
		t.Fatalf("unfiltered = %+v", unchanged)
	}

	history := NewReportHistory(3)
	for i := 1; i <= 5; i++ {
		history.Add(HealthReport{
			Status:    StatusOK,
			Timestamp: time.Unix(int64(i), 0).UTC(),
			Components: []ComponentHealth{
				{Name: "pki", Status: StatusOK},
			},
		})
	}
	if history.Limit() != 3 || history.Len() != 3 {
		t.Fatalf("history limit=%d len=%d, want 3/3", history.Limit(), history.Len())
	}
	snapshots := history.Snapshots()
	if len(snapshots) != 3 || snapshots[0].Timestamp.Unix() != 3 || snapshots[2].Timestamp.Unix() != 5 {
		t.Fatalf("history snapshots = %+v, want timestamps 3..5", snapshots)
	}
	snapshots[0].Components[0].Name = "mutated"
	if history.Snapshots()[0].Components[0].Name != "pki" {
		t.Fatal("history did not return defensive copies")
	}
	for _, snapshot := range history.SnapshotsForComponent("store") {
		if snapshot.Status != StatusUnavailable || len(snapshot.Components) != 0 {
			t.Fatalf("filtered history snapshot = %+v", snapshot)
		}
	}

	defaultHistory := NewReportHistory(0)
	if defaultHistory.Limit() != DefaultHistoryLimit {
		t.Fatalf("default limit = %d, want %d", defaultHistory.Limit(), DefaultHistoryLimit)
	}
	for i := 0; i < DefaultHistoryLimit+7; i++ {
		defaultHistory.Add(HealthReport{Status: StatusOK, Timestamp: time.Unix(int64(i), 0).UTC()})
	}
	if defaultHistory.Len() != DefaultHistoryLimit {
		t.Fatalf("bounded history len = %d, want %d", defaultHistory.Len(), DefaultHistoryLimit)
	}
	if got := defaultHistory.Snapshots()[0].Timestamp.Unix(); got != 7 {
		t.Fatalf("oldest retained timestamp = %d, want 7", got)
	}
}

var prometheusSampleRE = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{[a-zA-Z_][a-zA-Z0-9_]*="(?:[^"\\]|\\.)*"(?:,[a-zA-Z_][a-zA-Z0-9_]*="(?:[^"\\]|\\.)*")*\})? (\S+)$`)

func validatePrometheusText(t *testing.T, body string) {
	t.Helper()
	if body == "" || !strings.HasSuffix(body, "\n") {
		t.Fatalf("Prometheus body must be non-empty and end with newline: %q", body)
	}
	types := map[string]string{}
	helps := map[string]bool{}
	series := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if strings.HasPrefix(line, "# HELP ") {
			parts := strings.SplitN(strings.TrimPrefix(line, "# HELP "), " ", 2)
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				t.Fatalf("invalid HELP line: %q", line)
			}
			helps[parts[0]] = true
			continue
		}
		if strings.HasPrefix(line, "# TYPE ") {
			parts := strings.Fields(strings.TrimPrefix(line, "# TYPE "))
			if len(parts) != 2 || (parts[1] != "gauge" && parts[1] != "counter") {
				t.Fatalf("invalid TYPE line: %q", line)
			}
			types[parts[0]] = parts[1]
			continue
		}
		if strings.HasPrefix(line, "#") {
			t.Fatalf("unexpected comment line: %q", line)
		}
		matches := prometheusSampleRE.FindStringSubmatch(line)
		if matches == nil {
			t.Fatalf("invalid Prometheus sample line: %q", line)
		}
		metric, labels, value := matches[1], matches[2], matches[3]
		if types[metric] == "" || !helps[metric] {
			t.Fatalf("sample %q has no HELP/TYPE metadata", line)
		}
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			t.Fatalf("sample %q has invalid value: %v", line, err)
		}
		key := metric + labels
		if series[key] {
			t.Fatalf("duplicate Prometheus series %q", key)
		}
		series[key] = true
	}
	for metric := range types {
		if !helps[metric] {
			t.Fatalf("metric %q has TYPE without HELP", metric)
		}
	}
}
