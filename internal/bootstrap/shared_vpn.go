package bootstrap

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/philipota/minicloud/internal/chatbackend"
	"github.com/philipota/minicloud/internal/meetbackend"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	secretsvc "github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/server"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/vpnbackend"
)

func openSharedServicesRuntime(ctx context.Context, stateDir string, runtime cloudruntime.Runtime, secrets vpnbackend.PlatformSecretStore) (*sharedservices.Runtime, error) {
	return openSharedServicesRuntimeWithStoreAndConfig(ctx, stateDir, runtime, secrets, nil, nil, "", "")
}

func openSharedServicesRuntimeWithStore(ctx context.Context, stateDir string, runtime cloudruntime.Runtime, secrets vpnbackend.PlatformSecretStore, st *store.Store) (*sharedservices.Runtime, error) {
	return openSharedServicesRuntimeWithStoreAndConfig(ctx, stateDir, runtime, secrets, st, nil, "", "")
}

// openSharedServicesRuntimeWithConfig wires the shared-service adapters and
// optionally deploys the embedded Meet (Jitsi) and VPN backends. platformURL
// and publicIP come from the bootstrap configuration and are used to derive
// the public Meet URL and JVB advertised address when env overrides are absent.
func openSharedServicesRuntimeWithConfig(ctx context.Context, stateDir string, runtime cloudruntime.Runtime, secrets vpnbackend.PlatformSecretStore, platformURL, publicIP string) (*sharedservices.Runtime, error) {
	return openSharedServicesRuntimeWithStoreAndConfig(ctx, stateDir, runtime, secrets, nil, nil, platformURL, publicIP)
}

func openSharedServicesRuntimeWithStoreAndConfig(ctx context.Context, stateDir string, runtime cloudruntime.Runtime, secrets vpnbackend.PlatformSecretStore, st *store.Store, rsvc *resources.Service, platformURL, publicIP string) (*sharedservices.Runtime, error) {
	cfg := sharedservices.RuntimeConfigFromEnv()
	var vpnMgr *vpnbackend.PlatformManager
	var meetMgr *meetbackend.PlatformManager
	var chatMgr *chatbackend.PlatformManager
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
		vpnMgr = manager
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
	if err := resolveSharedServiceSecretRefs(ctx, &cfg, st, secrets); err != nil {
		return nil, err
	}
	if meetbackend.PlatformEmbeddedEnabled() {
		meetPublicURL := strings.TrimSpace(os.Getenv("MINICLOUD_MEET_PUBLIC_URL"))
		if meetPublicURL == "" {
			meetPublicURL = embeddedMeetPublicURL(platformURL)
		}
		if meetPublicURL == "" {
			meetPublicURL = "https://meet.minicloud"
		}
		meetDomain := strings.TrimSpace(os.Getenv("MINICLOUD_MEET_DOMAIN"))
		if meetDomain == "" {
			if parsed, err := url.Parse(meetPublicURL); err == nil {
				meetDomain = strings.ToLower(parsed.Hostname())
			}
		}
		advertise := strings.TrimSpace(os.Getenv("MINICLOUD_MEET_JVB_ADVERTISE_IPS"))
		if advertise == "" {
			advertise = strings.TrimSpace(os.Getenv("MINICLOUD_PUBLIC_IP"))
		}
		if advertise == "" {
			advertise = strings.TrimSpace(publicIP)
		}
		tokenAuthURL := strings.TrimSpace(os.Getenv("MINICLOUD_MEET_TOKEN_AUTH_URL"))
		if tokenAuthURL == "" && strings.TrimSpace(platformURL) != "" {
			tokenAuthURL = strings.TrimRight(strings.TrimSpace(platformURL), "/") + "/auth/meet?state={state}"
		}
		manager, err := meetbackend.NewPlatformManager(meetbackend.PlatformConfig{
			Runtime:         runtime,
			Secrets:         secrets,
			StateDir:        stateDir,
			ResourceUID:     strings.TrimSpace(os.Getenv("MINICLOUD_MEET_RESOURCE_UID")),
			PublicURL:       meetPublicURL,
			Domain:          meetDomain,
			TokenAuthURL:    tokenAuthURL,
			JVBAdvertiseIPs: advertise,
		})
		if err != nil {
			return nil, fmt.Errorf("meetbackend: %w", err)
		}
		meetMgr = manager
		result, err := manager.Ensure(ctx)
		if err != nil {
			return nil, err
		}
		cfg.Meet.HTTP = sharedservices.HTTPOptions{
			BaseURL:     result.BackendURL,
			BearerToken: result.BearerToken,
			CAFile:      result.CAFile,
		}
		cfg.Meet.JWTSecret = result.JWTSecret
		cfg.Meet.Domain = meetDomain
		cfg.Meet.PublicURL = meetPublicURL
	}
	if chatbackend.PlatformEmbeddedEnabled() {
		manager, err := chatbackend.NewPlatformManager(chatbackend.PlatformConfig{
			Runtime:        runtime,
			Secrets:        secrets,
			StateDir:       stateDir,
			ResourceUID:    strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_RESOURCE_UID")),
			Domain:         strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_DOMAIN")),
			PublicURL:      strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_PUBLIC_URL")),
			AdminEmail:     strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_ADMIN_EMAIL")),
			TURNInternalIP: strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_TURN_INTERNAL_IP")),
		})
		if err != nil {
			return nil, fmt.Errorf("chatbackend: %w", err)
		}
		chatMgr = manager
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
		cfg.Chat.TURNTargetPort = result.TURNTargetPort
	}
	rt, err := sharedservices.NewRuntime(cfg)
	if err != nil {
		return nil, err
	}
	if st != nil && rsvc != nil {
		if secSvc, ok := secrets.(*secretsvc.Service); ok {
			server.AttachBrokerSharedService(rt, rsvc, st, secSvc)
		}
	}
	if len(rt.ServiceIDs()) == 0 {
		return nil, nil
	}
	// Wire the production platform redeploy hook: after secret://platform/*
	// rotation, re-run the embedded manager's Ensure so the pod is redeployed
	// with the new SecretEnv values, then refresh the matching adapter so the
	// control plane keeps talking to the pod with the new bearer token.
	rt.PlatformRedeploy = func(rctx context.Context, serviceID string) error {
		switch serviceID {
		case sharedservices.ServiceVPN:
			if vpnMgr == nil {
				return fmt.Errorf("plateforme VPN non embarquée")
			}
			result, rerr := vpnMgr.Ensure(rctx)
			if rerr != nil {
				return rerr
			}
			cfg.VPN.HTTP = sharedservices.HTTPOptions{BaseURL: result.BackendURL, BearerToken: result.BearerToken, CAFile: result.CAFile}
			adapter, aerr := sharedservices.NewVPNAdapter(cfg.VPN)
			if aerr != nil {
				return aerr
			}
			rt.SetAdapter(sharedservices.ServiceVPN, adapter)
			return nil
		case sharedservices.ServiceMeet:
			if meetMgr == nil {
				return fmt.Errorf("plateforme Meet non embarquée")
			}
			result, rerr := meetMgr.Ensure(rctx)
			if rerr != nil {
				return rerr
			}
			cfg.Meet.HTTP = sharedservices.HTTPOptions{BaseURL: result.BackendURL, BearerToken: result.BearerToken, CAFile: result.CAFile}
			cfg.Meet.JWTSecret = result.JWTSecret
			adapter, aerr := sharedservices.NewMeetAdapter(cfg.Meet)
			if aerr != nil {
				return aerr
			}
			rt.SetAdapter(sharedservices.ServiceMeet, adapter)
			return nil
		case sharedservices.ServiceChat:
			if chatMgr == nil {
				return fmt.Errorf("plateforme Chat non embarquée")
			}
			result, rerr := chatMgr.Ensure(rctx)
			if rerr != nil {
				return rerr
			}
			cfg.Chat.HTTP = sharedservices.HTTPOptions{BaseURL: result.BackendURL, BearerToken: result.BearerToken, CAFile: result.CAFile}
			cfg.Chat.Domain = result.Domain
			cfg.Chat.PublicURL = result.PublicURL
			cfg.Chat.PortalURL = result.PortalURL
			cfg.Chat.WebTarget = result.WebTarget
			cfg.Chat.C2STargetPort = result.C2STargetPort
			cfg.Chat.TURNTargetPort = result.TURNTargetPort
			adapter, aerr := sharedservices.NewChatAdapter(cfg.Chat)
			if aerr != nil {
				return aerr
			}
			rt.SetAdapter(sharedservices.ServiceChat, adapter)
			return nil
		default:
			return fmt.Errorf("service plateforme inconnu: %s", serviceID)
		}
	}
	return rt, nil
}

func embeddedMeetPublicURL(platformURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(platformURL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return ""
	}
	return parsed.Scheme + "://meet." + host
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

func sharedChatTURNForwardPort(rt *sharedservices.Runtime) int {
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
	return chat.TURNTargetPort()
}
