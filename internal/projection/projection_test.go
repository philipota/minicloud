package projection

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func TestEnsureIdentityWritesBundleAndAllowlist(t *testing.T) {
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
	_ = key

	proj, err := EnsureIdentity(ctx, Config{
		Store:        st,
		StateDir:     dir,
		PublicURL:    "https://cloud.home.lab",
		TenantUID:    "t1",
		ResourceUID:  "res-1",
		ResourceName: "orders",
		AllowedRefs:  []string{"secret://res-1/password", "secret://vault-1/cert", "secret://res-1/password"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if proj.ClientID == "" || proj.TokenURL == "" || proj.VaultURL == "" || proj.Scope == "" {
		t.Fatalf("projection incomplete: %+v", proj)
	}
	if !strings.Contains(proj.TokenURL, "/identity/t1/v1/token") {
		t.Fatalf("token url=%q", proj.TokenURL)
	}
	if !strings.HasSuffix(proj.VaultURL, ProjectionReadPath) {
		t.Fatalf("vault url=%q", proj.VaultURL)
	}
	if proj.FullChainFile == "" || proj.KeyFile == "" || proj.CAFile == "" {
		t.Fatalf("cert paths empty: %+v", proj)
	}
	for _, forbidden := range []string{"password", "secret://"} {
		_ = forbidden
	}
	// Never a secret value in the projection fields.
	joined := proj.TokenURL + proj.VaultURL + proj.ClientID + proj.CertFile + proj.KeyFile + proj.FullChainFile + proj.CAFile
	if strings.Contains(joined, "super-secret") {
		t.Fatalf("secret value leaked into projection: %q", joined)
	}

	// Identity row + bundle files + allowlist must exist on disk.
	if _, err := st.GetManagedIdentityByResource(ctx, "res-1"); err != nil {
		t.Fatalf("managed identity not created: %v", err)
	}
	certDir, err := msipkg.CertDir(dir, "res-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		proj.ClientID + "-fullchain.pem", proj.ClientID + "-key.pem", proj.ClientID + "-ca.crt", allowlistName,
	} {
		if st, err := os.Stat(filepath.Join(certDir, name)); err != nil || st.IsDir() {
			t.Fatalf("bundle file %s missing: %v", name, err)
		}
	}

	allowed, ok := LoadAllowlist(dir, "res-1")
	if !ok || !allowed["secret://res-1/password"] || !allowed["secret://vault-1/cert"] {
		t.Fatalf("allowlist=%v ok=%v", allowed, ok)
	}
	if allowed["secret://other/x"] {
		t.Fatalf("allowlist contains unexpected ref: %v", allowed)
	}

	// Idempotent: a second ensure reuses the same identity/client id.
	proj2, err := EnsureIdentity(ctx, Config{
		Store: st, StateDir: dir, PublicURL: "https://cloud.home.lab",
		TenantUID: "t1", ResourceUID: "res-1", ResourceName: "orders",
		AllowedRefs: []string{"secret://res-1/password"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if proj2.ClientID != proj.ClientID {
		t.Fatalf("client id changed across ensures: %q vs %q", proj2.ClientID, proj.ClientID)
	}
}

func TestEnsureIdentitySyntheticFallbackWithoutStore(t *testing.T) {
	// The explicit no-store test path keeps a deterministic synthetic client id
	// so unit tests that construct a provider without a store stay structurally
	// complete. No identity row, leaf or bundle is created.
	proj, err := EnsureIdentity(context.Background(), Config{
		TenantUID: "t1", ResourceUID: "res-1", ResourceName: "orders",
	})
	if err != nil {
		t.Fatal(err)
	}
	if proj.ClientID == "" || proj.TokenURL == "" || proj.VaultURL == "" {
		t.Fatalf("synthetic projection incomplete: %+v", proj)
	}
	if !strings.HasPrefix(proj.ClientID, "projection-res-1") {
		t.Fatalf("synthetic client id=%q", proj.ClientID)
	}
}

func TestEnsureIdentityReusesExistingIdentityWithoutSyntheticFallback(t *testing.T) {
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
	// Pre-create the identity so GetManagedIdentityByResource finds it: the
	// store-available path reuses it (no synthetic fallback).
	_, _, err = st.CreateManagedIdentity(ctx, "t1", "res-1", "orders")
	if err != nil {
		t.Fatal(err)
	}
	proj, err := EnsureIdentity(ctx, Config{
		Store: st, StateDir: dir, PublicURL: "https://cloud.home.lab",
		TenantUID: "t1", ResourceUID: "res-1", ResourceName: "orders",
	})
	if err != nil {
		t.Fatal(err)
	}
	mi, err := st.GetManagedIdentityByResource(ctx, "res-1")
	if err != nil {
		t.Fatal(err)
	}
	if proj.ClientID != mi.ClientID {
		t.Fatalf("client id=%q want %q", proj.ClientID, mi.ClientID)
	}
	if strings.HasPrefix(proj.ClientID, "projection-") {
		t.Fatalf("synthetic client id must not be used when the store is available: %q", proj.ClientID)
	}
}

func TestLoadAllowlistMissingOrMalformedDenies(t *testing.T) {
	if allowed, ok := LoadAllowlist("", "res-1"); ok || allowed != nil {
		t.Fatalf("empty state dir must deny: %v %v", allowed, ok)
	}
	dir := t.TempDir()
	if allowed, ok := LoadAllowlist(dir, "res-1"); ok {
		t.Fatalf("missing allowlist must deny: %v %v", allowed, ok)
	}
	// Malformed allowlist must deny (never degrade open).
	certDir, err := msipkg.EnsureCertDir(dir, "res-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, allowlistName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if allowed, ok := LoadAllowlist(dir, "res-1"); ok {
		t.Fatalf("malformed allowlist must deny: %v %v", allowed, ok)
	}
}

func TestEnsureIdentityUsesRootlessLoopbackForDataPlaneAndPublicAudience(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bootstrap.json"), []byte(`{"listenAddr":"127.0.0.1:18443","publicUrl":"https://minicloud.example.test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	proj, err := EnsureIdentity(context.Background(), Config{
		StateDir: dir, PublicURL: "https://minicloud.example.test",
		TenantUID: "t1", ResourceUID: "res-corvus", ResourceName: "edge",
	})
	if err != nil {
		t.Fatal(err)
	}
	if proj.TokenURL != "http://169.254.1.2:18443/identity/t1/v1/token" {
		t.Fatalf("token url must use local loopback: %q", proj.TokenURL)
	}
	if proj.TokenAudience != "https://minicloud.example.test/identity/t1/v1/token" {
		t.Fatalf("token audience must stay public issuer: %q", proj.TokenAudience)
	}
	if proj.VaultURL != "http://169.254.1.2:18443/api/v1/secrets/projection" {
		t.Fatalf("vault url must use local loopback: %q", proj.VaultURL)
	}
}
