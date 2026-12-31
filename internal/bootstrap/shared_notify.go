package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/vpnbackend"
)

// resolveNotifyAdminSecrets resolves the Gotify/ntfy admin credentials when
// they are configured by KeyVault secret name (or explicit secret:// ref)
// instead of a plaintext environment variable. Secret values are never
// included in errors, logs or the returned runtime representation.
func resolveNotifyAdminSecrets(ctx context.Context, cfg *sharedservices.RuntimeConfig, st *store.Store, secretStore vpnbackend.PlatformSecretStore) error {
	if secretStore == nil {
		return nil
	}
	if strings.TrimSpace(cfg.Gotify.AdminPassword) == "" && strings.TrimSpace(cfg.Gotify.AdminPasswordSecret) != "" {
		value, err := resolveDeploymentSecret(ctx, cfg.Gotify.AdminPasswordSecret, st, secretStore)
		if err != nil {
			return fmt.Errorf("gotify: %w", err)
		}
		cfg.Gotify.AdminPassword = value
	}
	if strings.TrimSpace(cfg.Ntfy.AdminPassword) == "" && strings.TrimSpace(cfg.Ntfy.AdminPasswordSecret) != "" {
		value, err := resolveDeploymentSecret(ctx, cfg.Ntfy.AdminPasswordSecret, st, secretStore)
		if err != nil {
			return fmt.Errorf("ntfy: %w", err)
		}
		cfg.Ntfy.AdminPassword = value
	}
	return nil
}

// resolveSharedServiceSecretRefs resolves explicit secret:// KeyVault
// references for every shared-service bearer/JWT token and admin password
// field. Only explicit references are resolved: a bare value is treated as a
// literal secret and never triggers a cross-tenant name scan, so a token name
// can never be confused with a secret name in another tenant. Values that are
// not explicit references are left untouched.
func resolveSharedServiceSecretRefs(ctx context.Context, cfg *sharedservices.RuntimeConfig, st *store.Store, secretStore vpnbackend.PlatformSecretStore) error {
	if secretStore == nil {
		return nil
	}
	type field struct {
		service string
		get     func() string
		set     func(string)
	}
	fields := []field{
		{"chat", func() string { return cfg.Chat.HTTP.BearerToken }, func(v string) { cfg.Chat.HTTP.BearerToken = v }},
		{"drive", func() string { return cfg.Drive.HTTP.BearerToken }, func(v string) { cfg.Drive.HTTP.BearerToken = v }},
		{"meet", func() string { return cfg.Meet.HTTP.BearerToken }, func(v string) { cfg.Meet.HTTP.BearerToken = v }},
		{"meet", func() string { return cfg.Meet.JWTSecret }, func(v string) { cfg.Meet.JWTSecret = v }},
		{"git", func() string { return cfg.Git.HTTP.BearerToken }, func(v string) { cfg.Git.HTTP.BearerToken = v }},
		{"vpn", func() string { return cfg.VPN.HTTP.BearerToken }, func(v string) { cfg.VPN.HTTP.BearerToken = v }},
		{"gotify", func() string { return cfg.Gotify.AdminPassword }, func(v string) { cfg.Gotify.AdminPassword = v }},
		{"ntfy", func() string { return cfg.Ntfy.AdminPassword }, func(v string) { cfg.Ntfy.AdminPassword = v }},
	}
	for _, f := range fields {
		value := strings.TrimSpace(f.get())
		if value == "" || !strings.HasPrefix(value, "secret://") {
			continue
		}
		resolved, err := resolveExplicitSecretRef(ctx, value, st, secretStore)
		if err != nil {
			return fmt.Errorf("%s: %w", f.service, err)
		}
		f.set(resolved)
	}
	return nil
}

// resolveExplicitSecretRef resolves an explicit secret:// KeyVault reference
// without scanning tenant KeyVault names. Non-reference values are returned
// unchanged. Secret values are never embedded in errors.
func resolveExplicitSecretRef(ctx context.Context, ref string, st *store.Store, secretStore vpnbackend.PlatformSecretStore) (string, error) {
	ref = strings.TrimSpace(ref)
	if !strings.HasPrefix(ref, "secret://") {
		return ref, nil
	}
	if st != nil {
		if sec, err := st.GetSecret(ctx, ref); err == nil {
			raw, rerr := secretStore.Reveal(ctx, sec.TenantUID, ref)
			if rerr != nil {
				return "", errors.New("secret de service illisible")
			}
			if value := strings.TrimSpace(string(raw)); value != "" {
				return value, nil
			}
			return "", errors.New("secret de service vide")
		} else if !errors.Is(err, store.ErrNotFound) {
			return "", errors.New("lecture du secret de service impossible")
		}
	}
	raw, err := secretStore.Reveal(ctx, "", ref)
	if err != nil {
		return "", errors.New("secret de service introuvable")
	}
	if value := strings.TrimSpace(string(raw)); value != "" {
		return value, nil
	}
	return "", errors.New("secret de service vide")
}

func resolveDeploymentSecret(ctx context.Context, name string, st *store.Store, secretStore vpnbackend.PlatformSecretStore) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("référence de secret requise")
	}
	if strings.HasPrefix(name, "secret://") {
		if st != nil {
			if sec, err := st.GetSecret(ctx, name); err == nil {
				raw, rerr := secretStore.Reveal(ctx, sec.TenantUID, name)
				if rerr != nil {
					return "", errors.New("secret admin illisible")
				}
				if value := strings.TrimSpace(string(raw)); value != "" {
					return value, nil
				}
				return "", errors.New("secret admin vide")
			} else if !errors.Is(err, store.ErrNotFound) {
				return "", errors.New("lecture du secret admin impossible")
			}
		}
		raw, err := secretStore.Reveal(ctx, "", name)
		if err != nil {
			return "", errors.New("secret admin introuvable")
		}
		if value := strings.TrimSpace(string(raw)); value != "" {
			return value, nil
		}
		return "", errors.New("secret admin vide")
	}
	if st == nil {
		return "", errors.New("résolution KeyVault impossible")
	}
	tenants, err := st.ListTenants(ctx)
	if err != nil {
		return "", errors.New("lecture des tenants impossible")
	}
	type match struct {
		tenantUID string
		ref       string
	}
	var matches []match
	for _, tenant := range tenants {
		resources, rerr := st.ListResources(ctx, tenant.UID, "", "")
		if rerr != nil {
			return "", errors.New("lecture des KeyVault impossible")
		}
		for _, resource := range resources {
			if resource.Provider != "security" || resource.Type != "keyvault" {
				continue
			}
			if ref := strings.TrimSpace(resource.SecretRefs[name]); ref != "" {
				matches = append(matches, match{tenantUID: tenant.UID, ref: ref})
			}
		}
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("secret admin %q introuvable", name)
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("secret admin %q ambigu", name)
	}
	raw, err := secretStore.Reveal(ctx, matches[0].tenantUID, matches[0].ref)
	if err != nil {
		return "", fmt.Errorf("secret admin %q illisible", name)
	}
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return "", fmt.Errorf("secret admin %q vide", name)
	}
	return value, nil
}
