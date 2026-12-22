package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type reviewCLIServer struct {
	ts       *httptest.Server
	mu       sync.Mutex
	requests []string
}

func newReviewCLIServer(t *testing.T) *reviewCLIServer {
	t.Helper()
	s := &reviewCLIServer{}
	s.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, r.Method+" "+r.URL.Path)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/acme/subscriptions":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"uid": "sub1", "name": "default", "state": "Active"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/roles":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"name": "reader", "permissions": []string{"resources/read"}, "builtIn": true}}})
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/identity"):
			_ = json.NewEncoder(w).Encode(map[string]any{"principalId": "mi1"})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found", "message": "not found: " + r.URL.Path}})
		}
	}))
	t.Cleanup(s.ts.Close)
	return s
}

func (s *reviewCLIServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func TestCLIDeletionsRequireYes(t *testing.T) {
	srv := newReviewCLIServer(t)
	cases := []struct {
		name string
		args []string
	}{
		{"lock delete", []string{"resource", "lock", "delete", "--project", "prod", "--group", "data", "--name", "keep"}},
		{"identity delete", []string{"resource", "identity", "delete", "--project", "prod", "--group", "data", "--provider", "db", "--type", "postgresql", "--name", "api-orders"}},
		{"app role delete", []string{"identity", "application", "role", "delete", "app1", "admin"}},
		{"app mapping delete", []string{"identity", "application", "mapping", "delete", "app1", "--group", "admins", "--role", "admin"}},
		{"group member remove", []string{"identity", "group", "members", "remove", "g1", "u1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/without_yes", func(t *testing.T) {
			env, _, errOut := cliEnvForServer(t, srv.ts)
			before := srv.count()
			code := Run(tc.args, env)
			if code != 1 || !strings.Contains(errOut.String(), "--yes requis") {
				t.Fatalf("code=%d err=%q", code, errOut.String())
			}
			if srv.count() != before {
				t.Fatalf("request made without --yes: %v", srv.requests)
			}
		})
		t.Run(tc.name+"/with_yes", func(t *testing.T) {
			env, _, errOut := cliEnvForServer(t, srv.ts)
			args := append(append([]string{}, tc.args...), "--yes")
			if code := Run(args, env); code != 0 {
				t.Fatalf("code=%d err=%q", code, errOut.String())
			}
		})
	}
}

func TestGlobalServerFlag(t *testing.T) {
	srv := newReviewCLIServer(t)
	g, rest, err := ExtractGlobals([]string{"resource", "list", "--server", srv.ts.URL})
	if err != nil {
		t.Fatal(err)
	}
	if g.Server != srv.ts.URL || strings.Join(rest, ",") != "resource,list" {
		t.Fatalf("globals=%+v rest=%v", g, rest)
	}
	dir := t.TempDir()
	path := dir + "/config.json"
	cfg := Config{CurrentProfile: "test", Profiles: map[string]Profile{"test": {
		Server: "http://127.0.0.1:1", Tenant: "acme", AccessToken: "tok-test", ExpiresAt: time.Now().UTC().Add(time.Hour),
	}}}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	env, out, errOut := testEnv()
	env.ConfigPath = path
	env.HTTPClient = srv.ts.Client()
	env.Now = time.Now
	if code := Run([]string{"--server", srv.ts.URL, "subscription", "list"}, env); code != 0 || !strings.Contains(out.String(), "sub1") {
		t.Fatalf("global server code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

func TestIdentityRoleCommand(t *testing.T) {
	srv := newReviewCLIServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"identity", "role", "list"}, env); code != 0 || !strings.Contains(out.String(), "reader") {
		t.Fatalf("identity role list code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}
