package providers

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

const rotationTestImage = "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea"

func newRotationTestProvider(rt *fakeRuntime, sec *secrets.Service, st *store.Store, secretEnvNames map[string]string) *simpleProvider {
	return &simpleProvider{
		rt: rt, sec: sec, st: st,
		typ:            catalog.ResourceType{Provider: "db", Kind: "postgresql"},
		image:          rotationTestImage,
		port:           cloudruntime.Port{Name: "svc", ContainerPort: 80, Protocol: "tcp"},
		volume:         cloudruntime.Volume{Name: "data", ContainerPath: "/data"},
		plans:          []catalog.Plan{{Name: "small"}},
		secretEnvNames: secretEnvNames,
	}
}

func rotationOrg(t *testing.T, ctx context.Context, st *store.Store) (tenantUID, projectUID, groupUID string) {
	t.Helper()
	tenants, _ := st.ListTenants(ctx)
	if len(tenants) == 0 {
		t.Fatal("no tenant")
	}
	projs, _ := st.ListProjects(ctx, tenants[0].UID)
	grps, _ := st.ListResourceGroups(ctx, projs[0].UID)
	return tenants[0].UID, projs[0].UID, grps[0].UID
}

// TestRotationFileReloadProviderDoesNotRestart verifies that rotating a
// vault-referenced file secret on a file-reload-only resource does not re-apply
// (and therefore never restarts) the workload: the secret-sync sidecar picks up
// the new value without a restart, and the binding stays unpinned.
func TestRotationFileReloadProviderDoesNotRestart(t *testing.T) {
	_, _, sec, rt, st := setup(t)
	ctx := context.Background()
	ten, proj, grp := rotationOrg(t, ctx, st)
	vaultUID, _ := domain.NewUID()
	if _, err := sec.Put(ctx, ten, vaultUID, "secret://"+vaultUID+"/cert", []byte("CERT-OLD")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{UID: vaultUID, Name: "secrets", Provider: "security", Type: "keyvault", TenantUID: ten, ProjectUID: proj, GroupUID: grp, SecretRefs: map[string]string{"cert": "secret://" + vaultUID + "/cert"}}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	p := newRotationTestProvider(rt, sec, st, nil)
	spec, _ := json.Marshal(map[string]any{"vault": "secrets", "secrets": []map[string]any{{"name": "cert", "path": "/etc/cert.pem", "mode": 384}}})
	r := domain.Resource{UID: "uid-rotation", Name: "demo", Provider: "dev", Type: "demo", TenantUID: ten, ProjectUID: proj, GroupUID: grp, Plan: "small", Spec: spec}
	if _, _, _, err := p.Apply(ctx, domain.Operation{UID: "op-apply"}, r); err != nil {
		t.Fatal(err)
	}
	// Rotate the vault file secret for real, then rotate the dependent.
	if _, err := sec.Rotate(ctx, ten, "secret://"+vaultUID+"/cert", []byte("CERT-NEW")); err != nil {
		t.Fatal(err)
	}
	before := len(rt.specs)
	status, outputs, _, err := p.ActionWithParams(ctx, domain.Operation{UID: "op-rot"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatalf("rotate-secret file-reload: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != before {
		t.Fatalf("file-reload rotation re-applied: specs before=%d after=%d", before, len(rt.specs))
	}
	if v, ok := outputs[resources.RotationRestartKey].(bool); ok && v {
		t.Fatalf("file-reload rotation requested a restart: %+v", outputs)
	}
}

// TestRotationEnvProviderRestartsOnce verifies that rotating an env-only secret
// commits the server-side rotation and re-applies the workload exactly once
// (one restart), with the new value available in KeyVault.
func TestRotationEnvProviderRestartsOnce(t *testing.T) {
	_, _, sec, rt, _ := setup(t)
	p := newRotationTestProvider(rt, sec, nil, map[string]string{"password": "POSTGRES_PASSWORD"})
	r := domain.Resource{UID: "uid-rotation", Name: "demo", Provider: "dev", Type: "demo", TenantUID: "t1", Plan: "small"}
	before := len(rt.specs)
	status, outputs, refs, err := p.ActionWithParams(context.Background(), domain.Operation{UID: "op-rot"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatalf("rotate-secret env: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != before+1 {
		t.Fatalf("env rotation must re-apply exactly once: specs before=%d after=%d", before, len(rt.specs))
	}
	if v, ok := outputs[resources.RotationRestartKey].(bool); !ok || !v {
		t.Fatalf("env rotation restart marker missing: %+v", outputs)
	}
	ref := refs["password"]
	if ref == "" {
		t.Fatalf("password ref missing: %v", refs)
	}
	if _, err := sec.Reveal(context.Background(), "t1", ref); err != nil {
		t.Fatalf("rotated secret not stored: %v", err)
	}
}

// TestRotationVaultEnvBindingRestarts verifies a vault-referenced env binding
// (common.Secrets with env -> Podman type=env) requires a restart and re-reads
// the rotated vault value on apply.
func TestRotationVaultEnvBindingRestarts(t *testing.T) {
	_, _, sec, rt, st := setup(t)
	ctx := context.Background()
	ten, proj, grp := rotationOrg(t, ctx, st)
	vaultUID, _ := domain.NewUID()
	if _, err := sec.Put(ctx, ten, vaultUID, "secret://"+vaultUID+"/db-password", []byte("old")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{UID: vaultUID, Name: "secrets", Provider: "security", Type: "keyvault", TenantUID: ten, ProjectUID: proj, GroupUID: grp, SecretRefs: map[string]string{"db-password": "secret://" + vaultUID + "/db-password"}}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	p := newRotationTestProvider(rt, sec, st, nil)
	spec, _ := json.Marshal(map[string]any{"vault": "secrets", "secrets": []map[string]any{{"name": "db-password", "env": "DB_PASSWORD"}}})
	r := domain.Resource{UID: "uid-rot-env", Name: "demo", Provider: "dev", Type: "demo", TenantUID: ten, ProjectUID: proj, GroupUID: grp, Plan: "small", Spec: spec}
	if _, _, _, err := p.Apply(ctx, domain.Operation{UID: "op-apply"}, r); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Rotate(ctx, ten, "secret://"+vaultUID+"/db-password", []byte("new")); err != nil {
		t.Fatal(err)
	}
	before := len(rt.specs)
	status, outputs, _, err := p.ActionWithParams(ctx, domain.Operation{UID: "op-rot"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != before+1 {
		t.Fatalf("vault env rotation must re-apply exactly once: before=%d after=%d", before, len(rt.specs))
	}
	if v, ok := outputs[resources.RotationRestartKey].(bool); !ok || !v {
		t.Fatalf("vault env restart marker missing: %+v", outputs)
	}
	last := rt.specs[len(rt.specs)-1]
	if last.SecretEnv["DB_PASSWORD"] != "new" {
		t.Fatalf("vault env value not refreshed: %+v", last.SecretEnv)
	}
}

// TestRotationFailureKeepsOldVersionAndNoRestart verifies that a failed
// server-side rotation keeps the previous secret version and never re-applies
// the workload.
func TestRotationFailureKeepsOldVersionAndNoRestart(t *testing.T) {
	_, _, sec, rt, _ := setup(t)
	p := newRotationTestProvider(rt, sec, nil, map[string]string{"password": "POSTGRES_PASSWORD"})
	ctx := context.Background()
	oldRef := "secret://uid-rotation/password"
	if _, err := sec.Put(ctx, "t1", "uid-rotation", oldRef, []byte("old-value")); err != nil {
		t.Fatal(err)
	}
	r := domain.Resource{UID: "uid-rotation", Name: "demo", Provider: "dev", Type: "demo", TenantUID: "t1", Plan: "small", SecretRefs: map[string]string{"password": "secret://uid-rotation/missing"}}
	before := len(rt.specs)
	_, _, _, err := p.ActionWithParams(ctx, domain.Operation{UID: "op-rot"}, r, "rotate-secret", nil)
	if err == nil {
		t.Fatal("expected rotation failure to be reported")
	}
	if len(rt.specs) != before {
		t.Fatalf("failed rotation re-applied: specs before=%d after=%d", before, len(rt.specs))
	}
	plain, err := sec.Reveal(ctx, "t1", oldRef)
	if err != nil || string(plain) != "old-value" {
		t.Fatalf("old version not preserved: %q err=%v", plain, err)
	}
}
