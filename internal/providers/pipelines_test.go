package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
)

func TestPipelinesAgentApplyReusesRunnerAndDeprovisionRegistersDelete(t *testing.T) {
	ctx := context.Background()
	_, _, sec, rt, st := setup(t)
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	vaultUID, _ := domain.NewUID()
	vault := domain.Resource{UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"), Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID, Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`), SecretRefs: map[string]string{"admin-pw": "secret://vault/admin-pw"}}
	if _, err := sec.Put(ctx, ten.UID, vaultUID, "secret://vault/admin-pw", []byte("adminpass")); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	var posts, deletes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "admin" || pass != "adminpass" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/actions/runners":
			posts.Add(1)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "uuid": "uuid-7", "token": "runner-value-123"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/admin/actions/runners/7":
			deletes.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	gitUID, _ := domain.NewUID()
	gitRes := domain.Resource{UID: gitUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "dev", "git", "git"), Name: "git", Provider: "dev", Type: "git", APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID, Location: "local", Plan: "small", Spec: json.RawMessage(`{"vault":"secrets","admin":{"username":"admin","passwordSecret":"admin-pw"}}`), Outputs: map[string]any{"internalUrl": server.URL}}
	if err := st.CreateResource(ctx, gitRes); err != nil {
		t.Fatal(err)
	}
	agentSpec, _ := json.Marshal(map[string]any{"git": "git", "labels": []string{"linux", "podman", "paas"}, "capacity": 2})
	agent := domain.Resource{UID: "uid-agent-1", ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "pipelines", "agent", "agent"), Name: "agent", Provider: "pipelines", Type: "agent", APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID, Location: "local", Plan: "small", Spec: agentSpec}
	prov := &pipelinesAgentProvider{rt: rt, sec: sec, st: st, stateDir: t.TempDir()}
	status, outputs, refs, err := prov.Apply(ctx, domain.Operation{UID: "op-agent"}, agent)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("apply status=%+v err=%v", status, err)
	}
	if posts.Load() != 1 || outputs["runnerId"] != int64(7) || refs["runnerToken"] == "" || refs["runnerUUID"] == "" {
		t.Fatalf("posts=%d outputs=%v refs=%v", posts.Load(), outputs, refs)
	}
	last := rt.specs[len(rt.specs)-1]
	if last.Image != images.ForgejoRunner13 || !last.DisableIdentitySidecar || len(last.Args) != 3 {
		t.Fatalf("runtime spec=%+v", last)
	}
	var cfg string
	for _, f := range last.Files {
		if f.Path == "/etc/runner/config.yaml" {
			cfg = f.Content
			if f.Mode != 0o600 {
				t.Fatalf("config mode=%#o", f.Mode)
			}
		}
	}
	if !strings.Contains(cfg, "capacity: 2") || !strings.Contains(cfg, "uuid-7") || !strings.Contains(cfg, "runner-value-123") {
		t.Fatalf("config=%s", cfg)
	}
	rawOutputs, _ := json.Marshal(outputs)
	if strings.Contains(string(rawOutputs), "runner-value-123") {
		t.Fatalf("runner token leaked in outputs: %s", rawOutputs)
	}
	// Re-apply with persisted outputs/refs must reuse the registration.
	agent.Outputs = outputs
	agent.SecretRefs = refs
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-agent-2"}, agent); err != nil {
		t.Fatal(err)
	}
	if posts.Load() != 1 {
		t.Fatalf("runner re-registered on re-apply: posts=%d", posts.Load())
	}
	if err := prov.Deprovision(ctx, agent); err != nil || deletes.Load() != 1 {
		t.Fatalf("deprovision err=%v deletes=%d", err, deletes.Load())
	}
}
