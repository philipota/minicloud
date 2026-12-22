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

type identityRecorded struct {
	Method string
	Path   string
	Query  string
	Body   string
}

type identityServer struct {
	ts       *httptest.Server
	mu       sync.Mutex
	requests []identityRecorded
}

func newIdentityTestServer(t *testing.T) *identityServer {
	t.Helper()
	s := &identityServer{}
	s.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, identityRecorded{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.RawQuery, Body: string(raw)})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case p == "/api/v1/tenants/acme/directory/users" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "u1", "name": "Alice", "email": "alice@local.test", "groups": []string{"admins", "devs"}, "authSource": "local"})
		case p == "/api/v1/tenants/acme/directory/users/u1" && r.Method == http.MethodPatch:
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "u1", "name": "Bob", "email": "alice@local.test", "disabled": true, "authSource": "local"})
		case p == "/api/v1/tenants/acme/directory/users/u1/password" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "u1", "updated": true})
		case strings.HasPrefix(p, "/api/v1/tenants/acme/directory/users/") && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case strings.HasPrefix(p, "/api/v1/tenants/acme/groups/g1/members") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"groupUid": "g1", "principalUid": "mi1"})
		case p == "/api/v1/tenants/acme/managedIdentities" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"principalId": "mi1", "resourceName": "orders", "name": "orders-identity"}}})
		case strings.HasSuffix(p, "/applications/app1/roles") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"role": "admin", "description": "Admin role"})
		case strings.HasSuffix(p, "/applications/app1/roleMappings") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"group": "admins", "role": "admin"})
		case strings.HasSuffix(p, "/applications/app1/roleMappings/Platform Admins/admin") && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(p, "/applications/app1/secret") && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"clientId": "app1", "clientSecret": "secret-one"})
		case p == "/api/v1/tenants/acme/groups" && r.Method == http.MethodGet:
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "forbidden", "message": "permission refusée"}})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found", "message": "not found: " + p}})
		}
	}))
	t.Cleanup(s.ts.Close)
	return s
}

func (s *identityServer) last() identityRecorded {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[len(s.requests)-1]
}

func TestIdentityCommandsRequestBodiesAndRedaction(t *testing.T) {
	srv := newIdentityTestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	env.Stdin = strings.NewReader("password123\n")
	code := Run([]string{"identity", "user", "create", "--name", "Alice", "--email", "alice@local.test", "--password-stdin", "--groups", "admins,devs"}, env)
	if code != 0 {
		t.Fatalf("user create code=%d err=%s", code, errOut.String())
	}
	last := srv.last()
	if last.Method != "POST" || last.Path != "/api/v1/tenants/acme/directory/users" {
		t.Fatalf("user create request=%+v", last)
	}
	if !strings.Contains(last.Body, `"password":"password123"`) || !strings.Contains(last.Body, `"admins"`) || !strings.Contains(last.Body, `"devs"`) {
		t.Fatalf("user create body=%s", last.Body)
	}
	if strings.Contains(out.String()+errOut.String(), "password123") {
		t.Fatalf("password leaked: %q", out.String()+errOut.String())
	}

	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "user", "update", "u1", "--name", "Bob", "--disabled=true"}, env); code != 0 {
		t.Fatalf("user update code=%d err=%s", code, errOut.String())
	}
	last = srv.last()
	if last.Method != "PATCH" || last.Path != "/api/v1/tenants/acme/directory/users/u1" || !strings.Contains(last.Body, `"name":"Bob"`) || !strings.Contains(last.Body, `"disabled":true`) {
		t.Fatalf("user update request=%+v", last)
	}

	before := len(srv.requests)
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "user", "delete", "u1"}, env); code != 1 || !strings.Contains(errOut.String(), "--yes requis") {
		t.Fatalf("user delete without yes code=%d err=%s", code, errOut.String())
	}
	if len(srv.requests) != before {
		t.Fatalf("delete without --yes made HTTP call")
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	env.Stdin = strings.NewReader("newpassword123\n")
	if code := Run([]string{"identity", "user", "password", "u1", "--password-stdin"}, env); code != 0 {
		t.Fatalf("user password code=%d err=%s", code, errOut.String())
	}
	last = srv.last()
	if last.Method != "POST" || last.Path != "/api/v1/tenants/acme/directory/users/u1/password" || !strings.Contains(last.Body, "newpassword123") {
		t.Fatalf("user password request=%+v", last)
	}
	if strings.Contains(out.String()+errOut.String(), "newpassword123") {
		t.Fatalf("password leaked")
	}

	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "group", "members", "add", "g1", "--principal", "mi1"}, env); code != 0 {
		t.Fatalf("group member add code=%d err=%s", code, errOut.String())
	}
	last = srv.last()
	if last.Method != "POST" || last.Path != "/api/v1/tenants/acme/groups/g1/members" || !strings.Contains(last.Body, `"principalUid":"mi1"`) {
		t.Fatalf("group member request=%+v", last)
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "managed-identity", "list", "--output", "table"}, env); code != 0 || !strings.Contains(out.String(), "mi1") {
		t.Fatalf("managed identity list code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	last = srv.last()
	if last.Method != "GET" || last.Path != "/api/v1/tenants/acme/managedIdentities" {
		t.Fatalf("managed identity list request=%+v", last)
	}

	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "application", "role", "add", "app1", "admin", "--description", "Admin role"}, env); code != 0 {
		t.Fatalf("role add code=%d err=%s", code, errOut.String())
	}
	last = srv.last()
	if last.Method != "POST" || !strings.HasSuffix(last.Path, "/applications/app1/roles") || !strings.Contains(last.Body, `"role":"admin"`) || !strings.Contains(last.Body, `"description":"Admin role"`) {
		t.Fatalf("role add request=%+v", last)
	}

	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "application", "mapping", "add", "app1", "--group", "admins", "--role", "admin"}, env); code != 0 {
		t.Fatalf("mapping add code=%d err=%s", code, errOut.String())
	}
	last = srv.last()
	if last.Method != "POST" || !strings.HasSuffix(last.Path, "/applications/app1/roleMappings") || !strings.Contains(last.Body, `"group":"admins"`) || !strings.Contains(last.Body, `"role":"admin"`) {
		t.Fatalf("mapping add request=%+v", last)
	}

	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "application", "mapping", "delete", "app1", "--group", "Platform Admins", "--role", "admin", "--yes"}, env); code != 0 {
		t.Fatalf("mapping delete code=%d err=%s", code, errOut.String())
	}
	last = srv.last()
	if last.Method != "DELETE" || !strings.HasSuffix(last.Path, "/applications/app1/roleMappings/Platform%20Admins/admin") {
		t.Fatalf("mapping delete request=%+v", last)
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "application", "rotate-secret", "app1"}, env); code != 0 {
		t.Fatalf("rotate secret code=%d err=%s", code, errOut.String())
	}
	if strings.Count(out.String(), "secret-one") != 1 {
		t.Fatalf("rotate secret out=%s", out.String())
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "group", "list"}, env); code != 1 {
		t.Fatalf("group list error code=%d", code)
	}
	if !strings.Contains(errOut.String(), "permission refusée") || strings.Contains(out.String()+errOut.String(), "tok-test") {
		t.Fatalf("error output out=%q err=%q", out.String(), errOut.String())
	}
}
