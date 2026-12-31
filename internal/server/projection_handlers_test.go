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

func TestRevealProjectionRefPinnedGeneratedVersion(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	// Provider-generated secrets store the version in an integer column.
	if _, err := e.sec.Put(ctx, e.ten.UID, "res-proj", "secret://res-proj/password", []byte("v1")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sec.Rotate(ctx, e.ten.UID, "secret://res-proj/password", []byte("v2")); err != nil {
		t.Fatal(err)
	}
	// Unpinned resolves the current value.
	if v, _, _, err := revealProjectionRef(ctx, e.sec, e.ten.UID, "secret://res-proj/password", ""); err != nil || v != "v2" {
		t.Fatalf("current value=%q err=%v", v, err)
	}
	// Pinned current version resolves exactly.
	if v, _, _, err := revealProjectionRef(ctx, e.sec, e.ten.UID, "secret://res-proj/password", "2"); err != nil || v != "v2" {
		t.Fatalf("pinned v2 value=%q err=%v", v, err)
	}
	// A stale pinned version is not-found, never the current value.
	if _, _, _, err := revealProjectionRef(ctx, e.sec, e.ten.UID, "secret://res-proj/password", "1"); err == nil {
		t.Fatal("stale pinned version must not fall back to current")
	}
}

func TestRevealProjectionRefKeyVaultVersionedRefStillResolves(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	// KeyVault stores versioned refs as distinct rows plus a current ref.
	if _, err := e.sec.Put(ctx, e.ten.UID, "vault-1", "secret://vault-1/cert@abc123", []byte("pinned-cert")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sec.Put(ctx, e.ten.UID, "vault-1", "secret://vault-1/cert", []byte("current-cert")); err != nil {
		t.Fatal(err)
	}
	// A pinned hex version resolves the versioned ref exactly.
	if v, _, _, err := revealProjectionRef(ctx, e.sec, e.ten.UID, "secret://vault-1/cert", "abc123"); err != nil || v != "pinned-cert" {
		t.Fatalf("pinned kv value=%q err=%v", v, err)
	}
	// Unpinned resolves the current ref.
	if v, _, _, err := revealProjectionRef(ctx, e.sec, e.ten.UID, "secret://vault-1/cert", ""); err != nil || v != "current-cert" {
		t.Fatalf("current kv value=%q err=%v", v, err)
	}
	// A missing pinned version is not-found, not a fall-back to current.
	if _, _, _, err := revealProjectionRef(ctx, e.sec, e.ten.UID, "secret://vault-1/cert", "deleted-version"); err == nil {
		t.Fatal("missing pinned version must not fall back to current")
	}
}
