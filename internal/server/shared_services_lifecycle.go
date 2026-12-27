package server

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/sharedservices"
)

// syncSharedServiceAccounts applies the MiniCloud user lifecycle to the
// configured external shared-service adapters. It is retained as a legacy
// helper for direct tests; HTTP directory handlers only persist desired state
// and let the controller/jobs reconcile it asynchronously.
func (s *Server) syncSharedServiceAccounts(ctx context.Context, tenantUID, principalUID string, accounts []domain.SharedServiceAccount) {
	rt := s.SharedServicesRuntime()
	if rt == nil {
		return
	}
	if len(accounts) == 0 {
		if all, err := s.deps.Store.ListSharedServiceAccounts(ctx, tenantUID, ""); err == nil {
			for _, account := range all {
				if account.PrincipalUID == principalUID {
					accounts = append(accounts, account)
				}
			}
		}
	}
	for _, account := range accounts {
		if account.PrincipalUID != principalUID {
			continue
		}
		_ = rt.Sync(ctx, account)
	}
}

func (s *Server) deleteSharedServiceAccounts(ctx context.Context, tenantUID string, accounts []domain.SharedServiceAccount) {
	rt := s.SharedServicesRuntime()
	if rt == nil {
		return
	}
	for _, account := range accounts {
		_ = rt.Delete(ctx, account)
	}
}

func sharedAccountsForUser(accounts []domain.SharedServiceAccount, principalUID string) []domain.SharedServiceAccount {
	out := make([]domain.SharedServiceAccount, 0)
	for _, account := range accounts {
		if account.PrincipalUID == principalUID {
			out = append(out, account)
		}
	}
	return out
}

func envTrim(key string) string { return strings.TrimSpace(os.Getenv(key)) }

func envBoolInt(key string) (int, bool) {
	raw := envTrim(key)
	if raw == "" {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	return n, true
}

func envCSV(key string) []string {
	var out []string
	for _, part := range strings.Split(envTrim(key), ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// sharedServicesRuntimeFromEnv wires the shared-service adapters from the
// deployment environment. Empty configuration leaves the runtime empty and
// preserves the controlled fallback used by unit tests.
func sharedServicesRuntimeFromEnv() *sharedservices.Runtime {
	cfg := sharedservices.RuntimeConfig{
		Chat: sharedservices.ChatConfig{
			HTTP:   sharedservices.HTTPOptions{BaseURL: envTrim("MINICLOUD_CHAT_BACKEND_URL"), BearerToken: envTrim("MINICLOUD_CHAT_BEARER_TOKEN"), CAPEM: []byte(envTrim("MINICLOUD_CHAT_CA_PEM"))},
			Domain: envTrim("MINICLOUD_CHAT_DOMAIN"),
		},
		Drive: sharedservices.DriveConfig{
			HTTP: sharedservices.HTTPOptions{BaseURL: envTrim("MINICLOUD_DRIVE_BACKEND_URL"), BearerToken: envTrim("MINICLOUD_DRIVE_BEARER_TOKEN"), CAPEM: []byte(envTrim("MINICLOUD_DRIVE_CA_PEM"))},
		},
		Meet: sharedservices.MeetConfig{
			HTTP:      sharedservices.HTTPOptions{BaseURL: envTrim("MINICLOUD_MEET_BACKEND_URL"), BearerToken: envTrim("MINICLOUD_MEET_BEARER_TOKEN"), CAPEM: []byte(envTrim("MINICLOUD_MEET_CA_PEM"))},
			Audience:  envTrim("MINICLOUD_MEET_AUDIENCE"),
			Issuer:    envTrim("MINICLOUD_MEET_ISSUER"),
			Domain:    envTrim("MINICLOUD_MEET_DOMAIN"),
			JWTSecret: envTrim("MINICLOUD_MEET_JWT_SECRET"),
			PublicURL: envTrim("MINICLOUD_MEET_PUBLIC_URL"),
			Clock:     time.Now,
		},
		VPN: sharedservices.VPNConfig{
			HTTP:            sharedservices.HTTPOptions{BaseURL: envTrim("MINICLOUD_VPN_BACKEND_URL"), BearerToken: envTrim("MINICLOUD_VPN_BEARER_TOKEN"), CAPEM: []byte(envTrim("MINICLOUD_VPN_CA_PEM"))},
			Endpoint:        envTrim("MINICLOUD_VPN_ENDPOINT"),
			ServerPublicKey: envTrim("MINICLOUD_VPN_SERVER_PUBLIC_KEY"),
			DNS:             envCSV("MINICLOUD_VPN_DNS"),
			AllowedIPs:      envCSV("MINICLOUD_VPN_ALLOWED_IPS"),
		},
	}
	if n, ok := envBoolInt("MINICLOUD_VPN_MAX_PEERS"); ok {
		cfg.VPN.MaxPeersPerUser = n
	}
	if n, ok := envBoolInt("MINICLOUD_VPN_KEEPALIVE"); ok {
		cfg.VPN.PersistentKeepalive = n
	}
	rt, err := sharedservices.NewRuntime(cfg)
	if err != nil || len(rt.ServiceIDs()) == 0 {
		return nil
	}
	return rt
}
