package providers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

type keyVaultProvider struct {
	sec      *secrets.Service
	stateDir string
}

func (p *keyVaultProvider) outputs(r domain.Resource, refs map[string]string) map[string]any {
	base := strings.TrimRight(dbStudioPublicBase(p.stateDir), "/")
	if base == "" {
		base = "https://cloud." + providerInternalDomain(p.stateDir)
	}
	return map[string]any{
		"vaultUri":       base + "/api/v1/keyvault/" + url.PathEscape(r.Name),
		"vaultPortalUrl": base + "/vault",
		"vaultId":        r.UID,
		"secretCount":    float64(len(refs)),
	}
}

var vaultSecretNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

func (p *keyVaultProvider) PlanUpdate(current, desired domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func (p *keyVaultProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	refs := map[string]string{}
	for k, v := range r.SecretRefs {
		refs[k] = v
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, p.outputs(r, refs), refs, nil
}

func (p *keyVaultProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	switch strings.ToLower(action) {
	case "put-secret", "rotate-secret":
		name, _ := params["name"].(string)
		value, _ := params["value"].(string)
		if !vaultSecretNameRE.MatchString(name) {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("nom de secret invalide")
		}
		if value == "" {
			return domain.ResourceStatus{}, nil, nil, errors.New("valeur de secret requise")
		}
		refs := map[string]string{}
		for k, v := range r.SecretRefs {
			refs[k] = v
		}
		ref := refs[name]
		if ref == "" {
			ref = "secret://" + r.UID + "/" + name
			// Recover orphaned secret rows left by an interrupted apply instead
			// of failing with a unique-constraint conflict.
			if _, revealErr := p.sec.Reveal(ctx, r.TenantUID, ref); revealErr == nil {
				if _, err := p.sec.Rotate(ctx, r.TenantUID, ref, []byte(value)); err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
			} else if errors.Is(revealErr, store.ErrNotFound) {
				if _, err := p.sec.Put(ctx, r.TenantUID, r.UID, ref, []byte(value)); err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
			} else {
				return domain.ResourceStatus{}, nil, nil, revealErr
			}
		} else if _, err := p.sec.Rotate(ctx, r.TenantUID, ref, []byte(value)); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		refs[name] = ref
		outputs := map[string]any{}
		for k, v := range r.Outputs {
			outputs[k] = v
		}
		for k, v := range p.outputs(r, refs) {
			outputs[k] = v
		}
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, refs, nil
	case "delete-secret":
		name, _ := params["name"].(string)
		if !vaultSecretNameRE.MatchString(name) {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("nom de secret invalide")
		}
		refs := map[string]string{}
		for k, v := range r.SecretRefs {
			refs[k] = v
		}
		if ref := refs[name]; ref != "" {
			if err := p.sec.Delete(ctx, r.TenantUID, ref); err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
			delete(refs, name)
		}
		outputs := map[string]any{}
		for k, v := range r.Outputs {
			outputs[k] = v
		}
		for k, v := range p.outputs(r, refs) {
			outputs[k] = v
		}
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, refs, nil
	default:
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("action non supportée pour KeyVault: %s", action)
	}
}
