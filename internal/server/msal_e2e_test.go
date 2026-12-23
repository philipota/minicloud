package server

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	msipkg "github.com/philipota/minicloud/internal/msi"
)

func msalPythonBinary(t *testing.T) string {
	t.Helper()
	bin := strings.TrimSpace(os.Getenv("MINICLOUD_TEST_PYTHON"))
	if bin == "" {
		bin = "python3"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		if os.Getenv("MINICLOUD_REQUIRE_MSAL") == "1" {
			t.Fatalf("python/msal requis pour le test E2E MSAL: %v", err)
		}
		t.Skipf("python3 introuvable, test E2E MSAL ignoré: %v", err)
	}
	check := exec.CommandContext(context.Background(), path, "-c", "import msal, requests; assert hasattr(msal, 'ManagedIdentityClient')")
	if out, err := check.CombinedOutput(); err != nil {
		if os.Getenv("MINICLOUD_REQUIRE_MSAL") == "1" {
			t.Fatalf("MSAL Python >= 1.29 requis pour le test E2E: %v: %s", err, strings.TrimSpace(string(out)))
		}
		t.Skipf("MSAL Python >= 1.29 absent, test E2E MSAL ignoré: %v", err)
	}
	return path
}

func TestMSALPythonManagedIdentityEndToEnd(t *testing.T) {
	python := msalPythonBinary(t)
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "msal_managed_identity_probe.py"))
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	if st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil); st != 202 {
		t.Fatalf("resource=%d %v", st, body)
	}

	run := func(t *testing.T, resourceUID, clientID string) (string, string) {
		t.Helper()
		sidecar := newMSISidecar(t, e, resourceUID)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, python, script)
		env := append(os.Environ(),
			"IDENTITY_ENDPOINT="+sidecar.URL+"/msi/token",
			"IDENTITY_HEADER="+msipkg.SidecarIdentityHeader,
			"MSI_ENDPOINT="+sidecar.URL+"/msi/token",
			"MSI_SECRET="+msipkg.SidecarIdentityHeader,
			"AZURE_POD_IDENTITY_AUTHORITY_HOST="+sidecar.URL,
			"MINICLOUD_RESOURCE=api://minicloud/all",
		)
		if clientID != "" {
			env = append(env, "MINICLOUD_CLIENT_ID="+clientID)
		} else {
			env = append(env, "MINICLOUD_CLIENT_ID=")
		}
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				t.Fatalf("MSAL Python probe failed: %v: %s", err, strings.TrimSpace(string(ee.Stderr)))
			}
			t.Fatalf("MSAL Python probe failed: %v", err)
		}
		var result struct {
			AccessToken string `json:"access_token"`
			TokenType   string `json:"token_type"`
			ClientID    string `json:"client_id"`
		}
		if err := json.Unmarshal(out, &result); err != nil {
			t.Fatalf("MSAL Python output invalid: %v", err)
		}
		if result.AccessToken == "" || result.TokenType != "Bearer" {
			t.Fatalf("MSAL Python token missing: %+v", result)
		}
		if clientID != "" && result.ClientID != clientID {
			t.Fatalf("MSAL Python client_id=%q want %q", result.ClientID, clientID)
		}
		return result.AccessToken, result.ClientID
	}

	t.Run("system-assigned", func(t *testing.T) {
		st, id, _ := e.do("PUT", base+"/identity", e.ownerToken, nil, nil)
		if st != 201 {
			t.Fatalf("enable system identity=%d %v", st, id)
		}
		token, _ := run(t, id["resourceUid"].(string), "")
		st, me, _ := e.do("GET", "/api/v1/me", token, nil, nil)
		if st != 200 || me["kind"] != "managed_identity" || me["uid"] != id["principalId"] {
			t.Fatalf("MSAL system token /me=%d %v", st, me)
		}
		// Delete system identity and prepare a user-assigned identity.
		if st, _, _ := e.do("DELETE", base+"/identity", e.ownerToken, nil, nil); st != 204 {
			t.Fatalf("delete system identity=%d", st)
		}
	})

	t.Run("user-assigned", func(t *testing.T) {
		st, ua, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{"name": "msal-worker"}, nil)
		if st != 201 {
			t.Fatalf("create uai=%d %v", st, ua)
		}
		st, id, _ := e.do("PUT", base+"/identity", e.ownerToken, map[string]any{"userAssignedIdentities": []string{"msal-worker"}}, nil)
		if st != 201 || id["type"] != "UserAssigned" {
			t.Fatalf("attach uai=%d %v", st, id)
		}
		token, clientID := run(t, id["resourceUid"].(string), ua["clientId"].(string))
		if clientID != ua["clientId"].(string) {
			t.Fatalf("MSAL UAI client_id=%q want %q", clientID, ua["clientId"])
		}
		st, me, _ := e.do("GET", "/api/v1/me", token, nil, nil)
		if st != 200 || me["kind"] != "managed_identity" || me["uid"] != ua["principalId"] {
			t.Fatalf("MSAL UAI token /me=%d %v", st, me)
		}
	})
}
