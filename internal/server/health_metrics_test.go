package server

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/observability"
)

type serverFakeKeyVaultMetrics struct {
	samples []observability.CounterSample
}

func (f serverFakeKeyVaultMetrics) KeyVaultCounters() []observability.CounterSample {
	return f.samples
}

type serverFakeBlobMetrics struct {
	samples []observability.CounterSample
}

func (f serverFakeBlobMetrics) BlobCounters() []observability.CounterSample {
	return f.samples
}

type serverFakeGatewayMetrics struct {
	samples []observability.CounterSample
}

func (f serverFakeGatewayMetrics) GatewayCounters() []observability.CounterSample {
	return f.samples
}

type serverFakeCredentialsMetrics struct {
	samples []observability.CounterSample
}

func (f serverFakeCredentialsMetrics) CredentialsCounters() []observability.CounterSample {
	return f.samples
}

type serverFakeSharedMetrics struct {
	samples []observability.CounterSample
}

func (f serverFakeSharedMetrics) SharedServicesCounters() []observability.CounterSample {
	return f.samples
}

func observabilityRawRequest(t *testing.T, method, url, token string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(raw), res.Header
}

func decodeObservabilityJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("decode JSON %q: %v", raw, err)
	}
	return body
}

func TestObservabilityMetricsRoutePrometheusNoSecrets(t *testing.T) {
	e := newEnv(t)
	e.srv.SetObservabilityMetricSources(observability.MetricSources{
		KeyVault: serverFakeKeyVaultMetrics{samples: []observability.CounterSample{
			{Operation: "secret_get", Outcome: "success", Value: 9},
			{Operation: "token" + "=" + "keyvault-secret-label", Outcome: "password" + "=" + "keyvault-secret-outcome", Value: 1},
		}},
		Blob:           serverFakeBlobMetrics{samples: []observability.CounterSample{{Operation: "blob_put", Outcome: "success", Value: 4}}},
		Gateway:        serverFakeGatewayMetrics{samples: []observability.CounterSample{{Operation: "cache_connect", Outcome: "denied", Value: 2}}},
		Credentials:    serverFakeCredentialsMetrics{samples: []observability.CounterSample{{Operation: "lease_issue", Outcome: "success", Value: 3}}},
		SharedServices: serverFakeSharedMetrics{samples: []observability.CounterSample{{Operation: "vpn_peer_create", Outcome: "success", Value: 6}}},
	})
	// Registration is additive and idempotent.
	e.srv.RegisterObservabilityRoutes()
	e.srv.RegisterObservabilityRoutes()

	if status, _, _ := observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/metrics", ""); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /metrics status=%d, want 401", status)
	}

	status, raw, headers := observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/metrics", e.ownerToken)
	if status != http.StatusOK {
		t.Fatalf("/metrics status=%d body=%s", status, raw)
	}
	if ct := headers.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain; version=0.0.4") {
		t.Fatalf("/metrics content-type=%q, want Prometheus text 0.0.4", ct)
	}
	validateServerPrometheusText(t, raw)

	for _, want := range []string{
		"# HELP minicloud_health_status ",
		"# TYPE minicloud_health_status gauge",
		`minicloud_health_component_status{component="pki",status="ok"} 1`,
		`minicloud_health_component_latency_milliseconds{component="pki"}`,
		"minicloud_health_timestamp_seconds ",
		`minicloud_keyvault_requests_total{operation="secret_get",outcome="success"} 9`,
		`minicloud_blob_requests_total{operation="blob_put",outcome="success"} 4`,
		`minicloud_gateway_requests_total{operation="cache_connect",outcome="denied"} 2`,
		`minicloud_credentials_requests_total{operation="lease_issue",outcome="success"} 3`,
		`minicloud_shared_services_requests_total{operation="vpn_peer_create",outcome="success"} 6`,
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("/metrics missing %q:\n%s", want, raw)
		}
	}

	for _, forbidden := range []string{
		"keyvault-secret-label",
		"keyvault-secret-outcome",
		e.ownerToken,
		"-----BEGIN",
		"PRIVATE KEY",
	} {
		if forbidden != "" && strings.Contains(raw, forbidden) {
			t.Fatalf("/metrics leaked %q:\n%s", forbidden, raw)
		}
	}
	if !strings.Contains(raw, `operation="token=[REDACTED]"`) {
		t.Fatalf("/metrics did not redact injected secret labels:\n%s", raw)
	}

	// Reader role has settings/read and can scrape metrics too.
	if status, _, _ := observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/metrics", e.readerToken); status != http.StatusOK {
		t.Fatalf("reader /metrics status=%d, want 200", status)
	}
}

func TestHealthDetailsFilterHistoryAndNoSecrets(t *testing.T) {
	e := newEnv(t)
	e.srv.RegisterObservabilityRoutes()

	if status, _, _ := observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/api/v1/health/details", ""); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated health details status=%d, want 401", status)
	}

	status, raw, _ := observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/api/v1/health/details?component=pki", e.ownerToken)
	if status != http.StatusOK {
		t.Fatalf("health details status=%d body=%s", status, raw)
	}
	body := decodeObservabilityJSON(t, raw)
	if body["component"] != "pki" {
		t.Fatalf("component=%v, want pki", body["component"])
	}
	components, ok := body["components"].([]any)
	if !ok || len(components) != 1 {
		t.Fatalf("filtered components=%v, want one pki component", body["components"])
	}
	if component, _ := components[0].(map[string]any); component["name"] != "pki" {
		t.Fatalf("filtered component=%v, want pki", components[0])
	}
	history, ok := body["history"].([]any)
	if !ok || len(history) != 1 {
		t.Fatalf("initial history=%v, want one snapshot", body["history"])
	}
	if body["historyLimit"] != float64(observability.DefaultHistoryLimit) {
		t.Fatalf("historyLimit=%v, want %d", body["historyLimit"], observability.DefaultHistoryLimit)
	}
	for _, forbidden := range []string{"PRIVATE KEY", "-----BEGIN", e.ownerToken} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("health details leaked %q: %s", forbidden, raw)
		}
	}

	// Without component filter all three built-in probes are returned.
	status, raw, _ = observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/api/v1/health/details", e.ownerToken)
	if status != http.StatusOK {
		t.Fatalf("unfiltered health details status=%d body=%s", status, raw)
	}
	body = decodeObservabilityJSON(t, raw)
	components, _ = body["components"].([]any)
	if len(components) != 3 {
		t.Fatalf("unfiltered components=%d, want 3: %s", len(components), raw)
	}
	if _, exists := body["component"]; exists {
		t.Fatalf("unfiltered response unexpectedly has component field: %s", raw)
	}

	// Unknown component is a valid empty filtered report.
	status, raw, _ = observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/api/v1/health/details?component=unknown", e.ownerToken)
	if status != http.StatusOK {
		t.Fatalf("unknown component status=%d body=%s", status, raw)
	}
	body = decodeObservabilityJSON(t, raw)
	if components, _ := body["components"].([]any); len(components) != 0 {
		t.Fatalf("unknown component returned %v", body["components"])
	}
	if body["status"] != "unavailable" {
		t.Fatalf("unknown component status=%v, want unavailable", body["status"])
	}

	// Fill well beyond the bounded history limit and check old snapshots drop.
	for i := 0; i < observability.DefaultHistoryLimit+10; i++ {
		status, raw, _ = observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/api/v1/health/details?component=store&limit=5", e.ownerToken)
		if status != http.StatusOK {
			t.Fatalf("history call %d status=%d body=%s", i, status, raw)
		}
		body = decodeObservabilityJSON(t, raw)
		history, _ = body["history"].([]any)
		if len(history) > 5 {
			t.Fatalf("limited history=%d, want <=5", len(history))
		}
	}

	status, raw, _ = observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/api/v1/health/history?component=store&limit=100", e.ownerToken)
	if status != http.StatusOK {
		t.Fatalf("history route status=%d body=%s", status, raw)
	}
	body = decodeObservabilityJSON(t, raw)
	history, _ = body["history"].([]any)
	if len(history) != observability.DefaultHistoryLimit {
		t.Fatalf("bounded history=%d, want %d", len(history), observability.DefaultHistoryLimit)
	}
	for i, entry := range history {
		snapshot, _ := entry.(map[string]any)
		snapshotComponents, _ := snapshot["components"].([]any)
		if len(snapshotComponents) != 1 {
			t.Fatalf("history[%d] components=%v, want only store", i, snapshot["components"])
		}
		if component, _ := snapshotComponents[0].(map[string]any); component["name"] != "store" {
			t.Fatalf("history[%d] component=%v, want store", i, snapshotComponents[0])
		}
	}

	status, raw, _ = observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/api/v1/health/history?limit=3&history=false", e.ownerToken)
	if status != http.StatusOK {
		t.Fatalf("history=false status=%d body=%s", status, raw)
	}
	body = decodeObservabilityJSON(t, raw)
	if history, _ := body["history"].([]any); len(history) != 0 {
		t.Fatalf("history=false returned %d snapshots", len(history))
	}

	status, raw, _ = observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/api/v1/health/history?history=3", e.ownerToken)
	if status != http.StatusOK {
		t.Fatalf("history=3 status=%d body=%s", status, raw)
	}
	body = decodeObservabilityJSON(t, raw)
	if history, _ := body["history"].([]any); len(history) != 3 {
		t.Fatalf("history=3 returned %d snapshots, want 3", len(history))
	}
}

var serverPrometheusSampleRE = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{[a-zA-Z_][a-zA-Z0-9_]*="(?:[^"\\]|\\.)*"(?:,[a-zA-Z_][a-zA-Z0-9_]*="(?:[^"\\]|\\.)*")*\})? (\S+)$`)

func validateServerPrometheusText(t *testing.T, body string) {
	t.Helper()
	if body == "" || !strings.HasSuffix(body, "\n") {
		t.Fatalf("invalid Prometheus text body: %q", body)
	}
	types := map[string]string{}
	helps := map[string]bool{}
	series := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "# HELP "):
			parts := strings.SplitN(strings.TrimPrefix(line, "# HELP "), " ", 2)
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				t.Fatalf("invalid HELP line: %q", line)
			}
			helps[parts[0]] = true
		case strings.HasPrefix(line, "# TYPE "):
			parts := strings.Fields(strings.TrimPrefix(line, "# TYPE "))
			if len(parts) != 2 || (parts[1] != "gauge" && parts[1] != "counter") {
				t.Fatalf("invalid TYPE line: %q", line)
			}
			types[parts[0]] = parts[1]
		case strings.HasPrefix(line, "#"):
			t.Fatalf("unexpected Prometheus comment line: %q", line)
		default:
			matches := serverPrometheusSampleRE.FindStringSubmatch(line)
			if matches == nil {
				t.Fatalf("invalid Prometheus sample line: %q", line)
			}
			metric, labels, value := matches[1], matches[2], matches[3]
			if types[metric] == "" || !helps[metric] {
				t.Fatalf("sample %q missing HELP/TYPE metadata", line)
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
	}
	for metric := range types {
		if !helps[metric] {
			t.Fatalf("metric %q has TYPE without HELP", metric)
		}
	}
}
