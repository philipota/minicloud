package resources

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/store"
)

func TestSpecValidationCompiledAndFieldError(t *testing.T) {
	rt := catalog.ResourceType{
		Provider: "sql", Kind: "postgresql", Name: "PostgreSQL",
		SpecSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"storageGb":{"type":"integer","minimum":1},"exposure":{"type":"string"}}}`),
	}
	if err := ValidateSpec(rt, json.RawMessage(`{"storageGb":10,"exposure":"private"}`)); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}
	err := ValidateSpec(rt, json.RawMessage(`{"storageGb":10,"bogusProperty":true}`))
	if err == nil || !strings.Contains(err.Error(), "bogusProperty") {
		t.Fatalf("unknown property error=%v, want field name", err)
	}
	if err := ValidateSpec(catalog.ResourceType{Provider: "db", Kind: "legacy"}, json.RawMessage(`{"anything":1}`)); err != nil {
		t.Fatalf("type without schema must skip validation: %v", err)
	}
}

func TestSpecReferencesSecretCoversServiceSpecificFields(t *testing.T) {
	cases := []struct {
		spec, secret string
		want         bool
	}{
		{`{"admin":{"passwordSecret":"forgejo-admin-password"}}`, "forgejo-admin-password", true},
		{`{"oidc":{"clientSecretSecret":"forgejo-client-secret"}}`, "forgejo-client-secret", true},
		{`{"users":[{"name":"app","passwordSecret":"db-password"}]}`, "db-password", true},
		{`{"clients":[{"name":"mqtt","passwordSecret":"mqtt-secret"}]}`, "mqtt-secret", true},
		{`{"secrets":[{"name":"api-token"}]}`, "api-token", true},
		{`{"secrets":[{"name":"api-token"}]}`, "other-secret", false},
	}
	for _, tc := range cases {
		if got := specReferencesSecret(json.RawMessage(tc.spec), tc.secret); got != tc.want {
			// Function is exercised through reconcile too; keep helper accessible.
			if tc.want {
				t.Fatalf("spec %s should reference secret %q", tc.spec, tc.secret)
			}
			t.Fatalf("spec %s should not reference secret %q", tc.spec, tc.secret)
		}
	}
}

func TestSpecValidationServiceCreateUpdateLegacyReadDelete(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"})
	al := audit.NewLogger(st)
	om := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	if err := cat.Register(catalog.ResourceType{
		Provider: "sql", Kind: "postgresql", Name: "PostgreSQL",
		Plans:      []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}},
		SpecSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"storageGb":{"type":"integer","minimum":1},"image":{"type":"string"}}}`),
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, cat, om, al, quota.NewService(st))
	svc.RegisterProvider("sql", "postgresql", &fakeProvider{})

	// Create rejects unknown properties.
	if _, _, err := svc.Create(ctx, "u1", "acme", "prod", "data", domain.Resource{
		Name: "bad", Provider: "sql", Type: "postgresql", TenantUID: tu, ProjectUID: pu, GroupUID: gu,
		Plan: "small", Spec: json.RawMessage(`{"storageGb":10,"unknownField":true}`),
	}, "create-bad"); err == nil || !strings.Contains(err.Error(), "unknownField") {
		t.Fatalf("create unknown property err=%v", err)
	}

	// Create accepts valid spec.
	created, _, err := svc.Create(ctx, "u1", "acme", "prod", "data", domain.Resource{
		Name: "ok", Provider: "sql", Type: "postgresql", TenantUID: tu, ProjectUID: pu, GroupUID: gu,
		Plan: "small", Spec: json.RawMessage(`{"storageGb":10,"image":"docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57"}`),
	}, "create-ok")
	if err != nil {
		t.Fatalf("create valid spec: %v", err)
	}

	// Update rejects unknown property.
	if _, _, err := svc.Update(ctx, "u1", created, domain.Resource{
		Spec: json.RawMessage(`{"storageGb":20,"unknownUpdate":1}`), Plan: "small",
	}, false, "update-bad"); err == nil || !strings.Contains(err.Error(), "unknownUpdate") {
		t.Fatalf("update unknown property err=%v", err)
	}

	// A legacy stored resource with an unknown property can still be read and
	// deleted, but cannot be updated with that property.
	legacyUID, _ := domain.NewUID()
	legacy := domain.Resource{
		UID: legacyUID, ID: domain.CanonicalResourceID("acme", "prod", "data", "sql", "postgresql", "legacy"),
		Name: "legacy", Provider: "sql", Type: "postgresql", APIVersion: "v1",
		Tenant: "acme", TenantUID: tu, Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu,
		Location: "local", Plan: "small", Spec: json.RawMessage(`{"storageGb":10,"legacyField":true}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded},
	}
	if err := st.CreateResource(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	read, err := st.GetResource(ctx, legacyUID)
	if err != nil || read.Name != "legacy" {
		t.Fatalf("legacy read=%+v err=%v", read, err)
	}
	if _, _, err := svc.Update(ctx, "u1", read, domain.Resource{
		Spec: json.RawMessage(`{"storageGb":10,"legacyField":true}`), Plan: "small",
	}, false, "legacy-update"); err == nil {
		t.Fatal("legacy update with unknown property must be rejected")
	}
	op, err := svc.Delete(ctx, "u1", read, "legacy-delete")
	if err != nil || op.UID == "" {
		t.Fatalf("legacy delete op=%+v err=%v", op, err)
	}
}
