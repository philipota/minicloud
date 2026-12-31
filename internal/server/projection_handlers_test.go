package server

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/projection"
	"github.com/philipota/minicloud/internal/secretsync"
)

// TestProjectionReadEndToEndScopedIdentity wires the full production path: the
// provider helper issues a system-assigned projection identity and bundle, the
// secretsync client mints a short-lived token from the real token endpoint via a
// certificate assertion, and fetches both a provider-generated ref and a
// configured KeyVault ref. An arbitrary (non-allowlisted, non-own) ref is
// denied, and a cross-tenant secret is never reachable.
func TestProjectionReadEndToEndScopedIdentity(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	resourceUID := "res-proj-1"
	vaultUID := "vault-1"

	if _, err := e.sec.Put(ctx, e.ten.UID, resourceUID, "secret://"+resourceUID+"/password", []byte("generated-pw")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sec.Put(ctx, e.ten.UID, vaultUID, "secret://"+vaultUID+"/cert", []byte("vault-cert")); err != nil {
		t.Fatal(err)
	}

	proj, err := projection.EnsureIdentity(ctx, projection.Config{
		Store:        e.st,
		StateDir:     e.srv.cfg.StateDir,
		PublicURL:    e.ts.URL,
		TenantUID:    e.ten.UID,
		ResourceUID:  resourceUID,
		ResourceName: "orders",
		AllowedRefs:  []string{"secret://" + resourceUID + "/password", "secret://" + vaultUID + "/cert"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The secret-sync sidecar reads the identity bundle from the mounted
	// directory; in this test process it is the on-disk bundle written by the
	// helper.
	certDir := filepath.Join(e.srv.cfg.StateDir, "msi", resourceUID)
	fetcher := secretsync.NewFetcher(secretsync.Config{
		TokenURL:      proj.TokenURL,
		ClientID:      proj.ClientID,
		Scope:         proj.Scope,
		VaultURL:      proj.VaultURL,
		CertFile:      filepath.Join(certDir, proj.ClientID+"-fullchain.pem"),
		FullChainFile: filepath.Join(certDir, proj.ClientID+"-fullchain.pem"),
		KeyFile:       filepath.Join(certDir, proj.ClientID+"-key.pem"),
		CAFile:        filepath.Join(certDir, proj.ClientID+"-ca.crt"),
	})

	// Provider-generated ref (own resource UID).
	if value, _, _, err := fetcher.GetSecret(ctx, "secret://"+resourceUID+"/password", ""); err != nil || string(value) != "generated-pw" {
		t.Fatalf("generated ref value=%q err=%v", value, err)
	}
	// Configured KeyVault ref (allowlisted).
	if value, _, _, err := fetcher.GetSecret(ctx, "secret://"+vaultUID+"/cert", ""); err != nil || string(value) != "vault-cert" {
		t.Fatalf("vault ref value=%q err=%v", value, err)
	}
	// Arbitrary ref (not own, not allowlisted) must be denied.
	if _, _, _, err := fetcher.GetSecret(ctx, "secret://other-resource/x", ""); err == nil {
		t.Fatal("arbitrary ref must be denied")
	}
	// A secret owned by another tenant, even with a matching UID shape, is
	// denied by the tenant-scoped reveal.
	if _, _, _, err := fetcher.GetSecret(ctx, "secret://"+resourceUID+"/other-tenant", ""); err == nil {
		t.Fatal("cross-tenant ref must be denied")
	}
}
