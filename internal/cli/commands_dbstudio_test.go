package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCLIPlatformDBStudio(t *testing.T) {
	var lastMethod, lastPath, lastBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		lastMethod, lastPath, lastBody = r.Method, r.URL.Path, string(raw)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/tenants/acme/dbstudio/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"config":       map[string]any{"enabled": true, "governanceSchema": "bridge"},
				"status":       map[string]any{"state": "ok", "canaryOk": true},
				"effectiveUrl": "https://db.acme.home.lab", "oidcIssuer": "https://cloud.example/identity/acme/v1",
			})
		case r.URL.Path == "/api/v1/tenants/acme/dbstudio/connections":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{
				"id": "mc-0123456789abcdef", "name": "homelab/app", "engine": "postgres",
				"database": "app", "group": "homelab / data", "readOnly": true,
			}}})
		case r.URL.Path == "/api/v1/tenants/acme/dbstudio/config" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"config": map[string]any{"enabled": true, "governanceSchema": "bridge"}, "effectiveUrl": "https://db.acme.home.lab", "version": 2})
		case r.URL.Path == "/api/v1/tenants/acme/dbstudio/config" && r.Method == http.MethodPut:
			_ = json.NewEncoder(w).Encode(map[string]any{"config": map[string]any{"enabled": true, "governanceSchema": "bridge"}, "effectiveUrl": "https://db.acme.home.lab", "version": 3})
		case r.URL.Path == "/api/v1/tenants/acme/dbstudio/client-secret":
			_ = json.NewEncoder(w).Encode(map[string]any{"clientId": "minicloud-dbstudio", "clientSecret": "one-time-secret", "issuer": "https://cloud.example/identity/acme/v1", "redirectUri": "https://db.acme.home.lab/api/auth/oidc/callback"})
		case r.URL.Path == "/api/v1/tenants/acme/dbstudio/resync":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "Succeeded", "connections": 1, "grants": 1, "synced": 1})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	env, out, errOut := cliEnvForServer(t, ts)
	if code := Run([]string{"platform", "dbstudio", "status", "--output", "table"}, env); code != 0 || !strings.Contains(out.String(), "ok") || !strings.Contains(out.String(), "https://db.acme.home.lab") {
		t.Fatalf("status code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"platform", "dbstudio", "connections", "--output", "table"}, env); code != 0 || !strings.Contains(out.String(), "mc-0123456789abcdef") {
		t.Fatalf("connections code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"platform", "dbstudio", "config", "set", "--studio-url", "https://db.acme.home.lab", "--version", "2", "--sealer-kid", "0123456789abcdef", "--sealer-public-key", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}, env); code != 0 || lastMethod != http.MethodPut || !strings.Contains(lastBody, "sealerKid") {
		t.Fatalf("config set code=%d path=%s body=%s err=%s", code, lastPath, lastBody, errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"platform", "dbstudio", "client-secret"}, env); code != 0 || !strings.Contains(out.String(), "one-time-secret") {
		t.Fatalf("client secret code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"platform", "dbstudio", "resync", "--output", "table"}, env); code != 0 || !strings.Contains(out.String(), "Succeeded") {
		t.Fatalf("resync code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
}
