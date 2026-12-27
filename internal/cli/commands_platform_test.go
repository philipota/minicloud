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

type platformCLITestServer struct {
	ts       *httptest.Server
	mu       sync.Mutex
	requests []recordedRequest
}

func newPlatformCLITestServer(t *testing.T) *platformCLITestServer {
	t.Helper()
	s := &platformCLITestServer{}
	s.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(raw)})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/pki/status" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"root": map[string]any{
					"subject": "CN=MiniCloud Root CA", "issuer": "CN=MiniCloud Root CA",
					"notBefore": "2026-01-01T00:00:00Z", "notAfter": "2031-01-01T00:00:00Z",
				},
				"intermediate": map[string]any{
					"subject": "CN=MiniCloud Intermediate CA", "issuer": "CN=MiniCloud Root CA",
					"notBefore": "2026-01-01T00:00:00Z", "notAfter": "2027-01-01T00:00:00Z",
				},
				"leaves": []map[string]any{{
					"name": "api", "subject": "CN=api.acme.home.lab",
					"notBefore": "2026-12-01T00:00:00Z", "notAfter": "2027-03-01T00:00:00Z",
				}},
				"trustBundle": "/var/lib/minicloud/pki/trust-bundle.pem",
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/access" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"principalUid": "prin-1",
				"items": []map[string]any{
					{"serviceId": "chat", "canUse": true},
					{"serviceId": "meet", "canCreate": false},
					{"serviceId": "vpn", "canConnect": true, "canManageOwn": true},
				},
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/vpn/accounts" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"service": "vpn",
				"items": []map[string]any{{
					"uid": "acct-vpn", "principalUid": "prin-1", "serviceId": "vpn",
					"externalId": "vpn-alice", "status": "Active",
				}},
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/vpn/peers" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"id": "peer-1", "name": "laptop", "address": "10.66.0.11/32",
					"publicKey": "PEER_PUBLIC_KEY", "createdAt": "2026-12-23T10:00:00Z",
				}},
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/vpn/peers" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			name, _ := body["name"].(string)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "peer-2", "name": name, "address": "10.66.0.12/32",
				"publicKey": "NEW_PEER_PUBLIC_KEY", "createdAt": "2026-12-23T11:00:00Z",
				"config": "[Interface]\nPrivateKey = PRIVATE_KEY_VALUE\n", "privateKey": "PRIVATE_KEY_VALUE",
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/vpn/peers/peer-1/config" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "peer-1", "name": "laptop", "address": "10.66.0.11/32",
				"publicKey": "PEER_PUBLIC_KEY", "config": "[Interface]\nPrivateKey = PEER_PRIVATE_KEY\n",
				"privateKey": "PEER_PRIVATE_KEY",
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/vpn/peers/peer-2" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/v1/jobs" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"jobName": "directory-sync-shared", "scopeKey": "platform", "enabled": true,
					"intervalSeconds": 30, "cursor": "cur-1", "status": "succeeded",
					"lastError": "", "failureCount": 0,
					"nextRunAt": "2026-12-27T10:30:00Z", "lastRunAt": "2026-12-27T10:29:30Z",
					"lastSucceededAt": "2026-12-27T10:29:30Z",
				}},
				"runs": []map[string]any{{
					"uid": "run-existing", "jobName": "directory-sync-shared", "scopeKey": "platform",
					"trigger": "schedule", "status": "succeeded", "createdAt": "2026-12-27T10:29:30Z",
				}},
			})
		case strings.HasPrefix(r.URL.Path, "/api/v1/jobs/") && strings.HasSuffix(r.URL.Path, "/run") && r.Method == http.MethodPost:
			name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/jobs/"), "/run")
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			scope, _ := body["scopeKey"].(string)
			if scope == "" {
				scope = "platform"
			}
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uid": "run-1", "jobName": name, "scopeKey": scope,
				"trigger": "manual", "status": "queued", "createdAt": "2026-12-27T10:31:00Z",
			})
		case r.URL.Path == "/api/v1/health" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "degraded",
				"components": []map[string]any{
					{"name": "pki", "status": "ok", "latencyMs": 3},
					{"name": "sharedServices", "status": "degraded", "latencyMs": 7, "message": "retry"},
				},
				"timestamp": "2026-12-23T10:00:00Z",
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/chat/accounts" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"service": "chat",
				"items": []map[string]any{{
					"uid": "acct-chat", "principalUid": "prin-1", "serviceId": "chat",
					"externalId": "alice@chat.acme.home.lab", "status": "Active",
				}},
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/drive/accounts" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"service": "drive",
				"items": []map[string]any{{
					"uid": "acct-drive", "principalUid": "prin-1", "serviceId": "drive",
					"externalId": "drive-alice", "status": "Disabled",
				}},
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/meet/meetings" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"uid": "mt-1", "ownerPrincipalUid": "prin-1", "room": "mc-abc",
					"title": "Weekly call", "joinUrl": "https://meet.acme.home.lab/mc-abc",
					"lobby": true, "hasPassword": true, "expiresAt": "2026-12-23T11:00:00Z",
				}},
			})
		case r.URL.Path == "/api/v1/tenants/acme/shared-services/meet/meetings" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			title, _ := body["title"].(string)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uid": "mt-2", "ownerPrincipalUid": "prin-1", "room": "mc-new",
				"title": title, "joinUrl": "https://meet.acme.home.lab/mc-new",
				"lobby": body["lobby"], "hasPassword": body["password"] != nil,
				"expiresAt": "2026-12-23T12:00:00Z",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found", "message": "not found: " + r.URL.Path}})
		}
	}))
	t.Cleanup(s.ts.Close)
	return s
}

func (s *platformCLITestServer) snapshot() []recordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]recordedRequest, len(s.requests))
	copy(out, s.requests)
	return out
}

func TestCLIPKIStatus(t *testing.T) {
	srv := newPlatformCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"pki", "status", "--output", "table"}, env); code != 0 {
		t.Fatalf("pki status code=%d err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"NAME", "SUBJECT", "NOT BEFORE", "NOT AFTER", "root", "intermediate", "api", "CN=MiniCloud Root CA", "CN=api.acme.home.lab", "2027-03-01T00:00:00Z"} {
		if !strings.Contains(text, want) {
			t.Fatalf("pki status table missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(strings.ToUpper(text), "PRIVATE KEY") {
		t.Fatalf("pki status leaked private key material: %s", text)
	}
	reqs := srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodGet || last.Path != "/api/v1/pki/status" {
		t.Fatalf("pki status request=%+v", last)
	}
	// Default JSON output preserves the full status object.
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"pki", "status"}, env); code != 0 {
		t.Fatalf("pki status json code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"trustBundle": "/var/lib/minicloud/pki/trust-bundle.pem"`) {
		t.Fatalf("pki status json=%s", out.String())
	}
	// Invalid invocation does not hit the API.
	before := len(srv.snapshot())
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"pki", "nope"}, env); code != 1 || !strings.Contains(errOut.String(), "usage: minicloudctl pki status") {
		t.Fatalf("pki invalid code=%d err=%s", code, errOut.String())
	}
	if len(srv.snapshot()) != before {
		t.Fatal("invalid pki command made an HTTP call")
	}
}

func TestCLIPlatformAccessAndSharedAccounts(t *testing.T) {
	srv := newPlatformCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "access", "--output", "table"}, env); code != 0 {
		t.Fatalf("platform access code=%d err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"SERVICE", "AUTHORIZED", "USE", "CREATE", "CONNECT", "MANAGE OWN", "chat", "meet", "vpn", "true", "false"} {
		if !strings.Contains(text, want) {
			t.Fatalf("platform access table missing %q:\n%s", want, text)
		}
	}
	reqs := srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodGet || last.Path != "/api/v1/tenants/acme/shared-services/access" {
		t.Fatalf("platform access request=%+v", last)
	}
	// JSON keeps principalUid and per-service rights.
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "access"}, env); code != 0 {
		t.Fatalf("platform access json code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"principalUid": "prin-1"`) || !strings.Contains(out.String(), `"canManageOwn": true`) {
		t.Fatalf("platform access json=%s", out.String())
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "shared-accounts", "--output", "table"}, env); code != 0 {
		t.Fatalf("shared-accounts default code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "alice@chat.acme.home.lab") || !strings.Contains(out.String(), "Active") || !strings.Contains(out.String(), "prin-1") {
		t.Fatalf("shared-accounts default out=%s", out.String())
	}
	reqs = srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Path != "/api/v1/tenants/acme/shared-services/chat/accounts" {
		t.Fatalf("shared-accounts default request=%+v", last)
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "shared-accounts", "--service", "drive", "--output", "table"}, env); code != 0 {
		t.Fatalf("shared-accounts drive code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "drive-alice") || !strings.Contains(out.String(), "Disabled") {
		t.Fatalf("shared-accounts drive out=%s", out.String())
	}
	reqs = srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Path != "/api/v1/tenants/acme/shared-services/drive/accounts" {
		t.Fatalf("shared-accounts drive request=%+v", last)
	}
}

func TestCLIPlatformMeetListCreate(t *testing.T) {
	srv := newPlatformCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "meet", "list", "--output", "table"}, env); code != 0 {
		t.Fatalf("meet list code=%d err=%s", code, errOut.String())
	}
	for _, want := range []string{"ROOM", "JOIN URL", "TITLE", "EXPIRES AT", "mc-abc", "https://meet.acme.home.lab/mc-abc", "Weekly call"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("meet list table missing %q:\n%s", want, out.String())
		}
	}
	reqs := srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodGet || last.Path != "/api/v1/tenants/acme/shared-services/meet/meetings" {
		t.Fatalf("meet list request=%+v", last)
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "meet", "create", "--title", "Team call", "--lobby=false", "--password", "s3cret-room", "--minutes", "90", "--output", "table"}, env); code != 0 {
		t.Fatalf("meet create code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "mc-new") || !strings.Contains(out.String(), "https://meet.acme.home.lab/mc-new") {
		t.Fatalf("meet create out=%s", out.String())
	}
	if strings.Contains(out.String(), "s3cret-room") {
		t.Fatalf("meet create output leaked password: %s", out.String())
	}
	reqs = srv.snapshot()
	last := reqs[len(reqs)-1]
	if last.Method != http.MethodPost || last.Path != "/api/v1/tenants/acme/shared-services/meet/meetings" {
		t.Fatalf("meet create request=%+v", last)
	}
	for _, want := range []string{`"title":"Team call"`, `"lobby":false`, `"password":"s3cret-room"`, `"expiresInMinutes":90`} {
		if !strings.Contains(last.Body, want) {
			t.Fatalf("meet create body missing %q: %s", want, last.Body)
		}
	}

	// Defaults: lobby enabled, 60 minutes, no password field.
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "meet", "create", "--title", "Default call"}, env); code != 0 {
		t.Fatalf("meet create defaults code=%d err=%s", code, errOut.String())
	}
	reqs = srv.snapshot()
	last = reqs[len(reqs)-1]
	for _, want := range []string{`"title":"Default call"`, `"lobby":true`, `"expiresInMinutes":60`} {
		if !strings.Contains(last.Body, want) {
			t.Fatalf("meet create defaults body missing %q: %s", want, last.Body)
		}
	}
	if strings.Contains(last.Body, `"password"`) {
		t.Fatalf("meet create defaults unexpectedly sent password: %s", last.Body)
	}

	// Missing title fails locally without an API call.
	before := len(reqs)
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "meet", "create"}, env); code != 1 || !strings.Contains(errOut.String(), "--title requis") {
		t.Fatalf("meet create missing title code=%d err=%s", code, errOut.String())
	}
	if len(srv.snapshot()) != before {
		t.Fatal("meet create without title made an HTTP call")
	}
}

func TestCLIPlatformJobsListAndRun(t *testing.T) {
	srv := newPlatformCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "jobs", "list", "--output", "table"}, env); code != 0 {
		t.Fatalf("platform jobs list code=%d err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"JOB", "SCOPE", "STATUS", "INTERVAL", "NEXT RUN", "LAST RUN", "directory-sync-shared", "platform", "succeeded", "30", "2026-12-27T10:30:00Z", "2026-12-27T10:29:30Z"} {
		if !strings.Contains(text, want) {
			t.Fatalf("platform jobs list table missing %q:\n%s", want, text)
		}
	}
	reqs := srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodGet || last.Path != "/api/v1/jobs" {
		t.Fatalf("platform jobs list request=%+v", last)
	}
	// Default JSON output preserves definitions and runs.
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "jobs", "list"}, env); code != 0 {
		t.Fatalf("platform jobs list json code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"jobName": "directory-sync-shared"`) || !strings.Contains(out.String(), `"uid": "run-existing"`) {
		t.Fatalf("platform jobs list json=%s", out.String())
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "jobs", "run", "--name", "directory-sync-shared", "--scope", "platform"}, env); code != 0 {
		t.Fatalf("platform jobs run code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"uid": "run-1"`) || !strings.Contains(out.String(), `"status": "queued"`) || !strings.Contains(out.String(), `"trigger": "manual"`) {
		t.Fatalf("platform jobs run out=%s", out.String())
	}
	reqs = srv.snapshot()
	last := reqs[len(reqs)-1]
	if last.Method != http.MethodPost || last.Path != "/api/v1/jobs/directory-sync-shared/run" || !strings.Contains(last.Body, `"scopeKey":"platform"`) {
		t.Fatalf("platform jobs run request=%+v", last)
	}
	// Omitted scope defaults to platform and table output shows UID/status.
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "jobs", "run", "--name", "directory-sync-shared", "--output", "table"}, env); code != 0 {
		t.Fatalf("platform jobs run table code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "UID") || !strings.Contains(out.String(), "STATUS") || !strings.Contains(out.String(), "run-1") || !strings.Contains(out.String(), "queued") {
		t.Fatalf("platform jobs run table=%s", out.String())
	}
	reqs = srv.snapshot()
	last = reqs[len(reqs)-1]
	if !strings.Contains(last.Body, `"scopeKey":"platform"`) {
		t.Fatalf("platform jobs run default scope body=%s", last.Body)
	}
	before := len(reqs)
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "jobs", "run"}, env); code != 1 || !strings.Contains(errOut.String(), "--name requis") {
		t.Fatalf("platform jobs run missing name code=%d err=%s", code, errOut.String())
	}
	if len(srv.snapshot()) != before {
		t.Fatal("platform jobs run without name made an HTTP call")
	}
}

func TestCLIPlatformHealthAndVPNStatus(t *testing.T) {
	srv := newPlatformCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "health", "--output", "table"}, env); code != 0 {
		t.Fatalf("platform health code=%d err=%s", code, errOut.String())
	}
	for _, want := range []string{"COMPONENT", "STATUS", "LATENCY MS", "pki", "ok", "sharedServices", "degraded", "retry"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("platform health table missing %q:\n%s", want, out.String())
		}
	}
	reqs := srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodGet || last.Path != "/api/v1/health" {
		t.Fatalf("platform health request=%+v", last)
	}
	// Default JSON preserves the overall status and timestamp.
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "health"}, env); code != 0 {
		t.Fatalf("platform health json code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"status": "degraded"`) || !strings.Contains(out.String(), `"timestamp": "2026-12-23T10:00:00Z"`) {
		t.Fatalf("platform health json=%s", out.String())
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "vpn", "status", "--output", "table"}, env); code != 0 {
		t.Fatalf("platform vpn status code=%d err=%s", code, errOut.String())
	}
	for _, want := range []string{"CONNECT", "MANAGE OWN", "ACCOUNT STATUS", "PEERS", "PEER MANAGEMENT", "true", "Active", "disponible", "1"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("platform vpn status table missing %q:\n%s", want, out.String())
		}
	}
	reqs = srv.snapshot()
	lastThree := reqs[len(reqs)-3:]
	if lastThree[0].Path != "/api/v1/tenants/acme/shared-services/access" || lastThree[1].Path != "/api/v1/tenants/acme/shared-services/vpn/accounts" || lastThree[2].Path != "/api/v1/tenants/acme/shared-services/vpn/peers" {
		t.Fatalf("platform vpn requests=%+v", lastThree)
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "vpn", "status"}, env); code != 0 {
		t.Fatalf("platform vpn status json code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"peerManagementAvailable": true`) || !strings.Contains(out.String(), `"id": "peer-1"`) {
		t.Fatalf("platform vpn status json=%s", out.String())
	}
	before := len(srv.snapshot())
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "vpn", "peers"}, env); code != 1 || !strings.Contains(errOut.String(), "usage: platform vpn peers list|create|config|revoke") {
		t.Fatalf("platform vpn invalid code=%d err=%s", code, errOut.String())
	}
	if len(srv.snapshot()) != before {
		t.Fatal("invalid vpn command made an HTTP call")
	}
}

func TestCLIPlatformVPNPeersLifecycle(t *testing.T) {
	srv := newPlatformCLITestServer(t)
	env, out, errOut := cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "vpn", "peers", "list", "--output", "table"}, env); code != 0 {
		t.Fatalf("vpn peers list code=%d err=%s", code, errOut.String())
	}
	for _, want := range []string{"PEER", "NAME", "ADDRESS", "PUBLIC KEY", "peer-1", "laptop", "10.66.0.11/32"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("vpn peers list missing %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "PRIVATE") {
		t.Fatalf("vpn peers list leaked key material: %s", out.String())
	}
	reqs := srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodGet || last.Path != "/api/v1/tenants/acme/shared-services/vpn/peers" {
		t.Fatalf("vpn peers list request=%+v", last)
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "vpn", "peers", "create", "--name", "phone", "--expires-at", "2026-12-24T10:00:00Z"}, env); code != 0 {
		t.Fatalf("vpn peers create code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"id": "peer-2"`) || !strings.Contains(out.String(), `"config": "[Interface]\nPrivateKey = PRIVATE_KEY_VALUE\n"`) {
		t.Fatalf("vpn peers create json=%s", out.String())
	}
	reqs = srv.snapshot()
	last := reqs[len(reqs)-1]
	if last.Method != http.MethodPost || last.Path != "/api/v1/tenants/acme/shared-services/vpn/peers" || !strings.Contains(last.Body, `"name":"phone"`) || !strings.Contains(last.Body, `"expiresAt":"2026-12-24T10:00:00Z"`) {
		t.Fatalf("vpn peers create request=%+v", last)
	}

	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "vpn", "peers", "config", "peer-1", "--raw"}, env); code != 0 {
		t.Fatalf("vpn peers config code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "[Interface]") || !strings.Contains(out.String(), "PrivateKey = PEER_PRIVATE_KEY") {
		t.Fatalf("vpn peers config raw=%s", out.String())
	}
	reqs = srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodGet || last.Path != "/api/v1/tenants/acme/shared-services/vpn/peers/peer-1/config" {
		t.Fatalf("vpn peers config request=%+v", last)
	}

	before := len(srv.snapshot())
	env, _, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "vpn", "peers", "revoke", "peer-2"}, env); code != 1 || !strings.Contains(errOut.String(), "--yes requis") {
		t.Fatalf("vpn peers revoke without yes code=%d err=%s", code, errOut.String())
	}
	if len(srv.snapshot()) != before {
		t.Fatal("vpn revoke without --yes made HTTP calls")
	}
	env, out, errOut = cliEnvForServer(t, srv.ts)
	if code := Run([]string{"platform", "vpn", "peers", "revoke", "peer-2", "--yes"}, env); code != 0 {
		t.Fatalf("vpn peers revoke code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"revoked": "peer-2"`) {
		t.Fatalf("vpn peers revoke out=%s", out.String())
	}
	reqs = srv.snapshot()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodDelete || last.Path != "/api/v1/tenants/acme/shared-services/vpn/peers/peer-2" {
		t.Fatalf("vpn peers revoke request=%+v", last)
	}
}
