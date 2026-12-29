package bootstrap

import (
	"context"
	"fmt"
	"os"
	"strings"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/vpnbackend"
)

func openSharedServicesRuntime(ctx context.Context, stateDir string, runtime cloudruntime.Runtime, secrets vpnbackend.PlatformSecretStore) (*sharedservices.Runtime, error) {
	return openSharedServicesRuntimeWithStore(ctx, stateDir, runtime, secrets, nil)
}

func openSharedServicesRuntimeWithStore(ctx context.Context, stateDir string, runtime cloudruntime.Runtime, secrets vpnbackend.PlatformSecretStore, st *store.Store) (*sharedservices.Runtime, error) {
	cfg := sharedservices.RuntimeConfigFromEnv()
	if vpnbackend.PlatformEmbeddedEnabled() {
		manager, err := vpnbackend.NewPlatformManager(vpnbackend.PlatformConfig{
			Runtime:     runtime,
			Secrets:     secrets,
			StateDir:    stateDir,
			ResourceUID: strings.TrimSpace(os.Getenv("MINICLOUD_VPN_RESOURCE_UID")),
		})
		if err != nil {
			return nil, fmt.Errorf("vpnbackend: %w", err)
		}
		result, err := manager.Ensure(ctx)
		if err != nil {
			return nil, err
		}
		cfg.VPN.HTTP = sharedservices.HTTPOptions{
			BaseURL:     result.BackendURL,
			BearerToken: result.BearerToken,
			CAFile:      result.CAFile,
		}
	}
	if err := resolveNotifyAdminSecrets(ctx, &cfg, st, secrets); err != nil {
		return nil, err
	}
	rt, err := sharedservices.NewRuntime(cfg)
	if err != nil {
		return nil, err
	}
	if len(rt.ServiceIDs()) == 0 {
		return nil, nil
	}
	return rt, nil
}
