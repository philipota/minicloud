package providers

import (
	"context"
	"testing"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
)

const rotationTestImage = "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea"

func newRotationTestProvider(rt *fakeRuntime, sec *secrets.Service, secretEnvNames map[string]string) *simpleProvider {
	return &simpleProvider{
		rt: rt, sec: sec,
		typ:            catalog.ResourceType{Provider: "dev", Kind: "demo"},
		image:          rotationTestImage,
		port:           cloudruntime.Port{Name: "svc", ContainerPort: 80, Protocol: "tcp"},
		volume:         cloudruntime.Volume{Name: "data", ContainerPath: "/data"},
		plans:          []catalog.Plan{{Name: "small"}},
		secretEnvNames: secretEnvNames,
	}
}

func rotationTestResource() domain.Resource {
	return domain.Resource{
		UID: "uid-rotation", Name: "demo", Provider: "dev", Type: "demo",
		TenantUID: "t1", Plan: "small",
	}
}

// TestRotationFileReloadProviderDoesNotRestart verifies that rotating a
// file-reload-only resource does not re-apply (and therefore never restarts)
// the workload: the secret-sync sidecar picks up the new version without a
// restart.
func TestRotationFileReloadProviderDoesNotRestart(t *testing.T) {
	_, _, sec, rt, _ := setup(t)
	p := newRotationTestProvider(rt, sec, nil)
	r := rotationTestResource()
	before := len(rt.specs)
	status, _, _, err := p.ActionWithParams(context.Background(), domain.Operation{UID: "op-rot"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatalf("rotate-secret file-reload: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != before {
		t.Fatalf("file-reload rotation re-applied: specs before=%d after=%d", before, len(rt.specs))
	}
}

// TestRotationEnvProviderRestartsOnce verifies that rotating an env-only secret
// commits the server-side rotation and re-applies the workload exactly once
// (one restart), with the new value available in KeyVault.
func TestRotationEnvProviderRestartsOnce(t *testing.T) {
	_, _, sec, rt, _ := setup(t)
	p := newRotationTestProvider(rt, sec, map[string]string{"password": "DB_PASSWORD"})
	r := rotationTestResource()
	before := len(rt.specs)
	status, _, refs, err := p.ActionWithParams(context.Background(), domain.Operation{UID: "op-rot"}, r, "rotate-secret", nil)
	if err != nil {
		t.Fatalf("rotate-secret env: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != before+1 {
		t.Fatalf("env rotation must re-apply exactly once: specs before=%d after=%d", before, len(rt.specs))
	}
	ref := refs["password"]
	if ref == "" {
		t.Fatalf("password ref missing: %v", refs)
	}
	if _, err := sec.Reveal(context.Background(), "t1", ref); err != nil {
		t.Fatalf("rotated secret not stored: %v", err)
	}
}

// TestRotationFailureKeepsOldVersionAndNoRestart verifies that a failed
// server-side rotation keeps the previous secret version and never re-applies
// the workload.
func TestRotationFailureKeepsOldVersionAndNoRestart(t *testing.T) {
	_, _, sec, rt, _ := setup(t)
	p := newRotationTestProvider(rt, sec, map[string]string{"password": "DB_PASSWORD"})
	ctx := context.Background()
	// Seed the old version so the rotation attempts a rotate over an existing
	// ref that will fail (the ref points at a secret that does not exist).
	oldRef := "secret://uid-rotation/password"
	if _, err := sec.Put(ctx, "t1", "uid-rotation", oldRef, []byte("old-value")); err != nil {
		t.Fatal(err)
	}
	r := rotationTestResource()
	r.SecretRefs = map[string]string{"password": "secret://uid-rotation/missing"}
	before := len(rt.specs)
	_, _, _, err := p.ActionWithParams(ctx, domain.Operation{UID: "op-rot"}, r, "rotate-secret", nil)
	if err == nil {
		t.Fatal("expected rotation failure to be reported")
	}
	if len(rt.specs) != before {
		t.Fatalf("failed rotation re-applied: specs before=%d after=%d", before, len(rt.specs))
	}
	// The old version remains the current value: the failing ref is untouched
	// and the previously stored value is still readable.
	plain, err := sec.Reveal(ctx, "t1", oldRef)
	if err != nil || string(plain) != "old-value" {
		t.Fatalf("old version not preserved: %q err=%v", plain, err)
	}
}
