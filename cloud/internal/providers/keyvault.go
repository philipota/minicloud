package providers

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
	"github.com/philipota/arp-homelab/cloud/internal/secrets"
)

type keyVaultProvider struct{ sec *secrets.Service }

var vaultSecretNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

func (p *keyVaultProvider) PlanUpdate(current, desired domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func (p *keyVaultProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	refs := map[string]string{}
	for k, v := range r.SecretRefs {
		refs[k] = v
	}
	outputs := map[string]any{"vaultUri": "https://" + r.Name + ".vault.minicloud.local", "vaultId": r.UID, "secretCount": float64(len(refs))}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, refs, nil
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
			if _, err := p.sec.Put(ctx, r.TenantUID, r.UID, ref, []byte(value)); err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
		} else if _, err := p.sec.Rotate(ctx, r.TenantUID, ref, []byte(value)); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		refs[name] = ref
		outputs := map[string]any{}
		for k, v := range r.Outputs {
			outputs[k] = v
		}
		outputs["vaultUri"] = "https://" + r.Name + ".vault.minicloud.local"
		outputs["vaultId"] = r.UID
		outputs["secretCount"] = float64(len(refs))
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
		outputs["vaultUri"] = "https://" + r.Name + ".vault.minicloud.local"
		outputs["vaultId"] = r.UID
		outputs["secretCount"] = float64(len(refs))
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, refs, nil
	default:
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("action non supportée pour KeyVault: %s", action)
	}
}
