package dbstudio

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func testStore(t *testing.T) (*store.Store, domain.Tenant) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tu, _ := domain.NewUID()
	ten := domain.Tenant{UID: tu, Name: "acme"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	return st, ten
}

func TestTenantConfigValidationAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, ten := testStore(t)
	cfg, version, err := LoadTenantConfig(ctx, st, ten.UID)
	if err != nil || version != 0 || cfg.Enabled || cfg.GovernanceSchema != "bridge" {
		t.Fatalf("defaults cfg=%+v version=%d err=%v", cfg, version, err)
	}
	cfg = TenantConfig{
		Enabled: true, StudioURL: DefaultStudioURL(ten.UID, "home.lab") + "/",
		GovernanceSchema: "bridge_acme", InstanceID: "studio-acme",
		SealerKID:       "0123456789abcdef",
		SealerPublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}
	saved, version, err := SaveTenantConfig(ctx, st, ten.UID, cfg, 0, "tester")
	if err != nil || version != 1 || saved.StudioURL != "https://db."+ten.UID+".home.lab" {
		t.Fatalf("saved=%+v version=%d err=%v", saved, version, err)
	}
	if saved.OIDCClientID != "minicloud-dbstudio" {
		t.Fatalf("oidc client=%q", saved.OIDCClientID)
	}
	// A caller-supplied OIDC client id cannot drift from the managed client.
	custom := saved
	custom.OIDCClientID = "another-client"
	normalized := NormalizeTenantConfig(custom)
	if normalized.OIDCClientID != "minicloud-dbstudio" {
		t.Fatalf("managed oidc client was overridden: %q", normalized.OIDCClientID)
	}
	// Stale version is rejected.
	if _, _, err := SaveTenantConfig(ctx, st, ten.UID, saved, 0, "tester"); err == nil {
		t.Fatal("expected stale version error")
	}
	if _, _, err := SaveTenantConfig(ctx, st, ten.UID, TenantConfig{Enabled: true, StudioURL: "ftp://x"}, 1, "tester"); err == nil {
		t.Fatal("expected invalid URL error")
	}
	if _, _, err := SaveTenantConfig(ctx, st, ten.UID, TenantConfig{Enabled: true, StudioURL: "https://db.example.test", GovernanceSchema: "Bad-Schema"}, 1, "tester"); err == nil {
		t.Fatal("expected invalid schema error")
	}
}
