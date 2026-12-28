package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestHealthAggregatesEdgeStatusWhenConfigured(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	// Without edge status the legacy component set is unchanged.
	st, body, _ := e.do("GET", "/api/v1/health", e.ownerToken, nil, nil)
	if st != 200 || strings.Contains(mustJSON(body), `"name":"edge"`) {
		t.Fatalf("unexpected edge component before configuration: %d %v", st, body)
	}
	if err := e.st.SaveSetting(ctx, domain.Setting{
		Section: "edge/status", UpdatedBy: "edge",
		Value: json.RawMessage(`{"provider":"corvus","available":true,"version":"1.12.2","bans":3,"runtime":{"running":true}}`),
	}); err != nil {
		t.Fatal(err)
	}
	st, body, _ = e.do("GET", "/api/v1/health", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("health=%d %v", st, body)
	}
	raw := mustJSON(body)
	if !strings.Contains(raw, `"name":"edge"`) || !strings.Contains(raw, "corvus") || !strings.Contains(raw, "1.12.2") {
		t.Fatalf("edge health missing: %s", raw)
	}
	if err := e.st.SaveSetting(ctx, domain.Setting{
		Section: "edge/status", UpdatedBy: "edge",
		Value: json.RawMessage(`{"provider":"corvus","available":false,"error":"gateway down","runtime":{"running":false}}`),
	}); err != nil {
		t.Fatal(err)
	}
	st, body, _ = e.do("GET", "/api/v1/health", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("health degraded=%d %v", st, body)
	}
	if got := body["status"]; got != "unavailable" && got != "degraded" {
		t.Fatalf("overall health status=%v want degraded/unavailable: %s", got, mustJSON(body))
	}
	for _, tc := range []struct {
		name, value string
	}{
		{"setup required", `{"provider":"corvus","available":true,"setupRequired":true,"runtime":{"running":true}}`},
		{"failed sync", `{"provider":"corvus","available":true,"version":"1.12.2","syncStatus":"Failed","syncError":"config_rejected","runtime":{"running":true}}`},
	} {
		if err := e.st.SaveSetting(ctx, domain.Setting{Section: "edge/status", UpdatedBy: "edge", Value: json.RawMessage(tc.value)}); err != nil {
			t.Fatal(err)
		}
		st, body, _ := e.do("GET", "/api/v1/health", e.ownerToken, nil, nil)
		if st != 200 {
			t.Fatalf("%s: health=%d %v", tc.name, st, body)
		}
		if got := body["status"]; got != "degraded" && got != "unavailable" {
			t.Fatalf("%s: health status=%v want degraded/unavailable: %s", tc.name, got, mustJSON(body))
		}
	}
}

func TestServerPropagatesRequestIDToResponseAndAudit(t *testing.T) {
	e := newEnv(t)
	const rid = "0123456789abcdef0123456789abcdef"
	st, body, header := e.do("POST", "/api/v1/tenants/acme/subscriptions/default/projects", e.ownerToken, map[string]any{"name": "edgecorr"}, map[string]string{"X-Request-ID": rid})
	if st != 201 || body["name"] != "edgecorr" {
		t.Fatalf("create project=%d %v", st, body)
	}
	if header.Get("X-Request-ID") != rid {
		t.Fatalf("response request id=%q want %q", header.Get("X-Request-ID"), rid)
	}
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		if ev.Action == "projects.create" {
			found = true
			if ev.RequestID != rid {
				t.Fatalf("audit event RequestID=%q want %q", ev.RequestID, rid)
			}
			if got, _ := ev.Details["requestId"].(string); got != rid {
				t.Fatalf("audit requestId=%q want %q details=%v", got, rid, ev.Details)
			}
		}
	}
	if !found {
		t.Fatalf("projects.create audit event missing: %+v", events)
	}
}

func TestServerErrorBodyIncludesRequestID(t *testing.T) {
	e := newEnv(t)
	const rid = "fedcba9876543210fedcba9876543210"
	st, body, header := e.do("GET", "/api/v1/health", "", nil, map[string]string{"X-Request-ID": rid})
	if st != 401 {
		t.Fatalf("unauthenticated status=%d", st)
	}
	if header.Get("X-Request-ID") != rid {
		t.Fatalf("response request id=%q", header.Get("X-Request-ID"))
	}
	errObj, _ := body["error"].(map[string]any)
	if errObj["requestId"] != rid {
		t.Fatalf("error body requestId=%v want %q: %v", errObj["requestId"], rid, body)
	}
}

func TestMetricsExposeEdgeStatusGauges(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if err := e.st.SaveSetting(ctx, domain.Setting{
		Section: "edge/status", UpdatedBy: "edge",
		Value: json.RawMessage(`{"provider":"corvus","available":true,"version":"1.12.2","gatewayUp":true,"redisUp":true,"bans":3,"upstreamErrors":2,"certificates":5,"certificateErrors":1,"syncStatus":"Succeeded","runtime":{"running":true}}`),
	}); err != nil {
		t.Fatal(err)
	}
	status, raw, _ := observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/metrics", e.ownerToken)
	if status != http.StatusOK {
		t.Fatalf("/metrics status=%d", status)
	}
	for _, want := range []string{
		"minicloud_edge_available 1",
		"minicloud_edge_setup_required 0",
		"minicloud_edge_gateway_up 1",
		"minicloud_edge_redis_up 1",
		"minicloud_edge_bans 3",
		"minicloud_edge_upstream_errors 2",
		"minicloud_edge_certificates 5",
		"minicloud_edge_certificate_errors 1",
		"minicloud_edge_sync_failed 0",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("/metrics missing %q:\n%s", want, raw)
		}
	}
	if strings.Contains(raw, "cvs_") || strings.Contains(raw, "PRIVATE KEY") {
		t.Fatalf("/metrics leaked secret material:\n%s", raw)
	}
	// Reader role without settings/manage must not see platform-wide edge gauges.
	status, readerRaw, _ := observabilityRawRequest(t, http.MethodGet, e.ts.URL+"/metrics", e.readerToken)
	if status != http.StatusOK || strings.Contains(readerRaw, "minicloud_edge_available") {
		t.Fatalf("reader /metrics exposed global edge gauges: status=%d body=%s", status, readerRaw)
	}
	// A tenant principal forwarded through Corvus/ingress must not receive the
	// platform-wide gauges even when it owns the tenant.
	proxyReq, err := http.NewRequest(http.MethodGet, e.ts.URL+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	proxyReq.Header.Set("Authorization", "Bearer "+e.ownerToken)
	proxyReq.Header.Set("X-Forwarded-For", "203.0.113.10")
	proxyRes, err := http.DefaultClient.Do(proxyReq)
	if err != nil {
		t.Fatal(err)
	}
	proxiedBytes, _ := io.ReadAll(proxyRes.Body)
	_ = proxyRes.Body.Close()
	if proxyRes.StatusCode != http.StatusOK || strings.Contains(string(proxiedBytes), "minicloud_edge_available") {
		t.Fatalf("proxied /metrics exposed global edge gauges: status=%d body=%s", proxyRes.StatusCode, proxiedBytes)
	}
}
