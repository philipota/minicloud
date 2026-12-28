package server

import (
	"strings"
	"testing"
)

func TestSubscriptionsScopedProjectsResourcesAndArchitecture(t *testing.T) {
	e := newEnv(t)
	st, body, _ := e.do("GET", "/api/v1/tenants/acme/subscriptions", e.ownerToken, nil, nil)
	if st != 200 || len(body["items"].([]any)) != 1 || body["items"].([]any)[0].(map[string]any)["name"] != "default" {
		t.Fatalf("default subscription=%d %v", st, body)
	}
	if st, body, _ = e.do("POST", "/api/v1/tenants/acme/subscriptions", e.ownerToken, map[string]string{"name": "sandbox"}, nil); st != 201 || body["name"] != "sandbox" {
		t.Fatalf("create subscription=%d %v", st, body)
	}
	if st, _, _ = e.do("POST", "/api/v1/tenants/acme/subscriptions", e.readerToken, map[string]string{"name": "nope"}, nil); st != 403 {
		t.Fatalf("reader create subscription=%d", st)
	}
	st, body, _ = e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	if st != 201 || body["subscription"] != "default" {
		t.Fatalf("project default subscription=%d %v", st, body)
	}
	st, body, _ = e.do("POST", "/api/v1/tenants/acme/subscriptions/sandbox/projects", e.ownerToken, map[string]string{"name": "labs"}, nil)
	if st != 201 || body["subscription"] != "sandbox" || body["subscriptionUid"] == "" {
		t.Fatalf("project sandbox=%d %v", st, body)
	}
	st, body, _ = e.do("GET", "/api/v1/tenants/acme/subscriptions/sandbox/projects", e.ownerToken, nil, nil)
	if st != 200 || len(body["items"].([]any)) != 1 || body["items"].([]any)[0].(map[string]any)["name"] != "labs" {
		t.Fatalf("sandbox projects=%d %v", st, body)
	}
	st, body, _ = e.do("GET", "/api/v1/tenants/acme/projects?subscription=sandbox", e.ownerToken, nil, nil)
	if st != 200 || len(body["items"].([]any)) != 1 || body["subscription"].(map[string]any)["name"] != "sandbox" {
		t.Fatalf("filtered projects=%d %v", st, body)
	}
	// Subscription containing projects cannot be deleted; an empty one can.
	if st, body, _ = e.do("DELETE", "/api/v1/tenants/acme/subscriptions/sandbox", e.ownerToken, nil, nil); st != 409 {
		t.Fatalf("delete non-empty subscription=%d %v", st, body)
	}
	if st, _, _ = e.do("POST", "/api/v1/tenants/acme/subscriptions", e.ownerToken, map[string]string{"name": "empty"}, nil); st != 201 {
		t.Fatal("create empty subscription")
	}
	if st, _, _ = e.do("DELETE", "/api/v1/tenants/acme/subscriptions/empty", e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete empty subscription=%d", st)
	}
	// Create a resource in the sandbox project and verify subscription scoping.
	e.do("POST", "/api/v1/tenants/acme/projects/labs/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	resPath := "/api/v1/tenants/acme/projects/labs/resourceGroups/data/providers/db/postgresql/orders"
	st, body, _ = e.do("PUT", resPath, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10}}, nil)
	if st != 202 {
		t.Fatalf("resource put=%d %v", st, body)
	}
	op := body["operation"].(map[string]any)
	if out := e.runOperationAndWait(op["uid"].(string)); out["status"] != "Succeeded" {
		t.Fatalf("run operation=%v", out)
	}
	st, list, _ := e.do("GET", "/api/v1/tenants/acme/resources?subscription=sandbox", e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 1 || list["items"].([]any)[0].(map[string]any)["subscription"] != "sandbox" {
		t.Fatalf("sandbox resources=%d %v", st, list)
	}
	st, list, _ = e.do("GET", "/api/v1/tenants/acme/resources?subscription=default", e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 0 {
		t.Fatalf("default resources should exclude sandbox: %d %v", st, list)
	}
	st, graph, _ := e.do("GET", "/api/v1/tenants/acme/architecture?subscription=sandbox", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("sandbox architecture=%d %v", st, graph)
	}
	names := map[string]string{}
	for _, raw := range graph["nodes"].([]any) {
		n := raw.(map[string]any)
		names[n["name"].(string)] = n["kind"].(string)
	}
	if names["sandbox"] != "subscription" || names["labs"] != "project" || names["orders"] != "resource" || names["prod"] != "" {
		t.Fatalf("unexpected sandbox architecture: %v", names)
	}
}

func TestSubscriptionProjectCreateEnsuresDefaultSubscription(t *testing.T) {
	e := newEnv(t)
	st, body, _ := e.do("POST", "/api/v1/tenants/acme/subscriptions/default/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	if st != 201 || body["subscription"] != "default" || body["subscriptionUid"] == "" {
		t.Fatalf("default subscription project create=%d %v", st, body)
	}
	st, list, _ := e.do("GET", "/api/v1/tenants/acme/projects", e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 1 {
		t.Fatalf("projects list=%d %v", st, list)
	}
}

func TestPlatformServicesAreSeparateFromSubscriptionServices(t *testing.T) {
	e := newEnv(t)
	st, body, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 || body["scope"] != "platform" {
		t.Fatalf("platform services=%d %v", st, body)
	}
	items := body["items"].([]any)
	if len(items) < 5 {
		t.Fatalf("expected common platform services, got %v", items)
	}
	ids := map[string]bool{}
	for _, raw := range items {
		svc := raw.(map[string]any)
		ids[svc["id"].(string)] = svc["scope"] == "platform" && svc["shared"] == true
	}
	for _, id := range []string{"control-plane", "identity", "edge", "ingress", "vault-pool", "dns-pool", "notify-pool"} {
		if !ids[id] {
			t.Fatalf("platform service %s missing or not shared: %v", id, items)
		}
	}
	if st, body, _ := e.do("GET", "/api/v1/services", e.readerToken, nil, nil); st != 200 {
		t.Fatalf("subscription services=%d %v", st, body)
	} else {
		raw := mustJSON(body)
		if !strings.Contains(raw, `"scope":"subscription"`) {
			t.Fatalf("subscription services should carry scope=subscription: %s", raw)
		}
	}
}
