package bootstrap

import (
	"context"
	"fmt"

	"github.com/philipota/minicloud/internal/registry"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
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
