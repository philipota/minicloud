package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type surfaceCLITestServer struct {
	ts       *httptest.Server
	mu       sync.Mutex
	requests []recordedRequest
}

func newSurfaceCLITestServer(t *testing.T) *surfaceCLITestServer {
	t.Helper()
	s := &surfaceCLITestServer{}
	s.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(raw)})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case p == "/api/v1/tenants/acme/shared-services/meet/meetings/mt-1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uid": "mt-1", "room": "mc-abc", "title": "Weekly", "lobby": true,
				"hasPassword": true, "joinUrl": "https://meet.acme.home.lab/mc-abc",
				"expiresAt": "2026-12-23T11:00:00Z",
			})
		case p == "/api/v1/tenants/acme/shared-services/meet/meetings/mt-1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case p == "/api/v1/tenants/acme/shared-services/config" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": 3,
				"items": []map[string]any{{
					"service": "meet", "enabled": true, "autoProvision": true,
					"maxParticipants": 20, "defaultQuota": 0, "endpoint": "https://meet.acme.test",
					"version": 3, "adapterConfigured": true, "runtimeConfigured": false,
				}},
			})
		case strings.HasPrefix(p, "/api/v1/tenants/acme/shared-services/") && strings.HasSuffix(p, "/config") && r.Method == http.MethodGet:
			service := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/tenants/acme/shared-services/"), "/config")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"service": service, "enabled": true, "autoProvision": true,
				"maxParticipants": 20, "endpoint": "https://meet.acme.test",
				"version": 3, "adapterConfigured": true, "runtimeConfigured": false,
				"config": map[string]any{"enabled": true, "autoProvision": true, "maxParticipants": 20},
			})
		case strings.HasPrefix(p, "/api/v1/tenants/acme/shared-services/") && strings.HasSuffix(p, "/config") && r.Method == http.MethodPut:
			service := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/tenants/acme/shared-services/"), "/config")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"service": service, "enabled": false, "autoProvision": true,
				"maxParticipants": 15, "endpoint": "https://meet.new.test",
				"version": 4, "adapterConfigured": true, "runtimeConfigured": false,
			})
		case p == "/api/v1/tenants/acme/shared-services/meet/accounts/resync" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"service": "meet", "status": "Succeeded", "accounts": 2, "synced": 2, "failed": 0})
		case p == "/api/v1/tenants/acme/shared-services/resync" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "Succeeded", "synced": 4, "failed": 0,
				"items": []map[string]any{{"service": "chat", "status": "Succeeded", "accounts": 4, "synced": 4, "failed": 0}},
			})
		case p == "/api/v1/azure/servicebus/token" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"authenticated": true, "operation": "send", "permission": "resources/write",
				"principal": map[string]any{"principalId": "sp-1", "kind": "service_principal"},
			})
		case p == "/api/v1/azure/servicebus/ns1/queues" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{{"name": "q1", "status": "Active", "messageCount": 2, "etag": `"1"`}}})
		case p == "/api/v1/azure/servicebus/ns1/queues/q1" && r.Method == http.MethodPut:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "q1", "status": "Active", "etag": `"1"`})
		case p == "/api/v1/azure/servicebus/ns1/queues/q1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case p == "/api/v1/azure/servicebus/ns1/topics" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{{"name": "t1", "status": "Active", "messageCount": 0, "etag": `"2"`}}})
		case p == "/api/v1/azure/servicebus/ns1/topics/t1" && r.Method == http.MethodPut:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "t1", "status": "Active", "etag": `"2"`})
		case p == "/api/v1/azure/servicebus/ns1/topics/t1/subscriptions" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{{"name": "s1", "status": "Active", "messageCount": 0, "etag": `"3"`}}})
		case p == "/api/v1/azure/servicebus/ns1/topics/t1/subscriptions/s1" && r.Method == http.MethodPut:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "s1", "status": "Active", "etag": `"3"`})
		case p == "/api/v1/azure/servicebus/ns1/queues/q1/messages" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"messageId": "m1", "sequenceNumber": 1, "lockToken": "lock-1"})
		case p == "/api/v1/azure/servicebus/ns1/queues/q1/messages" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]any{{"messageId": "m1", "body": "hello", "sequenceNumber": 1, "lockToken": "lock-1"}}})
		case p == "/api/v1/azure/servicebus/ns1/queues/q1/messages/lock-1/complete" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"settled": true, "action": "complete"})
		case p == "/api/v1/azure/dns/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/dnsZones" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{{"name": "example.com", "location": "global", "etag": `"z1"`}}})
		case p == "/api/v1/azure/dns/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/dnsZones/example.com" && r.Method == http.MethodPut:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "example.com", "location": "global", "etag": `"z1"`})
		case p == "/api/v1/azure/dns/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/dnsZones/example.com" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case p == "/api/v1/azure/dns/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/dnsZones/example.com/recordsets" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{{"name": "www", "type": "Microsoft.Network/dnsZones/A", "etag": `"r1"`}}})
		case p == "/api/v1/azure/dns/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/dnsZones/example.com/A/www" && r.Method == http.MethodPut:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "www", "type": "Microsoft.Network/dnsZones/A", "etag": `"r1"`})
		case p == "/api/v1/azure/dns/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/dnsZones/example.com/A/www" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found", "message": "not found: " + p}})
		}
	}))
	t.Cleanup(s.ts.Close)
	return s
}

func (s *surfaceCLITestServer) snapshot() []recordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]recordedRequest, len(s.requests))
	copy(out, s.requests)
	return out
}

func TestCLIPlatformMeetDetailDeleteAndConfigResync(t *testing.T) {
	srv := newSurfaceCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "meet", "show", "mt-1", "--output", "table"}, env); code != 0 {
		t.Fatalf("meet show code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "mc-abc") || !strings.Contains(out.String(), "Weekly") {
		t.Fatalf("meet show out=%s", out.String())
	}
	if last := srv.snapshot(); last[len(last)-1].Method != http.MethodGet || last[len(last)-1].Path != "/api/v1/tenants/acme/shared-services/meet/meetings/mt-1" {
		t.Fatalf("meet show request=%+v", last[len(last)-1])
	}
	before := len(srv.snapshot())
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "meet", "delete", "mt-1"}, env); code != 1 || !strings.Contains(errOut.String(), "--yes requis") {
		t.Fatalf("meet delete without yes code=%d err=%s", code, errOut.String())
	}
	if len(srv.snapshot()) != before {
		t.Fatal("meet delete without --yes made HTTP call")
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "meet", "delete", "mt-1", "--yes"}, env); code != 0 {
		t.Fatalf("meet delete code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"revoked": "mt-1"`) {
		t.Fatalf("meet delete out=%s", out.String())
	}
	if last := srv.snapshot(); last[len(last)-1].Method != http.MethodDelete || last[len(last)-1].Path != "/api/v1/tenants/acme/shared-services/meet/meetings/mt-1" {
		t.Fatalf("meet delete request=%+v", last[len(last)-1])
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "config", "list", "--output", "table"}, env); code != 0 {
		t.Fatalf("config list code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "meet") || !strings.Contains(out.String(), "https://meet.acme.test") {
		t.Fatalf("config list out=%s", out.String())
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "config", "get", "--service", "meet"}, env); code != 0 {
		t.Fatalf("config get code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"adapterConfigured": true`) {
		t.Fatalf("config get out=%s", out.String())
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "config", "set", "--service", "meet", "--enabled=false", "--max-participants", "15", "--endpoint", "https://meet.new.test", "--version", "3"}, env); code != 0 {
		t.Fatalf("config set code=%d err=%s", code, errOut.String())
	}
	reqs := srv.snapshot()
	last := reqs[len(reqs)-1]
	if last.Method != http.MethodPut || last.Path != "/api/v1/tenants/acme/shared-services/meet/config" {
		t.Fatalf("config set request=%+v", last)
	}
	for _, want := range []string{`"enabled":false`, `"maxParticipants":15`, `"endpoint":"https://meet.new.test"`} {
		if !strings.Contains(last.Body, want) {
			t.Fatalf("config set body missing %q: %s", want, last.Body)
		}
	}
	if !strings.Contains(out.String(), `"version": 4`) {
		t.Fatalf("config set out=%s", out.String())
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "resync", "--service", "meet", "--output", "table"}, env); code != 0 {
		t.Fatalf("resync code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Succeeded") || !strings.Contains(out.String(), "2") {
		t.Fatalf("resync out=%s", out.String())
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "resync", "--output", "table"}, env); code != 0 {
		t.Fatalf("resync all code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "chat") || !strings.Contains(out.String(), "4") {
		t.Fatalf("resync all out=%s", out.String())
	}
}

func TestCLIAzureServiceBusAndDNSSurfaces(t *testing.T) {
	srv := newSurfaceCLITestServer(t)
	run := func(args ...string) (string, string) {
		env, out, errOut := cliEnvForServer(t, srv.ts)
		if code := Run(args, env); code != 0 {
			t.Fatalf("%v code=%d err=%s", args, code, errOut.String())
		}
		return out.String(), errOut.String()
	}
	if out, _ := run("azure", "servicebus", "token", "--operation", "send", "--namespace", "ns1"); !strings.Contains(out, `"authenticated": true`) || !strings.Contains(out, "sp-1") {
		t.Fatalf("token out=%s", out)
	}
	if out, _ := run("azure", "servicebus", "queues", "list", "--namespace", "ns1", "--output", "table"); !strings.Contains(out, "q1") || !strings.Contains(out, "Active") {
		t.Fatalf("queues list out=%s", out)
	}
	if out, _ := run("azure", "servicebus", "queues", "put", "--namespace", "ns1", "--name", "q1", "--max-size-mb", "1024"); !strings.Contains(out, `"etag": "\"1\""`) {
		t.Fatalf("queues put out=%s", out)
	}
	run("azure", "servicebus", "queues", "delete", "--namespace", "ns1", "--name", "q1")
	if out, _ := run("azure", "servicebus", "topics", "list", "--namespace", "ns1"); !strings.Contains(out, "t1") {
		t.Fatalf("topics list out=%s", out)
	}
	run("azure", "servicebus", "topics", "put", "--namespace", "ns1", "--name", "t1")
	if out, _ := run("azure", "servicebus", "subscriptions", "list", "--namespace", "ns1", "--topic", "t1"); !strings.Contains(out, "s1") {
		t.Fatalf("subscriptions list out=%s", out)
	}
	run("azure", "servicebus", "subscriptions", "put", "--namespace", "ns1", "--topic", "t1", "--name", "s1")
	if out, _ := run("azure", "servicebus", "messages", "send", "--namespace", "ns1", "--queue", "q1", "--body", "hello"); !strings.Contains(out, "m1") {
		t.Fatalf("messages send out=%s", out)
	}
	if out, _ := run("azure", "servicebus", "messages", "receive", "--namespace", "ns1", "--queue", "q1", "--max-messages", "1", "--peek"); !strings.Contains(out, "hello") {
		t.Fatalf("messages receive out=%s", out)
	}
	if out, _ := run("azure", "servicebus", "messages", "settle", "--namespace", "ns1", "--queue", "q1", "--lock-token", "lock-1", "--action", "complete"); !strings.Contains(out, "complete") {
		t.Fatalf("messages settle out=%s", out)
	}

	if out, _ := run("azure", "dns", "zones", "list", "--subscription-id", "sub1", "--group", "rg1", "--output", "table"); !strings.Contains(out, "example.com") {
		t.Fatalf("zones list out=%s", out)
	}
	if out, _ := run("azure", "dns", "zones", "put", "--subscription-id", "sub1", "--group", "rg1", "--zone", "example.com", "--tags", "env=prod"); !strings.Contains(out, `"etag": "\"z1\""`) {
		t.Fatalf("zones put out=%s", out)
	}
	if out, _ := run("azure", "dns", "records", "list", "--subscription-id", "sub1", "--group", "rg1", "--zone", "example.com"); !strings.Contains(out, "www") {
		t.Fatalf("records list out=%s", out)
	}
	if out, _ := run("azure", "dns", "records", "put", "--subscription-id", "sub1", "--group", "rg1", "--zone", "example.com", "--type", "A", "--name", "www", "--ttl", "300", "--a", "192.0.2.10"); !strings.Contains(out, `"etag": "\"r1\""`) {
		t.Fatalf("records put out=%s", out)
	}
	run("azure", "dns", "records", "delete", "--subscription-id", "sub1", "--group", "rg1", "--zone", "example.com", "--type", "A", "--name", "www")
	run("azure", "dns", "zones", "delete", "--subscription-id", "sub1", "--group", "rg1", "--zone", "example.com")

	reqs := srv.snapshot()
	foundDNSVersion := false
	foundServiceBusPut := false
	for _, req := range reqs {
		if req.Path == "/api/v1/azure/dns/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/dnsZones/example.com/A/www" && req.Method == http.MethodPut {
			if !strings.Contains(req.Query, "api-version=2023-07-01") || !strings.Contains(req.Body, `"ipv4Address":"192.0.2.10"`) {
				t.Fatalf("dns record put request=%+v", req)
			}
			foundDNSVersion = true
		}
		if req.Path == "/api/v1/azure/servicebus/ns1/queues/q1" && req.Method == http.MethodPut && strings.Contains(req.Body, `"maxSizeInMegabytes":1024`) {
			foundServiceBusPut = true
		}
	}
	if !foundDNSVersion || !foundServiceBusPut {
		t.Fatalf("missing expected Azure requests dns=%v sb=%v", foundDNSVersion, foundServiceBusPut)
	}
}
