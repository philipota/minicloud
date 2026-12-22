package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type vaultRecorded struct {
	Method  string
	Path    string
	Body    string
	IfMatch string
}

func newVaultTestServer(t *testing.T) (*httptest.Server, func() []vaultRecorded) {
	t.Helper()
	var mu sync.Mutex
	var reqs []vaultRecorded
	set := map[string]any{"uid": "v1", "name": "GitHub", "entryCount": 2, "keyVersion": 1, "version": 1, "keyFingerprint": "fp-1", "etag": "1"}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		mu.Lock()
		reqs = append(reqs, vaultRecorded{Method: r.Method, Path: r.URL.Path, Body: string(raw), IfMatch: r.Header.Get("If-Match")})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case p == "/api/v1/tenants/acme/vault/sets" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{set}})
		case p == "/api/v1/tenants/acme/vault/sets" && r.Method == http.MethodPost:
			set = map[string]any{"uid": "v1", "name": body["name"], "entryCount": len(body["entries"].(map[string]any)), "keyVersion": 1, "version": 1, "keyFingerprint": "fp-1", "etag": "1"}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(set)
		case p == "/api/v1/tenants/acme/vault/sets/v1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(set)
		case p == "/api/v1/tenants/acme/vault/sets/v1" && r.Method == http.MethodPut:
			set = map[string]any{"uid": "v1", "name": body["name"], "entryCount": 1, "keyVersion": 1, "version": 2, "keyFingerprint": "fp-1", "etag": "2"}
			_ = json.NewEncoder(w).Encode(set)
		case p == "/api/v1/tenants/acme/vault/sets/v1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case p == "/api/v1/tenants/acme/vault/sets/v1/reveal" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "v1", "name": "GitHub Pro", "version": 2, "keyVersion": 1, "entries": map[string]string{"cred": "new-secret"}})
		case p == "/api/v1/tenants/acme/vault/sets/v1/rotate" && r.Method == http.MethodPost:
			set = map[string]any{"uid": "v1", "name": "GitHub Pro", "entryCount": 1, "keyVersion": 2, "version": 3, "keyFingerprint": "fp-2", "etag": "3"}
			_ = json.NewEncoder(w).Encode(set)
		case p == "/api/v1/tenants/acme/vault/sets/v1/versions" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"version": 2, "reason": "update", "name": "GitHub Pro", "keyVersion": 1, "entryCount": 1, "createdBy": "u1"}, {"version": 1, "reason": "create", "name": "GitHub", "keyVersion": 1, "entryCount": 2, "createdBy": "u1"}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)
	return ts, func() []vaultRecorded {
		mu.Lock()
		defer mu.Unlock()
		return append([]vaultRecorded{}, reqs...)
	}
}

func TestVaultCLIWorkflowAndHeaderHandling(t *testing.T) {
	ts, recorded := newVaultTestServer(t)
	env, out, errOut := cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "create", "--name", "GitHub", "--entry", "username=alice", "--entry", "cred=secret-value"}, env); code != 0 {
		t.Fatalf("create code=%d err=%s", code, errOut.String())
	}
	if strings.Contains(out.String(), "secret-value") || !strings.Contains(out.String(), "GitHub") {
		t.Fatalf("create out=%s", out.String())
	}
	req := recorded()[0]
	if req.Method != http.MethodPost || req.Path != "/api/v1/tenants/acme/vault/sets" || !strings.Contains(req.Body, `"cred":"secret-value"`) {
		t.Fatalf("create request=%+v", req)
	}

	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "list", "--output", "table"}, env); code != 0 {
		t.Fatalf("list code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "GitHub") || strings.Contains(out.String(), "secret-value") {
		t.Fatalf("list out=%s", out.String())
	}
	env, out, _ = cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "show", "v1"}, env); code != 0 || !strings.Contains(out.String(), "GitHub") || strings.Contains(out.String(), "secret-value") {
		t.Fatalf("show out=%s", out.String())
	}

	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "update", "v1", "--name", "GitHub Pro", "--version", "1", "--entry", "cred=new-secret"}, env); code != 0 {
		t.Fatalf("update code=%d err=%s", code, errOut.String())
	}
	if strings.Contains(out.String(), "new-secret") {
		t.Fatalf("update leaked secret: %s", out.String())
	}
	reqs := recorded()
	req = reqs[len(reqs)-1]
	if req.Method != http.MethodPut || req.IfMatch != `"1"` || !strings.Contains(req.Body, `"name":"GitHub Pro"`) || !strings.Contains(req.Body, `"cred":"new-secret"`) {
		t.Fatalf("update request=%+v", req)
	}

	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "reveal", "v1"}, env); code != 0 || !strings.Contains(out.String(), "new-secret") {
		t.Fatalf("reveal code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "rotate", "v1", "--version", "2"}, env); code != 0 || !strings.Contains(out.String(), `"keyVersion": 2`) {
		t.Fatalf("rotate code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	reqs = recorded()
	if reqs[len(reqs)-1].IfMatch != `"2"` {
		t.Fatalf("rotate If-Match=%q", reqs[len(reqs)-1].IfMatch)
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "history", "v1", "--output", "table"}, env); code != 0 || !strings.Contains(out.String(), "rotate") && !strings.Contains(out.String(), "update") {
		t.Fatalf("history code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	before := len(recorded())
	env, _, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "delete", "v1"}, env); code != 1 || !strings.Contains(errOut.String(), "--yes requis") {
		t.Fatalf("delete without yes code=%d err=%s", code, errOut.String())
	}
	if len(recorded()) != before {
		t.Fatal("delete without --yes made HTTP call")
	}
	env, _, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "delete", "v1", "--version", "3", "--yes"}, env); code != 0 {
		t.Fatalf("delete code=%d err=%s", code, errOut.String())
	}
	reqs = recorded()
	if reqs[len(reqs)-1].Method != http.MethodDelete || reqs[len(reqs)-1].IfMatch != `"3"` {
		t.Fatalf("delete request=%+v", reqs[len(reqs)-1])
	}
	env, _, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"vault", "create", "--name", "x", "--entry", "badformat"}, env); code != 1 || !strings.Contains(errOut.String(), "clé=valeur") {
		t.Fatalf("bad entry code=%d err=%s", code, errOut.String())
	}
}
