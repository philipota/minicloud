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

func TestCLIResourceDeliveryCreateUpdateActionAndPlatformStatus(t *testing.T) {
	var mu sync.Mutex
	var requests []recordedRequest
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(raw)})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/tenants/acme/projects/prod/resourceGroups/rg/providers/pipelines/agent/ci" && r.Method == http.MethodPut:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uid": "agent-1", "name": "ci", "provider": "pipelines", "type": "agent",
				"spec": map[string]any{"git": "git", "capacity": 2},
			})
		case r.URL.Path == "/api/v1/tenants/acme/resources/agent-1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uid": "agent-1", "project": "prod", "resourceGroup": "rg",
				"provider": "pipelines", "type": "agent", "name": "ci",
			})
		case r.URL.Path == "/api/v1/tenants/acme/projects/prod/resourceGroups/rg/providers/pipelines/agent/ci/actions/restart" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"provisioningState": "Succeeded"}})
		case r.URL.Path == "/api/v1/tenants/acme/projects/prod/resourceGroups/rg/providers/web/static/site" && r.Method == http.MethodPut:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uid": "site-1", "name": "site", "provider": "web", "type": "static",
				"spec": map[string]any{"release": map[string]any{"repository": "acme/site"}},
			})
		case r.URL.Path == "/api/v1/tenants/acme/resources/site-1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uid": "site-1", "project": "prod", "resourceGroup": "rg",
				"provider": "web", "type": "static", "name": "site",
			})
		case r.URL.Path == "/api/v1/tenants/acme/projects/prod/resourceGroups/rg/providers/web/static/site/actions/check-release" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"provisioningState": "Succeeded"}, "outputs": map[string]any{"digest": "sha256:abc"}})
		case r.URL.Path == "/api/v1/platform/services/pipelines/status" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"service": "pipelines", "configured": true, "available": true, "running": true,
				"agents": []map[string]any{{"index": 1, "name": "minicloud-pipelines-saas-1", "running": true}},
			})
		case r.URL.Path == "/api/v1/platform/services/registry/status" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"service": "registry", "configured": true, "available": true,
				"enabled": true, "endpoint": "registry.home.lab", "retentionKeep": 10, "quotaMb": 1024,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found"}})
		}
	}))
	defer ts.Close()

	// resource create for pipelines/agent
	env, out, errOut := cliEnvForServer(t, ts)
	if code := Run([]string{"resource", "create", "--project", "prod", "--group", "rg", "--provider", "pipelines", "--type", "agent", "--name", "ci", "--plan", "medium", "--spec", `{"git":"git","capacity":2}`}, env); code != 0 {
		t.Fatalf("agent create code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "agent-1") {
		t.Fatalf("agent create out=%s", out.String())
	}
	// resource update alias for a release-mode web/static app
	env, _, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"resource", "update", "--project", "prod", "--group", "rg", "--provider", "web", "--type", "static", "--name", "site", "--spec", `{"release":{"forge":"git","repository":"acme/site","asset":"release.json"}}`}, env); code != 0 {
		t.Fatalf("site update code=%d err=%s", code, errOut.String())
	}
	// resource action check-release
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"resource", "action", "site-1", "check-release"}, env); code != 0 {
		t.Fatalf("check-release code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "sha256:abc") {
		t.Fatalf("check-release out=%s", out.String())
	}
	// platform service status pipelines/registry
	for _, tc := range []struct{ service, want string }{{"pipelines", "minicloud-pipelines-saas-1"}, {"registry", "registry.home.lab"}} {
		env, out, errOut = cliEnvForServer(t, ts)
		if code := Run([]string{"platform", "service", "status", tc.service}, env); code != 0 {
			t.Fatalf("status %s code=%d err=%s", tc.service, code, errOut.String())
		}
		if !strings.Contains(out.String(), tc.want) {
			t.Fatalf("status %s out=%s", tc.service, out.String())
		}
	}
	mu.Lock()
	defer mu.Unlock()
	found := map[string]bool{}
	for _, req := range requests {
		found[req.Method+" "+req.Path] = true
	}
	for _, want := range []string{
		"PUT /api/v1/tenants/acme/projects/prod/resourceGroups/rg/providers/pipelines/agent/ci",
		"PUT /api/v1/tenants/acme/projects/prod/resourceGroups/rg/providers/web/static/site",
		"POST /api/v1/tenants/acme/projects/prod/resourceGroups/rg/providers/web/static/site/actions/check-release",
		"GET /api/v1/platform/services/pipelines/status",
		"GET /api/v1/platform/services/registry/status",
	} {
		if !found[want] {
			t.Fatalf("missing request %s in %v", want, found)
		}
	}
}
