package server

import (
	"strings"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/catalog"
	"github.com/philipota/arp-homelab/cloud/internal/providers"
)

func TestNativeNotifyAPIContract(t *testing.T) {
	e := newEnv(t)
	if err := e.srv.deps.Catalog.Register(catalog.ResourceType{
		Provider: "notify", Kind: "notify", Service: "notify", ServiceVersion: "2026.1", Name: "MiniCloud Notify",
		Plans: []catalog.Plan{{Name: "small"}}, Actions: []string{"put-channel", "publish", "clear-messages"},
	}); err != nil {
		t.Fatal(err)
	}
	e.srv.deps.Resources.RegisterProvider("notify", "notify", providers.NewNotifyProvider())
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	path := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/notify/notify/alerts"
	st, body, _ := e.do("PUT", path, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 2}}, nil)
	if st != 202 {
		t.Fatalf("notify put=%d %v", st, body)
	}
	res := body["resource"].(map[string]any)
	uid := res["uid"].(string)
	op := body["operation"].(map[string]any)
	if st, out, _ := e.do("POST", "/api/v1/operations/"+op["uid"].(string)+"/run", e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("notify run=%d %v", st, out)
	}
	st, action, _ := e.do("POST", path+"/actions/put-channel", e.ownerToken, map[string]any{"name": "ops", "type": "webhook", "target": "https://example.test/hook"}, nil)
	if st != 200 || action["status"] != "Succeeded" {
		t.Fatalf("put-channel=%d %v", st, action)
	}
	st, published, _ := e.do("POST", "/api/v1/notify/"+uid+"/messages", e.ownerToken, map[string]any{"title": "Alerte", "message": "hello", "channel": "ops"}, nil)
	if st != 201 || published["message"].(map[string]any)["message"] != "hello" {
		t.Fatalf("publish=%d %v", st, published)
	}
	st, list, _ := e.do("GET", "/api/v1/notify/"+uid+"/messages", e.readerToken, nil, nil)
	if st != 200 || list["messageCount"].(float64) != 1 || list["channelCount"].(float64) != 1 {
		t.Fatalf("list=%d %v", st, list)
	}
	if st, body, _ := e.do("POST", "/api/v1/notify/"+uid+"/messages", e.readerToken, map[string]any{"message": "forbidden"}, nil); st != 403 {
		t.Fatalf("reader publish=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", path+"/actions/clear-messages", e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("clear=%d %v", st, body)
	}
	if st, list, _ := e.do("GET", "/api/v1/notify/"+uid+"/messages", e.ownerToken, nil, nil); st != 200 || list["messageCount"].(float64) != 0 {
		t.Fatalf("list after clear=%d %v", st, list)
	}
	if st, _, _ := e.do("GET", "/api/v1/notify/00000000-0000-7000-8000-000000000000/messages", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("unknown notify=%d", st)
	}
}

func TestServicesEndpointExposesContractsWithoutBackends(t *testing.T) {
	e := newEnv(t)
	_ = e.srv.deps.Catalog.Register(catalog.ResourceType{
		Provider: "notify", Kind: "notify", Name: "MiniCloud Notify",
		Service: "notify", ServiceVersion: "2026.1", Description: "Notifications natives",
		Capabilities: []string{"channels", "messages"}, Backend: "native", BackendVersion: "1",
		Plans: []catalog.Plan{{Name: "small"}},
	})
	_ = e.srv.deps.Catalog.Register(catalog.ResourceType{
		Provider: "notify", Kind: "gotify", Name: "Legacy",
		Service: "notify", ServiceVersion: "2025.1", Hidden: true, Backend: "native",
		Plans: []catalog.Plan{{Name: "small"}},
	})
	st, body, _ := e.do("GET", "/api/v1/services", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("services=%d %v", st, body)
	}
	items := body["items"].([]any)
	var svc map[string]any
	for _, raw := range items {
		item := raw.(map[string]any)
		if item["service"] == "notify" {
			svc = item
		}
	}
	if svc == nil || svc["serviceVersion"] != "2026.1" || svc["description"] != "Notifications natives" {
		t.Fatalf("unexpected services: %v", items)
	}
	raw := mustJSON(body)
	if containsAll(raw, `"backend"`, `"gotify"`) {
		t.Fatalf("services endpoint leaked backend metadata: %s", raw)
	}
	if st, _, _ := e.do("GET", "/api/v1/services", "", nil, nil); st != 401 {
		t.Fatalf("unauthenticated services=%d", st)
	}
}

func containsAll(s string, needles ...string) bool {
	for _, n := range needles {
		if !strings.Contains(s, n) {
			return false
		}
	}
	return true
}
