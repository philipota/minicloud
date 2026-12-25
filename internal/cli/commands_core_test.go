package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedRequest struct {
	Method string
	Path   string
	Query  string
	Body   string
}

type cliTestServer struct {
	ts       *httptest.Server
	mu       sync.Mutex
	requests []recordedRequest
}

func newCLITestServer(t *testing.T) *cliTestServer {
	t.Helper()
	s := &cliTestServer{}
	s.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(raw)})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case p == "/api/v1/tenants/acme/subscriptions" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"uid": "sub1", "name": "sub1", "state": "Active"}}})
		case p == "/api/v1/tenants/acme/subscriptions" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "sub2", "name": "prod", "state": "Active"})
		case strings.HasPrefix(p, "/api/v1/tenants/acme/subscriptions/") && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case p == "/api/v1/tenants/acme/projects" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "p1", "name": "prod", "subscription": "sub1"})
		case p == "/api/v1/tenants/acme/resources" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
				{"uid": "u1", "name": "api-orders", "provider": "db", "type": "postgresql", "project": "prod", "resourceGroup": "data", "status": map[string]any{"provisioningState": "Succeeded"}},
				{"uid": "u2", "name": "other", "provider": "db", "type": "postgresql", "project": "other", "resourceGroup": "data", "status": map[string]any{"provisioningState": "Succeeded"}},
			}})
		case p == "/api/v1/tenants/acme/resources/u1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "u1", "name": "api-orders", "project": "prod", "resourceGroup": "data", "provider": "db", "type": "postgresql"})
		case strings.Contains(p, "/providers/db/postgresql/api-orders") && r.Method == http.MethodPut && !strings.Contains(p, "/identity") && !strings.Contains(p, "/secrets/") && !strings.Contains(p, "/actions/"):
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"resource": map[string]any{"uid": "u1"}, "operation": map[string]any{"uid": "op-create"}})
		case strings.Contains(p, "/providers/db/postgresql/api-orders") && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"operation": map[string]any{"uid": "op-del"}})
		case p == "/api/v1/settings/identity" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"section": "identity", "version": 3, "value": map[string]any{"issuer": "https://id.example.test"}})
		case p == "/api/v1/operations/op-run/run" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op-run", "status": "Pending"})
		case p == "/api/v1/operations/op-run" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op-run", "status": "Succeeded", "progress": 100})
		case p == "/api/v1/operations/op-fail/run" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op-fail", "status": "Pending"})
		case p == "/api/v1/operations/op-fail" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op-fail", "status": "Failed", "error": "boom"})
		case p == "/api/v1/settings/identity/plan" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"valid": true})
		case p == "/api/v1/roles" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "custom", "permissions": []string{"resources/read", "quotas/read"}})
		case strings.HasSuffix(p, "/secrets/password/reveal") && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "password", "value": "s3cret"})
		case strings.HasSuffix(p, "/locks/keep") && r.Method == http.MethodPut:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "keep", "kind": "CanNotDelete"})
		case p == "/api/v1/notify/n1/messages" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]any{"title": "T", "message": "hello"}})
		case p == "/api/v1/tenants/acme/terraform" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "terraform {\n  required_version = \">= 1.6\"\n}\n")
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found", "message": "not found: " + p}})
		}
	}))
	t.Cleanup(s.ts.Close)
	return s
}

func (s *cliTestServer) requestsSnapshot() []recordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]recordedRequest, len(s.requests))
	copy(out, s.requests)
	return out
}

func cliEnvForServer(t *testing.T, ts *httptest.Server) (Env, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := Config{CurrentProfile: "test", Profiles: map[string]Profile{
		"test": {Server: ts.URL, Tenant: "acme", AccessToken: "tok-test", ExpiresAt: time.Now().UTC().Add(time.Hour)},
	}}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	env, out, errOut := testEnv()
	env.ConfigPath = path
	env.HTTPClient = ts.Client()
	env.Now = time.Now
	env.Getenv = func(k string) string {
		if k == "MINICLOUD_CONFIG" {
			return path
		}
		return ""
	}
	return env, out, errOut
}

func TestCoreCommandsRequestMappingAndOutput(t *testing.T) {
	srv := newCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"subscription", "list", "--output", "table"}, env); code != 0 {
		t.Fatalf("sub list code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "UID") || !strings.Contains(out.String(), "sub1") {
		t.Fatalf("table out=%s", out.String())
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"subscription", "list", "--output", "tsv"}, env); code != 0 {
		t.Fatalf("sub tsv code=%d err=%s", code, errOut.String())
	}
	if !strings.HasPrefix(out.String(), "UID\tNAME\tSTATE\n") || !strings.Contains(out.String(), "sub1\tsub1\tActive\n") {
		t.Fatalf("tsv out=%q", out.String())
	}
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"project", "create", "--name", "prod", "--subscription", "sub1"}, env); code != 0 {
		t.Fatalf("project create code=%d err=%s", code, errOut.String())
	}
	reqs := srv.requestsSnapshot()
	last := reqs[len(reqs)-1]
	if last.Method != "POST" || last.Path != "/api/v1/tenants/acme/projects" || !strings.Contains(last.Body, `"name":"prod"`) || !strings.Contains(last.Body, `"subscription":"sub1"`) {
		t.Fatalf("project create request=%+v", last)
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"resource", "list", "--project", "prod", "--query", "api"}, env); code != 0 {
		t.Fatalf("resource list code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "api-orders") || strings.Contains(out.String(), "other") {
		t.Fatalf("resource list out=%s", out.String())
	}
	reqs = srv.requestsSnapshot()
	last = reqs[len(reqs)-1]
	if last.Method != "GET" || last.Path != "/api/v1/tenants/acme/resources" || !strings.Contains(last.Query, "q=api") {
		t.Fatalf("resource list request=%+v", last)
	}
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"resource", "create", "--project", "prod", "--group", "data", "--provider", "db", "--type", "postgresql", "--name", "api-orders", "--plan", "small", "--spec", `{"storageGb":10}`}, env); code != 0 {
		t.Fatalf("resource create code=%d err=%s", code, errOut.String())
	}
	reqs = srv.requestsSnapshot()
	last = reqs[len(reqs)-1]
	if last.Method != "PUT" || last.Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/api-orders" || !strings.Contains(last.Body, `"plan":"small"`) || !strings.Contains(last.Body, `"storageGb":10`) {
		t.Fatalf("resource create request=%+v", last)
	}

	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"resource", "delete", "u1"}, env); code != 1 || !strings.Contains(errOut.String(), "--yes requis") {
		t.Fatalf("delete without yes code=%d err=%s", code, errOut.String())
	}
	if len(srv.requestsSnapshot()) != len(reqs) {
		t.Fatalf("delete without --yes made HTTP calls: %v", srv.requestsSnapshot())
	}
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"resource", "delete", "u1", "--yes"}, env); code != 0 {
		t.Fatalf("delete code=%d err=%s", code, errOut.String())
	}
	reqs = srv.requestsSnapshot()
	if len(reqs) < 2 {
		t.Fatalf("expected resolve + delete requests: %+v", reqs)
	}
	last = reqs[len(reqs)-1]
	if last.Method != "DELETE" || last.Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/api-orders" {
		t.Fatalf("resource delete request=%+v", last)
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"settings", "get", "identity"}, env); code != 0 || !strings.Contains(out.String(), "identity") {
		t.Fatalf("settings get code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"role", "create", "--name", "custom", "--permissions", "resources/read,quotas/read"}, env); code != 0 || !strings.Contains(out.String(), "custom") {
		t.Fatalf("role create code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	reqs = srv.requestsSnapshot()
	last = reqs[len(reqs)-1]
	if last.Method != "POST" || last.Path != "/api/v1/roles" || !strings.Contains(last.Body, `"resources/read"`) {
		t.Fatalf("role create request=%+v", last)
	}
}

func TestExtendedCoreCommands(t *testing.T) {
	srv := newCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"resource", "secret", "reveal", "u1", "password"}, env); code != 0 || strings.TrimSpace(out.String()) != "s3cret" {
		t.Fatalf("secret reveal code=%d out=%q err=%s", code, out.String(), errOut.String())
	}
	reqs := srv.requestsSnapshot()
	last := reqs[len(reqs)-1]
	if last.Method != "POST" || !strings.HasSuffix(last.Path, "/providers/db/postgresql/api-orders/secrets/password/reveal") {
		t.Fatalf("secret reveal request=%+v", last)
	}
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"resource", "lock", "set", "--project", "prod", "--group", "data", "--name", "keep", "--kind", "CanNotDelete"}, env); code != 0 {
		t.Fatalf("lock set code=%d err=%s", code, errOut.String())
	}
	reqs = srv.requestsSnapshot()
	last = reqs[len(reqs)-1]
	if last.Method != "PUT" || last.Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/locks/keep" || !strings.Contains(last.Body, `"kind":"CanNotDelete"`) {
		t.Fatalf("lock set request=%+v", last)
	}
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"notify", "message", "publish", "--resource", "n1", "--message", "hello", "--title", "T", "--channel", "ops"}, env); code != 0 {
		t.Fatalf("notify publish code=%d err=%s", code, errOut.String())
	}
	reqs = srv.requestsSnapshot()
	last = reqs[len(reqs)-1]
	if last.Method != "POST" || last.Path != "/api/v1/notify/n1/messages" || !strings.Contains(last.Body, `"message":"hello"`) || !strings.Contains(last.Body, `"title":"T"`) || !strings.Contains(last.Body, `"channel":"ops"`) {
		t.Fatalf("notify request=%+v", last)
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"terraform", "export", "--scope", "tenant"}, env); code != 0 || !strings.Contains(out.String(), "required_version") {
		t.Fatalf("terraform export code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	reqs = srv.requestsSnapshot()
	last = reqs[len(reqs)-1]
	if last.Method != "GET" || last.Path != "/api/v1/tenants/acme/terraform" {
		t.Fatalf("terraform request=%+v", last)
	}
	specFile := filepath.Join(t.TempDir(), "section.json")
	if err := os.WriteFile(specFile, []byte(`{"issuer":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"settings", "plan", "identity", "--file", specFile}, env); code != 0 {
		t.Fatalf("settings plan code=%d err=%s", code, errOut.String())
	}
	reqs = srv.requestsSnapshot()
	last = reqs[len(reqs)-1]
	if last.Method != "POST" || last.Path != "/api/v1/settings/identity/plan" || !strings.Contains(last.Body, `"issuer":"x"`) {
		t.Fatalf("settings plan request=%+v", last)
	}
	before := len(srv.requestsSnapshot())
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"operations", "run", "op-run"}, env); code != 0 || !strings.Contains(out.String(), "Succeeded") {
		t.Fatalf("operations run code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	reqs = srv.requestsSnapshot()
	if len(reqs) < before+2 {
		t.Fatalf("operations run should poll the operation: %+v", reqs[before:])
	}
	if reqs[len(reqs)-2].Method != "POST" || reqs[len(reqs)-2].Path != "/api/v1/operations/op-run/run" {
		t.Fatalf("operations run trigger request=%+v", reqs[len(reqs)-2])
	}
	if last = reqs[len(reqs)-1]; last.Method != "GET" || last.Path != "/api/v1/operations/op-run" {
		t.Fatalf("operations run poll request=%+v", last)
	}
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"operations", "run", "op-fail"}, env); code != 1 || !strings.Contains(errOut.String(), "boom") {
		t.Fatalf("failed operations run code=%d err=%s", code, errOut.String())
	}
}
