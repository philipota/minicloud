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
