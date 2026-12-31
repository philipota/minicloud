package server

import (
	"sort"
	"strings"
	"testing"
)

func openAPIPathOperations(t *testing.T, doc map[string]any) map[string]map[string]any {
	t.Helper()
	paths, ok := doc["paths"].(map[string]any)
	if !ok {
		t.Fatalf("openapi paths missing: %v", doc)
	}
	out := make(map[string]map[string]any, len(paths))
	for path, raw := range paths {
		ops, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("openapi path %s has invalid operations: %v", path, raw)
		}
		out[path] = ops
	}
	return out
}

func assertOpenAPIMethods(t *testing.T, paths map[string]map[string]any, path string, want ...string) {
	t.Helper()
	ops, ok := paths[path]
	if !ok {
		t.Fatalf("openapi missing path %s", path)
	}
	got := make([]string, 0, len(ops))
	for method := range ops {
		got = append(got, strings.ToLower(method))
	}
	sort.Strings(got)
	expected := make([]string, 0, len(want))
	for _, method := range want {
		expected = append(expected, strings.ToLower(method))
	}
	sort.Strings(expected)
	if strings.Join(got, ",") != strings.Join(expected, ",") {
		t.Fatalf("openapi %s methods=%v want=%v", path, got, expected)
	}
}

func TestOpenAPIMethodsReflectRegisteredRoutes(t *testing.T) {
	e := newEnv(t)
	st, doc, _ := e.do("GET", "/api/v1/openapi.json", "", nil, nil)
	if st != 200 {
		t.Fatalf("openapi=%d", st)
	}
	paths := openAPIPathOperations(t, doc)

	assertOpenAPIMethods(t, paths, "/healthz", "get")
	assertOpenAPIMethods(t, paths, "/api/v1/health", "get")
	assertOpenAPIMethods(t, paths, "/api/v1/pki/status", "get")
	assertOpenAPIMethods(t, paths, "/api/v1/tenants", "get")
	assertOpenAPIMethods(t, paths, "/api/v1/tenants/{tenant}/projects", "get", "post")

	meetPath := "/api/v1/tenants/{tenant}/shared-services/meet/meetings"
	assertOpenAPIMethods(t, paths, meetPath, "get", "post")
	assertOpenAPIMethods(t, paths, meetPath+"/{uid}", "get", "patch", "delete")
	assertOpenAPIMethods(t, paths, meetPath+"/{uid}/revoke", "post")
	assertOpenAPIMethods(t, paths, meetPath+"/{uid}/lobby", "get")
	assertOpenAPIMethods(t, paths, meetPath+"/{uid}/lobby/{requestId}/approve", "post")
	assertOpenAPIMethods(t, paths, meetPath+"/{uid}/lobby/{requestId}/deny", "post")
	assertOpenAPIMethods(t, paths, meetPath+"/cleanup", "post")

	sharedBase := "/api/v1/tenants/{tenant}/shared-services"
	assertOpenAPIMethods(t, paths, sharedBase+"/config", "get", "put", "delete")
	assertOpenAPIMethods(t, paths, sharedBase+"/{service}/config", "get", "put", "delete")
	for _, suffix := range []string{
		"/{service}/accounts/resync",
		"/{service}/accounts/reconcile",
		"/{service}/resync",
		"/{service}/reconcile",
		"/resync",
	} {
		assertOpenAPIMethods(t, paths, sharedBase+suffix, "post")
	}
	assertOpenAPIMethods(t, paths, sharedBase+"/{service}/accounts", "get")
	assertOpenAPIMethods(t, paths, sharedBase+"/{service}/me", "get")
	assertOpenAPIMethods(t, paths, sharedBase+"/{service}/application-password", "post")
	assertOpenAPIMethods(t, paths, sharedBase+"/broker/me", "get")
	assertOpenAPIMethods(t, paths, sharedBase+"/broker/credential", "get")
	assertOpenAPIMethods(t, paths, sharedBase+"/access", "get")
	assertOpenAPIMethods(t, paths, sharedBase+"/vpn/peers", "get", "post")
	assertOpenAPIMethods(t, paths, sharedBase+"/vpn/peers/{peer}", "delete")
	assertOpenAPIMethods(t, paths, sharedBase+"/vpn/peers/{peer}/config", "get")
	assertOpenAPIMethods(t, paths, sharedBase+"/vpn/config/{peer}", "get")
	assertOpenAPIMethods(t, paths, "/api/v1/platform/services/{service}", "get", "put")
	assertOpenAPIMethods(t, paths, "/api/v1/platform/services/{service}/resync", "post")
	dbstudioBase := "/api/v1/tenants/{tenant}/dbstudio"
	assertOpenAPIMethods(t, paths, dbstudioBase+"/config", "get", "put")
	assertOpenAPIMethods(t, paths, dbstudioBase+"/client-secret", "post")
	assertOpenAPIMethods(t, paths, dbstudioBase+"/connections", "get")
	assertOpenAPIMethods(t, paths, dbstudioBase+"/status", "get")
	assertOpenAPIMethods(t, paths, dbstudioBase+"/resync", "post")
	assertOpenAPIMethods(t, paths, dbstudioBase+"/activity", "get")
	assertOpenAPIMethods(t, paths, dbstudioBase+"/access", "get")

	creds := "/api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials"
	assertOpenAPIMethods(t, paths, creds+":issue", "post")
	assertOpenAPIMethods(t, paths, creds, "get")
	assertOpenAPIMethods(t, paths, creds+"/{leaseUID}", "get", "delete")
	assertOpenAPIMethods(t, paths, creds+"/{leaseUID}/rotate", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/credentials/cleanup", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/admin/credentials/cleanup", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/tenants/{tenant}/credentials/cleanup", "post")

	assertOpenAPIMethods(t, paths, "/api/v1/keyvault/{vault}/secrets/{name}", "get", "put", "patch", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/keyvault/{vault}/secrets/{name}/versions", "get")
	assertOpenAPIMethods(t, paths, "/api/v1/keyvault/{vault}/secrets/{name}/{version}", "get", "patch", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/keyvault/{vault}/keys/{name}", "get", "put", "patch", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/keyvault/{vault}/keys/{name}/versions", "get")
	assertOpenAPIMethods(t, paths, "/api/v1/keyvault/{vault}/keys/{name}/{version}", "get", "patch")
	assertOpenAPIMethods(t, paths, "/api/v1/keyvault/{vault}/keys/{name}/{version}/{operation}", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/keyvault/{vault}/keys/{name}/{version}/encrypt", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/keyvault/{vault}/certificates/{name}/policy", "get", "put", "patch")

	assertOpenAPIMethods(t, paths, "/api/v1/storage/objects/{path...}", "get", "head", "put", "post", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/storage/objects/{rest...}", "get", "head", "put", "post", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/storage/blob/{path...}", "get", "head", "put", "post", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/resources/{resourceId...}", "get", "head")
	assertOpenAPIMethods(t, paths, "/api/v1/resources/{rest...}", "get", "head")
	assertOpenAPIMethods(t, paths, "/subscriptions/{resourceId...}", "get", "head")

	assertOpenAPIMethods(t, paths, "/api/v1/sql/token", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/cache/token", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/messaging/token", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/messaging/token", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/messaging/{rest...}", "get", "head", "post", "put", "patch", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/messaging/{rest...}", "get", "head", "post", "put", "patch", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/dns/zones/{rest...}", "get", "head", "post", "put", "patch", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/gateways", "get", "head", "post", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/gateways/{rest...}", "get", "head", "post", "delete")
	assertOpenAPIMethods(t, paths, "/api/v1/mqtt/endpoints", "get")
	assertOpenAPIMethods(t, paths, "/api/v1/mqtt/authorize", "post")
	assertOpenAPIMethods(t, paths, "/api/v1/messaging/authorize", "post")
}
