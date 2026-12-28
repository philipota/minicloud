package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
)

func TestTenantArchitectureGraphRelationshipsAndRBAC(t *testing.T) {
	e := newEnv(t)
	_ = e.srv.deps.Catalog.Register(catalog.ResourceType{Provider: "security", Kind: "keyvault", Name: "MiniCloud KeyVault", Plans: []catalog.Plan{{Name: "standard"}}})
	_ = e.srv.deps.Catalog.Register(catalog.ResourceType{Provider: "compute", Kind: "container-app", Name: "MiniCloud Container App", Plans: []catalog.Plan{{Name: "small"}}})

	for _, project := range []string{"prod", "staging"} {
		if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": project}, nil); st != 201 {
			t.Fatalf("create project %s=%d %v", project, st, body)
		}
	}
	for _, group := range []string{"data", "apps", "security"} {
		if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": group}, nil); st != 201 {
			t.Fatalf("create group %s=%d %v", group, st, body)
		}
	}
	put := func(path, plan string, spec map[string]any) {
		t.Helper()
		if st, body, _ := e.do("PUT", path, e.ownerToken, map[string]any{"plan": plan, "spec": spec}, nil); st != 202 {
			t.Fatalf("put %s=%d %v", path, st, body)
		}
	}
	put("/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders", "small", map[string]any{"storageGb": 10, "exposure": "private"})
	put("/api/v1/tenants/acme/projects/prod/resourceGroups/security/providers/security/keyvault/secrets", "standard", map[string]any{"tier": "standard"})
	put("/api/v1/tenants/acme/projects/prod/resourceGroups/apps/providers/compute/container-app/portal", "small", map[string]any{
		"image": "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea", "vault": "secrets", "secrets": []map[string]any{{"name": "api-token", "env": "API_TOKEN"}},
	})
	ctx := context.Background()
	observe := func(group, provider, typ, name string, outputs map[string]any) {
		t.Helper()
		res, err := e.st.GetResourceByPath(ctx, "acme", "prod", group, provider, typ, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.UpdateResourceObserved(ctx, res.UID, res.Generation, domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, nil); err != nil {
			t.Fatal(err)
		}
	}
	observe("data", "db", "postgresql", "orders", map[string]any{"host": "127.0.0.1", "port": 5432.0})
	observe("security", "security", "keyvault", "secrets", map[string]any{"vaultUri": "https://secrets.vault.minicloud.local"})
	observe("apps", "compute", "container-app", "portal", map[string]any{"host": "127.0.0.1", "port": 8088.0, "appUrl": "/"})

	status, graph, _ := e.do("GET", "/api/v1/tenants/acme/architecture", e.ownerToken, nil, nil)
	if status != 200 {
		t.Fatalf("architecture=%d %v", status, graph)
	}
	nodes := graph["nodes"].([]any)
	edges := graph["edges"].([]any)
	kindsByName := map[string]string{}
	ids := map[string]bool{}
	exposures := map[string]string{}
	endpointsByName := map[string][]any{}
	for _, raw := range nodes {
		n := raw.(map[string]any)
		ids[n["id"].(string)] = true
		kindsByName[n["name"].(string)] = n["kind"].(string)
		if v, ok := n["exposure"].(string); ok {
			exposures[n["name"].(string)] = v
		}
		if eps, ok := n["endpoints"].([]any); ok {
			endpointsByName[n["name"].(string)] = eps
		}
	}
	if exposures["orders"] != "private" {
		t.Fatalf("resource exposure missing in architecture node: %v", exposures)
	}
	if len(endpointsByName["orders"]) != 1 || endpointsByName["orders"][0].(map[string]any)["visibility"] != "private" || endpointsByName["orders"][0].(map[string]any)["protocol"] != "postgresql" {
		t.Fatalf("orders endpoints unexpected: %v", endpointsByName["orders"])
	}
	if len(endpointsByName["portal"]) != 2 {
		t.Fatalf("portal should expose both public and private endpoints: %v", endpointsByName["portal"])
	}
	publicEndpoint := false
	privateEndpoint := false
	for _, raw := range endpointsByName["portal"] {
		ep := raw.(map[string]any)
		if ep["visibility"] == "public" {
			publicEndpoint = ep["protocol"] == "https" && ep["tls"] == true && strings.HasPrefix(ep["address"].(string), "https://127.0.0.1:8088")
		}
		if ep["visibility"] == "private" {
			privateEndpoint = ep["protocol"] == "http" && strings.HasPrefix(ep["address"].(string), "http://127.0.0.1:8088")
		}
	}
	if !publicEndpoint || !privateEndpoint {
		t.Fatalf("portal endpoints unexpected: %v", endpointsByName["portal"])
	}
	if len(endpointsByName["secrets"]) != 1 || endpointsByName["secrets"][0].(map[string]any)["visibility"] != "private" || endpointsByName["secrets"][0].(map[string]any)["protocol"] != "https" {
		t.Fatalf("keyvault endpoints unexpected: %v", endpointsByName["secrets"])
	}
	if kindsByName["acme"] != "tenant" || kindsByName["default"] != "subscription" || kindsByName["prod"] != "project" || kindsByName["apps"] != "resource_group" || kindsByName["orders"] != "resource" {
		t.Fatalf("unexpected architecture nodes: %v", kindsByName)
	}
	if kindsByName["staging"] != "project" {
		t.Fatalf("empty project missing from architecture: %v", kindsByName)
	}
	secretEdgeFound := false
	containsEdges := 0
	for _, raw := range edges {
		edge := raw.(map[string]any)
		if edge["kind"] == "contains" {
			containsEdges++
			if !ids[edge["from"].(string)] || !ids[edge["to"].(string)] {
				t.Fatalf("dangling containment edge: %v", edge)
			}
		}
		if edge["kind"] == "secret" {
			secretEdgeFound = true
			if !strings.Contains(edge["label"].(string), "api-token") {
				t.Fatalf("secret edge label missing secret name: %v", edge)
			}
			if !strings.HasPrefix(edge["from"].(string), "resource:") || !strings.HasPrefix(edge["to"].(string), "resource:") {
				t.Fatalf("secret edge endpoints invalid: %v", edge)
			}
		}
	}
	if containsEdges != 9 {
		t.Fatalf("contains edges=%d want 9 (1 tenant/subscription + 2 subscription/project + 3 project/group + 3 group/resource)", containsEdges)
	}
	if !secretEdgeFound {
		t.Fatalf("container-app -> keyvault edge missing: %v", edges)
	}
	summary := graph["summary"].(map[string]any)
	if summary["resources"].(float64) != 3 || summary["projects"].(float64) != 2 || summary["subscriptions"].(float64) != 1 || summary["relations"].(float64) != 1 || summary["publicEndpoints"].(float64) != 1 || summary["privateEndpoints"].(float64) != 3 {
		t.Fatalf("unexpected summary: %v", summary)
	}

	// A principal scoped to the data resource group only sees that subtree.
	_, projectsBody, _ := e.do("GET", "/api/v1/tenants/acme/projects", e.ownerToken, nil, nil)
	projects := projectsBody["items"].([]any)
	prodUID := ""
	for _, raw := range projects {
		p := raw.(map[string]any)
		if p["name"] == "prod" {
			prodUID = p["uid"].(string)
		}
	}
	_, groupsBody, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, nil, nil)
	dataGroupUID := ""
	for _, raw := range groupsBody["items"].([]any) {
		g := raw.(map[string]any)
		if g["name"] == "data" {
			dataGroupUID = g["uid"].(string)
		}
	}
	if prodUID == "" || dataGroupUID == "" {
		t.Fatalf("missing prod/data identifiers: %v %v", projectsBody, groupsBody)
	}
	scoped, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, "scoped-reader", "s@example.test", "Scoped Reader", nil)
	if err != nil {
		t.Fatal(err)
	}
	ra, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ra, PrincipalUID: scoped.UID, Role: "reader", ScopeType: "resource_group", ScopeUID: dataGroupUID, TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}
	scopedToken, _, err := e.srv.deps.Tokens.Generate(ctx, scoped.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	status, scopedGraph, _ := e.do("GET", "/api/v1/tenants/acme/architecture", scopedToken, nil, nil)
	if status != 200 {
		t.Fatalf("scoped architecture=%d %v", status, scopedGraph)
	}
	scopedNames := map[string]bool{}
	for _, raw := range scopedGraph["nodes"].([]any) {
		n := raw.(map[string]any)
		scopedNames[n["name"].(string)] = true
	}
	if !scopedNames["orders"] || !scopedNames["data"] || scopedNames["portal"] || scopedNames["secrets"] || scopedNames["staging"] {
		t.Fatalf("scoped architecture leaked or missed nodes: %v", scopedNames)
	}
	for _, raw := range scopedGraph["edges"].([]any) {
		edge := raw.(map[string]any)
		if edge["kind"] == "secret" {
			t.Fatalf("scoped architecture leaked secret edge: %v", edge)
		}
	}
	if st, body, _ := e.do("GET", "/api/v1/tenants/unknown/architecture", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("unknown tenant=%d %v", st, body)
	}
}
