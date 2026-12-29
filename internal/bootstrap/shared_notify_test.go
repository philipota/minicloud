package bootstrap

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func TestOpenSharedServicesRuntimeResolvesNotifyAdminSecretsFromKeyVault(t *testing.T) {
	clearBootstrapSharedServiceEnv(t)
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
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	if err != nil {
		t.Fatal(err)
	}
	secSvc, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	tenUID, _ := domain.NewUID()
	projUID, _ := domain.NewUID()
	groupUID, _ := domain.NewUID()
	vaultUID, _ := domain.NewUID()
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tenUID, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateProject(ctx, domain.Project{UID: projUID, TenantUID: tenUID, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projUID, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{}
	for name, value := range map[string]string{
		"gotify-admin-password": "gotify-admin-from-keyvault",
		"ntfy-admin-password":   "ntfy-admin-from-keyvault",
	} {
		ref := "secret://" + vaultUID + "/" + name
		if _, err := secSvc.Put(ctx, tenUID, vaultUID, ref, []byte(value)); err != nil {
			t.Fatal(err)
		}
		refs[name] = ref
	}
	vault := domain.Resource{
		UID: vaultUID, ID: "acme/prod/data/security/keyvault/secrets", Name: "secrets",
		Provider: "security", Type: "keyvault", APIVersion: "v1", Tenant: "acme", TenantUID: tenUID,
		Project: "prod", ProjectUID: projUID, ResourceGroup: "data", GroupUID: groupUID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{}`), SecretRefs: refs,
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_GOTIFY_BACKEND_URL", "https://gotify.example.test")
	t.Setenv("MINICLOUD_GOTIFY_ADMIN_USER", "minicloud")
	t.Setenv("MINICLOUD_GOTIFY_ADMIN_PASSWORD_SECRET", "gotify-admin-password")
	t.Setenv("MINICLOUD_NTFY_BACKEND_URL", "https://ntfy.example.test")
	t.Setenv("MINICLOUD_NTFY_ADMIN_USER", "minicloud-admin")
	t.Setenv("MINICLOUD_NTFY_ADMIN_PASSWORD_SECRET", "ntfy-admin-password")

	rt, err := openSharedServicesRuntimeWithStore(ctx, dir, &bootstrapFakeRuntime{}, secSvc, st)
	if err != nil {
		t.Fatalf("open runtime: %v", err)
	}
	if rt == nil || !rt.Configured("gotify") || !rt.Configured("ntfy") {
		t.Fatalf("runtime=%+v", rt)
	}
}
