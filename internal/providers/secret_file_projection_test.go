package providers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

// assertPasswordFileProjection is the shared assertion for a migrated provider:
// the generated admin password is delivered as a SecretBinding (never a Podman
// env secret) and the image entrypoint points at the projected file through the
// <NAME>_FILE variable.
func assertPasswordFileProjection(t *testing.T, spec cloudruntime.ServiceSpec, fileEnvVar, wantReloadMode string) {
	t.Helper()
	if len(spec.SecretBindings) != 1 {
		t.Fatalf("bindings=%+v want exactly 1", spec.SecretBindings)
	}
	b := spec.SecretBindings[0]
	if b.Name != "password" || b.Path != "password" || b.ReloadMode != wantReloadMode || b.Mode != 0o600 || !strings.HasPrefix(b.Ref, "secret://") {
		t.Fatalf("binding=%+v", b)
	}
	for _, sc := range spec.Sidecars {
		if len(sc.SecretBindings) != 0 {
			t.Fatalf("sidecar %s must not carry the generated binding: %+v", sc.Name, sc.SecretBindings)
		}
	}
	if _, ok := spec.SecretEnv["POSTGRES_PASSWORD"]; ok {
		t.Fatalf("generated password must not be an env secret: %+v", spec.SecretEnv)
	}
	if len(spec.SecretEnv) != 0 {
		t.Fatalf("migrated provider must not inject any env secret: %+v", spec.SecretEnv)
	}
	if got := spec.Env[fileEnvVar]; got != cloudruntime.SecretProjectionMount+"/password" {
		t.Fatalf("%s=%q want %q", fileEnvVar, got, cloudruntime.SecretProjectionMount+"/password")
	}
	// The projection identity and endpoints must be populated so the secret-sync
	// sidecar can authenticate and fetch the binding.
	if spec.SecretProjection == nil {
		t.Fatalf("projection identity missing for file binding")
	}
	if spec.SecretProjection.TokenURL == "" || spec.SecretProjection.VaultURL == "" || spec.SecretProjection.ClientID == "" {
		t.Fatalf("projection incomplete: %+v", spec.SecretProjection)
	}
}

func TestSQLPostgreSQLUsesSecretFileProjection(t *testing.T) {
	_, rsvc, _, rt, _ := setup(t)
	prov, ok := rsvc.Provider("sql", "postgresql")
	if !ok {
		t.Fatal("sql/postgresql provider missing")
	}
	uid, _ := domain.NewUID()
	r := domain.Resource{UID: uid, Name: "orders", Provider: "sql", Type: "postgresql", TenantUID: "t1", Plan: "small", Spec: json.RawMessage(`{"storageGb":10}`)}
	if _, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-sql-proj"}, r); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertPasswordFileProjection(t, rt.specs[len(rt.specs)-1], "POSTGRES_PASSWORD_FILE", "container-restart")
}

func TestSQLMariaDBUsesSecretFileProjection(t *testing.T) {
	_, rsvc, _, rt, _ := setup(t)
	prov, ok := rsvc.Provider("sql", "mariadb")
	if !ok {
		t.Fatal("sql/mariadb provider missing")
	}
	uid, _ := domain.NewUID()
	r := domain.Resource{UID: uid, Name: "shop", Provider: "sql", Type: "mariadb", TenantUID: "t1", Plan: "small", Spec: json.RawMessage(`{"storageGb":10}`)}
	if _, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-mariadb-proj"}, r); err != nil {
		t.Fatalf("apply: %v", err)
	}
	last := rt.specs[len(rt.specs)-1]
	if len(last.SecretBindings) != 1 {
		t.Fatalf("bindings=%+v want exactly 1", last.SecretBindings)
	}
	b := last.SecretBindings[0]
	if b.Name != "password" || b.Path != "password" || b.ReloadMode != "container-restart" || b.Mode != 0o600 || !strings.HasPrefix(b.Ref, "secret://") {
		t.Fatalf("binding=%+v", b)
	}
	if len(last.SecretEnv) != 0 {
		t.Fatalf("migrated provider must not inject any env secret: %+v", last.SecretEnv)
	}
	if got := last.Env["MARIADB_ROOT_PASSWORD_FILE"]; got != cloudruntime.SecretProjectionMount+"/password" {
		t.Fatalf("MARIADB_ROOT_PASSWORD_FILE=%q", got)
	}
}

func TestMinIOUsesSecretFileProjection(t *testing.T) {
	_, rsvc, _, rt, _ := setup(t)
	prov, ok := rsvc.Provider("storage", "object")
	if !ok {
		t.Fatal("storage/object provider missing")
	}
	uid, _ := domain.NewUID()
	r := domain.Resource{UID: uid, Name: "buckets", Provider: "storage", Type: "object", TenantUID: "t1", Plan: "small", Spec: json.RawMessage(`{"storageGb":50}`)}
	if _, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-minio-proj"}, r); err != nil {
		t.Fatalf("apply: %v", err)
	}
	last := rt.specs[len(rt.specs)-1]
	if len(last.SecretBindings) != 1 {
		t.Fatalf("bindings=%+v want exactly 1", last.SecretBindings)
	}
	b := last.SecretBindings[0]
	if b.Name != "password" || b.Path != "password" || b.ReloadMode != "container-restart" || b.Mode != 0o600 || !strings.HasPrefix(b.Ref, "secret://") {
		t.Fatalf("binding=%+v", b)
	}
	if len(last.SecretEnv) != 0 {
		t.Fatalf("migrated provider must not inject any env secret: %+v", last.SecretEnv)
	}
	if got := last.Env["MINIO_ROOT_PASSWORD_FILE"]; got != cloudruntime.SecretProjectionMount+"/password" {
		t.Fatalf("MINIO_ROOT_PASSWORD_FILE=%q", got)
	}
}

func newRotationFileTestProvider(rt *fakeRuntime, sec *secrets.Service, st *store.Store, typ catalog.ResourceType, secretFileNames map[string]secretFileDecl) *simpleProvider {
	return &simpleProvider{
		rt: rt, sec: sec, st: st,
		typ:             typ,
		image:           rotationTestImage,
		port:            cloudruntime.Port{Name: "svc", ContainerPort: 80, Protocol: "tcp"},
		volume:          cloudruntime.Volume{Name: "data", ContainerPath: "/data"},
		plans:           []catalog.Plan{{Name: "small"}},
		secretFileNames: secretFileNames,
	}
}

// TestRotationFileProjectedSecretWithoutRestart verifies that rotating a
// generated file-projected secret with reloadMode file-reload does not re-apply
// (and therefore never restarts) the workload: the secret-sync sidecar projects
// the new version and the application rereads it without a restart.
func TestRotationFileProjectedSecretWithoutRestart(t *testing.T) {
	_, _, sec, rt, _ := setup(t)
	p := newRotationFileTestProvider(rt, sec, nil, catalog.ResourceType{Provider: "sql", Kind: "postgresql"}, map[string]secretFileDecl{
		"password": {Env: "POSTGRES_PASSWORD_FILE", Path: "password"},
	})
	r := domain.Resource{UID: "uid-rot-file", Name: "demo", Provider: "sql", Type: "postgresql", TenantUID: "t1", Plan: "small"}
	before := len(rt.specs)
	status, outputs, _, err := p.ActionWithParams(context.Background(), domain.Operation{UID: "op-rot"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatalf("rotate-secret file-reload: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != before {
		t.Fatalf("file-reload rotation re-applied: before=%d after=%d", before, len(rt.specs))
	}
	if v, ok := outputs[resources.RotationRestartKey].(bool); ok && v {
		t.Fatalf("file-reload rotation requested a restart: %+v", outputs)
	}
	// The generated secret was still rotated server-side.
	if _, err := sec.Reveal(context.Background(), "t1", "secret://uid-rot-file/password"); err != nil {
		t.Fatalf("rotated file secret not stored: %v", err)
	}
}

// TestRotationFileProjectedSecretRestarts verifies that a generated file
// secret whose image reads it only at startup (reloadMode container-restart)
// still re-applies the workload exactly once on rotation, preserving the
// env-only restart semantics for startup-only readers.
func TestRotationFileProjectedSecretRestarts(t *testing.T) {
	_, _, sec, rt, _ := setup(t)
	p := newRotationFileTestProvider(rt, sec, nil, catalog.ResourceType{Provider: "storage", Kind: "object"}, map[string]secretFileDecl{
		"password": {Env: "MINIO_ROOT_PASSWORD_FILE", Path: "password", Restart: true},
	})
	r := domain.Resource{UID: "uid-rot-file-restart", Name: "demo", Provider: "storage", Type: "object", TenantUID: "t1", Plan: "small"}
	before := len(rt.specs)
	status, outputs, _, err := p.ActionWithParams(context.Background(), domain.Operation{UID: "op-rot"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatalf("rotate-secret container-restart: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != before+1 {
		t.Fatalf("container-restart rotation must re-apply exactly once: before=%d after=%d", before, len(rt.specs))
	}
	if v, ok := outputs[resources.RotationRestartKey].(bool); !ok || !v {
		t.Fatalf("container-restart restart marker missing: %+v", outputs)
	}
}

// TestRotationFileProjectedSecretByNameRestarts verifies the named rotation
// path: rotating a specific file-projected secret (container-restart) re-applies
// the workload exactly once, marks the restart, and stores the new value
// server-side without leaking it into outputs or the runtime spec.
func TestRotationFileProjectedSecretByNameRestarts(t *testing.T) {
	_, _, sec, rt, _ := setup(t)
	p := newRotationFileTestProvider(rt, sec, nil, catalog.ResourceType{Provider: "storage", Kind: "object"}, map[string]secretFileDecl{
		"password": {Env: "MINIO_ROOT_PASSWORD_FILE", Path: "password", Restart: true},
	})
	r := domain.Resource{UID: "uid-rot-file-name", Name: "demo", Provider: "storage", Type: "object", TenantUID: "t1", Plan: "small"}
	before := len(rt.specs)
	status, outputs, _, err := p.ActionWithParams(context.Background(), domain.Operation{UID: "op-rot-name"}, r, "rotate-secret", map[string]any{"name": "password"})
	if err != nil {
		t.Fatalf("named rotate-secret: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != before+1 {
		t.Fatalf("named container-restart rotation must re-apply once: before=%d after=%d", before, len(rt.specs))
	}
	if v, ok := outputs[resources.RotationRestartKey].(bool); !ok || !v {
		t.Fatalf("restart marker missing: %+v", outputs)
	}
	if got, _ := outputs[resources.RotationSecretKey].(string); got != "password" {
		t.Fatalf("RotationSecretKey=%q want the secret name, never a value", got)
	}
	plain, err := sec.Reveal(context.Background(), "t1", "secret://uid-rot-file-name/password")
	if err != nil {
		t.Fatalf("rotated file secret not stored: %v", err)
	}
	rawSpec, _ := json.Marshal(rt.specs[len(rt.specs)-1])
	if len(plain) > 0 && strings.Contains(string(rawSpec), string(plain)) {
		t.Fatalf("rotated secret value leaked into runtime spec")
	}
}

// TestStorageObjectRotationRestarts is the per-component rotation test: the
// real storage/object provider (s3Provider -> simpleProvider) delivers the root
// password as a container-restart file binding, so rotate-secret re-applies the
// workload exactly once and marks the restart, without leaking the value.
func TestStorageObjectRotationRestarts(t *testing.T) {
	_, rsvc, sec, rt, _ := setup(t)
	prov, ok := rsvc.Provider("storage", "object")
	if !ok {
		t.Fatal("storage/object provider missing")
	}
	uid, _ := domain.NewUID()
	r := domain.Resource{UID: uid, Name: "buckets", Provider: "storage", Type: "object", TenantUID: "t1", Plan: "small", Spec: json.RawMessage(`{"storageGb":50}`)}
	_, out, refs, err := prov.Apply(context.Background(), domain.Operation{UID: "op-minio-apply"}, r)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	r.Outputs = out
	r.SecretRefs = refs
	plainBefore, err := sec.Reveal(context.Background(), "t1", refs["password"])
	if err != nil {
		t.Fatalf("reveal before rotate: %v", err)
	}
	before := len(rt.specs)
	status, outputs, _, err := prov.(resources.ParamActioner).ActionWithParams(context.Background(), domain.Operation{UID: "op-minio-rot"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatalf("rotate-secret: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != before+1 {
		t.Fatalf("rotation must re-apply exactly once: before=%d after=%d", before, len(rt.specs))
	}
	if v, ok := outputs[resources.RotationRestartKey].(bool); !ok || !v {
		t.Fatalf("restart marker missing: %+v", outputs)
	}
	last := rt.specs[len(rt.specs)-1]
	rawSpec, _ := json.Marshal(last)
	if len(plainBefore) > 0 && strings.Contains(string(rawSpec), string(plainBefore)) {
		t.Fatalf("secret value leaked into runtime spec")
	}
}
