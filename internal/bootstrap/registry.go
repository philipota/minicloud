package bootstrap

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"github.com/philipota/minicloud/internal/registry"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/sharedservices"
)

func ensureEmbeddedRegistry(ctx context.Context, stateDir string, rt cloudruntime.Runtime, publicURL, internalDomain string) (*registry.Service, error) {
	if !registry.PlatformEmbeddedEnabled() {
		return nil, nil
	}
	svc, err := registry.NewService(registry.ServiceConfig{
		Runtime: rt, StateDir: stateDir, PlatformURL: publicURL, InternalDomain: internalDomain,
	})
	if err != nil {
		return nil, err
	}
	if _, err := svc.Ensure(ctx); err != nil {
		return nil, fmt.Errorf("registry: %w", err)
	}
	return svc, nil
}

// registryGCReclaimer builds the real registry reclaimer when the embedded
// registry has persisted its internal endpoint. Nil means the registry is not
// deployed and registry-gc stays a safe no-op (Skipped).
func registryGCReclaimer(stateDir string, svc *registry.Service) *registry.Reclaimer {
	if svc == nil {
		return nil
	}
	deployment, err := registry.LoadDeployment(stateDir)
	if err != nil || deployment.BaseURL == "" {
		return nil
	}
	signer, err := registry.LoadOrCreateSigner(filepath.Join(stateDir, "registry"))
	if err != nil {
		return nil
	}
	client, _ := sharedservices.NewHTTPClient(sharedservices.HTTPOptions{
		CAFile: filepath.Join(stateDir, "pki", "trust-bundle.pem"), Timeout: 30 * time.Second,
	})
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &registry.Reclaimer{
		BaseURL: deployment.BaseURL, Service: deployment.Service, Signer: signer, HTTPClient: client,
	}
}
