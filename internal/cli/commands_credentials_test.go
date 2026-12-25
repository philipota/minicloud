package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newCredentialCLITestServer(t *testing.T) *platformCLITestServer {
	t.Helper()
	s := &platformCLITestServer{}
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	s.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(raw)})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/tenants/acme/resources/res-1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uid": "res-1", "project": "prod", "resourceGroup": "data",
				"provider": "db", "type": "postgresql", "name": "orders",
			})
		case r.URL.Path == base+"/credentials" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"uid": "lease-1", "tenantUid": "ten-1", "resourceUid": "res-1",
					"username": "app", "secretRef": "secret://credentials/lease-1",
					"status": "active", "expiresAt": "2026-12-23T11:00:00Z", "createdAt": "2026-12-23T10:00:00Z",
				}},
			})
		case r.URL.Path == base+"/credentials:issue" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			user, _ := body["user"].(string)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"lease": map[string]any{
					"uid": "lease-2", "tenantUid": "ten-1", "resourceUid": "res-1",
					"username": user, "secretRef": "secret://credentials/lease-2",
					"status": "active", "expiresAt": "2026-12-23T12:00:00Z", "createdAt": "2026-12-23T11:00:00Z",
				},
				"password": "one-time-password-value",
			})
		case r.URL.Path == base+"/credentials/lease-2" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found", "message": "not found: " + r.URL.Path}})
		}
	}))
	t.Cleanup(s.ts.Close)
	return s
}

func TestCLIDatabaseCredentialsLifecycle(t *testing.T) {
	srv := newCredentialCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"db", "credentials", "list", "--resource", "res-1", "--output", "table"}, env); code != 0 {
		t.Fatalf("db credentials list code=%d err=%s", code, errOut.String())
	}
	for _, want := range []string{"UID", "USERNAME", "STATUS", "EXPIRES AT", "SECRET REF", "lease-1", "app", "active", "secret://credentials/lease-1"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("db credentials list missing %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "one-time-password-value") {
		t.Fatal("credential list must not contain a password")
	}
	reqs := srv.snapshot()
	if len(reqs) < 2 || reqs[0].Path != "/api/v1/tenants/acme/resources/res-1" || reqs[1].Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders/credentials" {
		t.Fatalf("db credentials list requests=%+v", reqs)
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"db", "credentials", "issue", "--project", "prod", "--group", "data", "--provider", "db", "--type", "postgresql", "--name", "orders", "--user", "app", "--ttl-seconds", "600", "--output", "table"}, env); code != 0 {
		t.Fatalf("db credentials issue code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "lease-2") || !strings.Contains(out.String(), "one-time-password-value") {
		t.Fatalf("db credentials issue out=%s", out.String())
	}
	reqs = srv.snapshot()
	last := reqs[len(reqs)-1]
	if last.Method != http.MethodPost || last.Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders/credentials:issue" || !strings.Contains(last.Body, `"user":"app"`) || !strings.Contains(last.Body, `"ttlSeconds":600`) {
		t.Fatalf("db credentials issue request=%+v", last)
	}

	// Revoke requires confirmation and makes no HTTP call when --yes is missing.
	before := len(srv.snapshot())
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"db", "credentials", "revoke", "--resource", "res-1", "--lease", "lease-2"}, env); code != 1 || !strings.Contains(errOut.String(), "--yes requis") {
		t.Fatalf("db credentials revoke without yes code=%d err=%s", code, errOut.String())
	}
	if len(srv.snapshot()) != before {
		t.Fatal("revoke without --yes made HTTP calls")
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"db", "credentials", "revoke", "--project", "prod", "--group", "data", "--provider", "db", "--type", "postgresql", "--name", "orders", "lease-2", "--yes"}, env); code != 0 {
		t.Fatalf("db credentials revoke code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"revoked": "lease-2"`) {
		t.Fatalf("db credentials revoke out=%s", out.String())
	}
	reqs = srv.snapshot()
	last = reqs[len(reqs)-1]
	if last.Method != http.MethodDelete || last.Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders/credentials/lease-2" {
		t.Fatalf("db credentials revoke request=%+v", last)
	}
}

func TestCLIDatabaseCredentialsValidation(t *testing.T) {
	srv := newCredentialCLITestServer(t)
	env, _, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"db", "credentials", "issue", "--resource", "res-1"}, env); code != 1 || !strings.Contains(errOut.String(), "--user requis") {
		t.Fatalf("missing user code=%d err=%s", code, errOut.String())
	}
	if len(srv.snapshot()) != 0 {
		t.Fatal("invalid issue made an HTTP call")
	}
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"db", "credentials", "list"}, env); code != 1 || !strings.Contains(errOut.String(), "--project requis") {
		t.Fatalf("missing target code=%d err=%s", code, errOut.String())
	}
	if len(srv.snapshot()) != 0 {
		t.Fatal("invalid list made an HTTP call")
	}
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"db", "nope"}, env); code != 1 || !strings.Contains(errOut.String(), "usage: minicloudctl db credentials list|issue|revoke") {
		t.Fatalf("invalid db command code=%d err=%s", code, errOut.String())
	}
}
