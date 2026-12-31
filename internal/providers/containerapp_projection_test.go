package providers

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

const containerAppTestImage = "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea"

func setupContainerAppProjection(t *testing.T) (*containerAppProvider, *fakeRuntime, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	sec, _ := secrets.NewService(st, key)
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	vaultUID, _ := domain.NewUID()
	refs := map[string]string{
		"token": "secret://" + vaultUID + "/token",
		"dbpw":  "secret://" + vaultUID + "/dbpw",
	}
	if err := st.CreateResource(ctx, domain.Resource{
		UID: vaultUID, Name: "vault", Provider: "security", Type: "keyvault",
		TenantUID: tu, ProjectUID: pu, GroupUID: gu, SecretRefs: refs,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Put(ctx, tu, gu, refs["token"], []byte("tok-value")); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Put(ctx, tu, gu, refs["dbpw"], []byte("pw-value")); err != nil {
		t.Fatal(err)
	}
	rt := &fakeRuntime{}
	p := &containerAppProvider{rt: rt, sec: sec, st: st, stateDir: dir}
	return p, rt, tu, pu, gu
}

func TestContainerAppPathSecretBecomesBindingEnvSecretStaysEnv(t *testing.T) {
	p, rt, tu, pu, gu := setupContainerAppProjection(t)
	_ = gu
	raw := json.RawMessage(`{"image":"` + containerAppTestImage + `","secrets":[{"name":"token","path":"/run/secrets/token","mode":384},{"name":"dbpw","env":"DB_PW"}]}`)
	r := domain.Resource{
		UID: "ca-proj-1", Name: "orders", Provider: "compute", Type: "container-app",
		TenantUID: tu, ProjectUID: pu, Plan: "small", Spec: raw,
	}
	status, _, _, err := p.Apply(context.Background(), domain.Operation{UID: "op1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("apply status=%+v err=%v", status, err)
	}
	if len(rt.specs) != 1 {
		t.Fatalf("expected 1 runtime spec, got %d", len(rt.specs))
	}
	spec := rt.specs[0]

	// The path secret is a projection binding; its value is never resolved or
	// copied into the spec.
	if len(spec.SecretBindings) != 1 {
		t.Fatalf("bindings=%+v want exactly 1", spec.SecretBindings)
	}
	b := spec.SecretBindings[0]
	if b.Name != "token" || !strings.HasPrefix(b.Ref, "secret://") || b.Path != "run/secrets/token" || b.Mode != 0o600 {
		t.Fatalf("binding=%+v", b)
	}
	if len(spec.Files) != 0 {
		t.Fatalf("path secret must not become a file mount: %+v", spec.Files)
	}
	for _, f := range spec.Files {
		if strings.Contains(f.Content, "tok-value") {
			t.Fatalf("secret value leaked into file mount content")
		}
	}

	// The env secret stays on the Podman type=env path (SecretEnv).
	if spec.SecretEnv["DB_PW"] != "pw-value" {
		t.Fatalf("SecretEnv=%v want DB_PW=pw-value", spec.SecretEnv)
	}
	// The path binding must carry a populated projection identity/endpoints.
	if spec.SecretProjection == nil || spec.SecretProjection.TokenURL == "" || spec.SecretProjection.VaultURL == "" || spec.SecretProjection.ClientID == "" {
		t.Fatalf("projection identity missing for container-app path secret: %+v", spec.SecretProjection)
	}
	if _, ok := spec.SecretEnv["token"]; ok {
		t.Fatalf("path secret must not leak into SecretEnv: %v", spec.SecretEnv)
	}
	for _, b := range spec.SecretBindings {
		if b.Name == "dbpw" {
			t.Fatalf("env secret must not become a binding: %+v", b)
		}
	}
}
