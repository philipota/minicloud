package bootstrap

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/philipota/minicloud/internal/chatbackend"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/vpnbackend"
)

func openSharedServicesRuntime(ctx context.Context, stateDir string, runtime cloudruntime.Runtime, secrets vpnbackend.PlatformSecretStore) (*sharedservices.Runtime, error) {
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
	if chatbackend.PlatformEmbeddedEnabled() {
		manager, err := chatbackend.NewPlatformManager(chatbackend.PlatformConfig{
			Runtime:     runtime,
			Secrets:     secrets,
			StateDir:    stateDir,
			ResourceUID: strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_RESOURCE_UID")),
			Domain:      strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_DOMAIN")),
			PublicURL:   strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_PUBLIC_URL")),
			AdminEmail:  strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_ADMIN_EMAIL")),
		})
		if err != nil {
			return nil, fmt.Errorf("chatbackend: %w", err)
		}
		result, err := manager.Ensure(ctx)
		if err != nil {
			return nil, err
		}
		cfg.Chat.HTTP = sharedservices.HTTPOptions{
			BaseURL:     result.BackendURL,
			BearerToken: result.BearerToken,
			CAFile:      result.CAFile,
		}
		cfg.Chat.Domain = result.Domain
		cfg.Chat.PublicURL = result.PublicURL
		cfg.Chat.PortalURL = result.PortalURL
		cfg.Chat.WebTarget = result.WebTarget
		cfg.Chat.C2STargetPort = result.C2STargetPort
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

func sharedChatC2SForwardPort(rt *sharedservices.Runtime) int {
	if rt == nil {
		return 0
	}
	adapter, ok := rt.Adapter(sharedservices.ServiceChat)
	if !ok {
		return 0
	}
	chat, ok := adapter.(*sharedservices.ChatAdapter)
	if !ok {
		return 0
	}
	return chat.C2STargetPort()
}
