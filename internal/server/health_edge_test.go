package server

import (
	"context"
	"encoding/json"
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
