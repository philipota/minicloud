package cli

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type transitRecorded struct {
	Method  string
	Path    string
	Body    string
	IfMatch string
}

func newTransitCLITestServer(t *testing.T) (*httptest.Server, func() []transitRecorded) {
	t.Helper()
	var mu sync.Mutex
	var reqs []transitRecorded
	key := map[string]any{"uid": "k1", "name": "orders", "type": "aes256-gcm96", "derived": true, "convergent": false, "latestVersion": 1, "minEncryptionVersion": 1}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, transitRecorded{Method: r.Method, Path: r.URL.Path, Body: string(raw), IfMatch: r.Header.Get("If-Match")})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case p == "/api/v1/tenants/acme/transit/keys" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{key}})
		case p == "/api/v1/tenants/acme/transit/keys" && r.Method == http.MethodPost:
			key = map[string]any{"uid": "k1", "name": "orders", "type": "aes256-gcm96", "derived": true, "convergent": false, "latestVersion": 1, "minEncryptionVersion": 1}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(key)
		case p == "/api/v1/tenants/acme/transit/keys/orders" && r.Method == http.MethodGet:
			detail := map[string]any{"uid": "k1", "name": "orders", "type": "aes256-gcm96", "derived": true, "latestVersion": 2, "minEncryptionVersion": 1, "versions": []any{map[string]any{"version": 2}, map[string]any{"version": 1}}}
			_ = json.NewEncoder(w).Encode(detail)
		case p == "/api/v1/tenants/acme/transit/keys/orders/rotate" && r.Method == http.MethodPost:
			key = map[string]any{"uid": "k1", "name": "orders", "type": "aes256-gcm96", "derived": true, "latestVersion": 2, "minEncryptionVersion": 1}
			_ = json.NewEncoder(w).Encode(key)
		case p == "/api/v1/tenants/acme/transit/keys/orders" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case p == "/api/v1/tenants/acme/transit/encrypt" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"ciphertext": "mc:v1:Y2lwaGVy", "keyVersion": 1})
		case p == "/api/v1/tenants/acme/transit/decrypt" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"plaintext": base64.StdEncoding.EncodeToString([]byte("secret-value")), "keyVersion": 1})
		case p == "/api/v1/tenants/acme/transit/rewrap" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"ciphertext": "mc:v2:cmV3cmFwcGVk", "keyVersion": 2})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)
	return ts, func() []transitRecorded {
		mu.Lock()
		defer mu.Unlock()
		return append([]transitRecorded{}, reqs...)
	}
}

func TestTransitCLIWorkflow(t *testing.T) {
	ts, recorded := newTransitCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "keys", "create", "orders", "--type", "aes256-gcm96", "--derived"}, env); code != 0 || !strings.Contains(out.String(), `"orders"`) {
		t.Fatalf("create code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	req := recorded()[0]
	if req.Method != http.MethodPost || req.Path != "/api/v1/tenants/acme/transit/keys" || !strings.Contains(req.Body, `"derived":true`) {
		t.Fatalf("create request=%+v", req)
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "keys", "list", "--output", "table"}, env); code != 0 || !strings.Contains(out.String(), "orders") || !strings.Contains(out.String(), "LATEST") {
		t.Fatalf("list code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "keys", "get", "orders"}, env); code != 0 || !strings.Contains(out.String(), `"versions"`) {
		t.Fatalf("get code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "keys", "rotate", "orders", "--version", "1", "--min-encryption-version", "1"}, env); code != 0 || !strings.Contains(out.String(), `"latestVersion": 2`) {
		t.Fatalf("rotate code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	reqs := recorded()
	last := reqs[len(reqs)-1]
	if last.Path != "/api/v1/tenants/acme/transit/keys/orders/rotate" || last.IfMatch != `"1"` || !strings.Contains(last.Body, `"minEncryptionVersion":1`) {
		t.Fatalf("rotate request=%+v", last)
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "encrypt", "orders", "--plaintext", "secret-value", "--context", "ctx", "--associated-data", "aad", "--key-version", "1"}, env); code != 0 || !strings.Contains(out.String(), "mc:v1:Y2lwaGVy") {
		t.Fatalf("encrypt code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	reqs = recorded()
	last = reqs[len(reqs)-1]
	if !strings.Contains(last.Body, base64.StdEncoding.EncodeToString([]byte("secret-value"))) || !strings.Contains(last.Body, base64.StdEncoding.EncodeToString([]byte("ctx"))) || !strings.Contains(last.Body, base64.StdEncoding.EncodeToString([]byte("aad"))) {
		t.Fatalf("encrypt body=%s", last.Body)
	}
	if strings.Contains(out.String(), "secret-value") {
		t.Fatalf("encrypt leaked plaintext: %s", out.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "decrypt", "orders", "--ciphertext", "mc:v1:Y2lwaGVy", "--context", "ctx", "--associated-data", "aad"}, env); code != 0 || !strings.Contains(out.String(), base64.StdEncoding.EncodeToString([]byte("secret-value"))) {
		t.Fatalf("decrypt code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "decrypt", "orders", "--ciphertext", "mc:v1:Y2lwaGVy", "--context", "ctx", "--raw"}, env); code != 0 || out.String() != "secret-value" {
		t.Fatalf("decrypt raw code=%d out=%q err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "rewrap", "orders", "--ciphertext", "mc:v1:Y2lwaGVy", "--context", "ctx"}, env); code != 0 || !strings.Contains(out.String(), "mc:v2:cmV3cmFwcGVk") {
		t.Fatalf("rewrap code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, _, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "keys", "delete", "orders"}, env); code == 0 {
		t.Fatalf("delete without --yes succeeded")
	}
	env, _, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"transit", "keys", "delete", "orders", "--yes"}, env); code != 0 {
		t.Fatalf("delete code=%d err=%s", code, errOut.String())
	}
	reqs = recorded()
	last = reqs[len(reqs)-1]
	if last.Method != http.MethodDelete || last.Path != "/api/v1/tenants/acme/transit/keys/orders" {
		t.Fatalf("delete request=%+v", last)
	}
}
