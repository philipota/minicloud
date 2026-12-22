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

type mfaRecorded struct {
	Method, Path, Body string
}

func newMFACLITestServer(t *testing.T) (*httptest.Server, func() []mfaRecorded) {
	t.Helper()
	var mu sync.Mutex
	var reqs []mfaRecorded
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, mfaRecorded{Method: r.Method, Path: r.URL.Path, Body: string(raw)})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/me/mfa" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"principalUid": "u1", "enabled": true, "pending": false, "recoveryCodesRemaining": 8})
		case r.URL.Path == "/api/v1/me/mfa/totp/setup" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"secret": "JBSWY3DPEHPK3PXP", "otpauthUri": "otpauth://totp/MiniCloud:alice?secret=" + "JBSWY3DPEHPK3PXP"})
		case r.URL.Path == "/api/v1/me/mfa/totp/confirm" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": true, "recoveryCodes": []string{"AAAA-BBBB-CCCC-DDDD", "EEEE-FFFF-GGGG-HHHH"}})
		case r.URL.Path == "/api/v1/me/mfa/totp/disable" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": false})
		case r.URL.Path == "/api/v1/me/mfa/recovery-codes/regenerate" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"recoveryCodes": []string{"ZZZZ-YYYY-XXXX-WWWW"}})
		case r.URL.Path == "/api/v1/tenants/acme/directory/users/u2/mfa/reset" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "u2", "enabled": false})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)
	return ts, func() []mfaRecorded {
		mu.Lock()
		defer mu.Unlock()
		return append([]mfaRecorded{}, reqs...)
	}
}

func TestIdentityMFACommands(t *testing.T) {
	ts, recorded := newMFACLITestServer(t)
	env, out, errOut := cliEnvForServer(t, ts)
	if code := Run([]string{"identity", "mfa", "status", "--output", "table"}, env); code != 0 || !strings.Contains(out.String(), "u1") || !strings.Contains(out.String(), "8") {
		t.Fatalf("status code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"identity", "mfa", "setup"}, env); code != 0 || !strings.Contains(out.String(), "JBSWY3DPEHPK3PXP") || !strings.Contains(out.String(), "otpauth://") {
		t.Fatalf("setup code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"identity", "mfa", "confirm", "123456"}, env); code != 0 || !strings.Contains(out.String(), "AAAA-BBBB-CCCC-DDDD") {
		t.Fatalf("confirm code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	env.Stdin = strings.NewReader("password123\n")
	if code := Run([]string{"identity", "mfa", "disable", "--password-stdin"}, env); code != 0 || !strings.Contains(out.String(), `"enabled": false`) {
		t.Fatalf("disable code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	reqs := recorded()
	if reqs[len(reqs)-1].Method != http.MethodPost || reqs[len(reqs)-1].Path != "/api/v1/me/mfa/totp/disable" || !strings.Contains(reqs[len(reqs)-1].Body, "password123") {
		t.Fatalf("disable request=%+v", reqs[len(reqs)-1])
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"identity", "mfa", "recovery", "regenerate", "--code", "654321"}, env); code != 0 || !strings.Contains(out.String(), "ZZZZ-YYYY-XXXX-WWWW") {
		t.Fatalf("recovery code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	env, out, errOut = cliEnvForServer(t, ts)
	if code := Run([]string{"identity", "mfa", "reset", "u2", "--yes"}, env); code != 0 || !strings.Contains(out.String(), `"enabled": false`) {
		t.Fatalf("reset code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	reqs = recorded()
	if !strings.Contains(reqs[len(reqs)-1].Path, "/directory/users/u2/mfa/reset") {
		t.Fatalf("reset request=%+v", reqs[len(reqs)-1])
	}
}
