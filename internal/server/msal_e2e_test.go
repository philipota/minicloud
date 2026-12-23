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

	// Azure parity: the same resource/pod exposes its system-assigned identity
	// and several user-assigned identities simultaneously; real MSAL must obtain
	// a token for the default system identity and each explicit client_id.
	st, id, _ := e.do("PUT", base+"/identity", e.ownerToken, nil, nil)
	if st != 201 || id["type"] != "SystemAssigned" {
		t.Fatalf("enable system identity=%d %v", st, id)
	}
	uaIDs := map[string]string{"principal": id["principalId"].(string)}
	var uaClients []string
	for _, name := range []string{"msal-worker-a", "msal-worker-b"} {
		st, ua, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{"name": name}, nil)
		if st != 201 {
			t.Fatalf("create uai %s=%d %v", name, st, ua)
		}
		uaIDs[ua["clientId"].(string)] = ua["principalId"].(string)
		uaClients = append(uaClients, ua["clientId"].(string))
	}
	st, attached, _ := e.do("PUT", base+"/identity", e.ownerToken, map[string]any{"userAssignedIdentities": []string{"msal-worker-a", "msal-worker-b"}}, nil)
	if st != 201 || len(attached["userAssignedIdentities"].([]any)) != 2 {
		t.Fatalf("attach UAIs alongside system identity=%d %v", st, attached)
	}
	resourceUID := id["resourceUid"].(string)

	t.Run("system-assigned", func(t *testing.T) {
		token, _ := run(t, resourceUID, "")
		st, me, _ := e.do("GET", "/api/v1/me", token, nil, nil)
		if st != 200 || me["kind"] != "managed_identity" || me["uid"] != id["principalId"] {
			t.Fatalf("MSAL system token /me=%d %v", st, me)
		}
	})

	for i, clientID := range uaClients {
		t.Run("user-assigned-"+string(rune('a'+i)), func(t *testing.T) {
			token, gotClientID := run(t, resourceUID, clientID)
			if gotClientID != clientID {
				t.Fatalf("MSAL UAI client_id=%q want %q", gotClientID, clientID)
			}
			st, me, _ := e.do("GET", "/api/v1/me", token, nil, nil)
			if st != 200 || me["kind"] != "managed_identity" || me["uid"] != uaIDs[clientID] {
				t.Fatalf("MSAL UAI token /me=%d %v want uid=%s", st, me, uaIDs[clientID])
			}
		})
	}
}
