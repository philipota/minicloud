package bootstrap

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/sharedservices"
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

func TestResolveSharedServiceSecretRefsResolvesExplicitRefs(t *testing.T) {
	ctx := context.Background()
	fake := &bootstrapFakeSecrets{values: map[string][]byte{
		"secret://platform/chat/backend-token": []byte("resolved-chat-token"),
		"secret://platform/meet/jwt-secret":    []byte("resolved-jwt"),
		"secret://platform/vpn/backend-token":  []byte("resolved-vpn-token"),
	}}
	cfg := sharedservices.RuntimeConfig{
		Chat: sharedservices.ChatConfig{HTTP: sharedservices.HTTPOptions{BaseURL: "https://chat.example.test", BearerToken: "secret://platform/chat/backend-token"}},
		Meet: sharedservices.MeetConfig{HTTP: sharedservices.HTTPOptions{BaseURL: "https://meet.example.test"}, JWTSecret: "secret://platform/meet/jwt-secret"},
		VPN:  sharedservices.VPNConfig{HTTP: sharedservices.HTTPOptions{BaseURL: "https://vpn.example.test", BearerToken: "secret://platform/vpn/backend-token"}},
	}
	if err := resolveSharedServiceSecretRefs(ctx, &cfg, nil, fake); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if cfg.Chat.HTTP.BearerToken != "resolved-chat-token" {
		t.Fatalf("chat bearer=%q", cfg.Chat.HTTP.BearerToken)
	}
	if cfg.Meet.JWTSecret != "resolved-jwt" {
		t.Fatalf("meet jwt=%q", cfg.Meet.JWTSecret)
	}
	if cfg.VPN.HTTP.BearerToken != "resolved-vpn-token" {
		t.Fatalf("vpn bearer=%q", cfg.VPN.HTTP.BearerToken)
	}
}

func TestResolveSharedServiceSecretRefsLeavesLiteralsAndBareNamesUntouched(t *testing.T) {
	ctx := context.Background()
	fake := &bootstrapFakeSecrets{values: map[string][]byte{}}
	cfg := sharedservices.RuntimeConfig{
		Chat: sharedservices.ChatConfig{HTTP: sharedservices.HTTPOptions{BaseURL: "https://chat.example.test", BearerToken: "literal-token-value"}},
		Meet: sharedservices.MeetConfig{HTTP: sharedservices.HTTPOptions{BaseURL: "https://meet.example.test"}, JWTSecret: "bare-secret-name"},
	}
	if err := resolveSharedServiceSecretRefs(ctx, &cfg, nil, fake); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	// Neither a literal token nor a bare secret name is scanned or rewritten:
	// no cross-tenant name ambiguity is ever introduced.
	if cfg.Chat.HTTP.BearerToken != "literal-token-value" {
		t.Fatalf("literal token changed=%q", cfg.Chat.HTTP.BearerToken)
	}
	if cfg.Meet.JWTSecret != "bare-secret-name" {
		t.Fatalf("bare name changed=%q", cfg.Meet.JWTSecret)
	}
}

func TestResolveExplicitSecretRefErrorsWithoutSecretValue(t *testing.T) {
	ctx := context.Background()
	fake := &bootstrapFakeSecrets{values: map[string][]byte{}}
	if _, err := resolveExplicitSecretRef(ctx, "secret://platform/chat/missing", nil, fake); err == nil {
		t.Fatal("expected missing explicit ref to fail")
	}
	if got, err := resolveExplicitSecretRef(ctx, "not-a-ref", nil, fake); err != nil || got != "not-a-ref" {
		t.Fatalf("non-ref passthrough got=%q err=%v", got, err)
	}
}

type bootstrapBrokerProvider struct{}

func (bootstrapBrokerProvider) PlanUpdate(domain.Resource, domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}
func (bootstrapBrokerProvider) Apply(context.Context, domain.Operation, domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, map[string]any{}, map[string]string{}, nil
}
func (bootstrapBrokerProvider) OpenMessagingArtemisConsoleAdmin(context.Context, domain.Resource) (providers.MessagingArtemisConsoleAdmin, error) {
	return nil, providers.ErrMessagingArtemisUnavailable
}

func TestOpenSharedServicesRuntimeWiresBrokerAdapterWithNarrowSecretStore(t *testing.T) {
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
	al := audit.NewLogger(st)
	rsvc := resources.NewService(st, catalog.NewRegistry(), operations.NewManager(st, al), al, quota.NewService(st))
	rsvc.RegisterProvider("messaging", "broker", bootstrapBrokerProvider{})
	fakeSecrets := &bootstrapFakeSecrets{values: map[string][]byte{}}

	rt, err := openSharedServicesRuntimeWithStoreAndConfig(ctx, dir, &bootstrapFakeRuntime{}, fakeSecrets, st, rsvc, "", "")
	if err != nil {
		t.Fatalf("open runtime: %v", err)
	}
	if rt == nil || !rt.Configured(sharedservices.ServiceBroker) {
		t.Fatalf("broker adapter not wired via narrow secret store: %+v", rt)
	}
}
