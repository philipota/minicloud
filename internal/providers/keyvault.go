package providers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
)

type keyVaultProvider struct {
	sec      *secrets.Service
	repo     *keyvault.DBRepository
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

func (p *keyVaultProvider) vaultBaseURL(r domain.Resource) string {
	base := strings.TrimRight(dbStudioPublicBase(p.stateDir), "/")
	if base == "" {
		base = "https://cloud." + providerInternalDomain(p.stateDir)
	}
	return base + "/api/v1/keyvault/" + url.PathEscape(r.Name)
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
	if p.repo != nil {
		if _, err := p.repo.EnsureResourceVault(ctx, r.TenantUID, r.UID, r.Name, p.vaultBaseURL(r)); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, p.outputs(r, refs), refs, nil
}

func isSecretNotFound(err error) bool {
	var ke *keyvault.Error
	return errors.As(err, &ke) && ke != nil && ke.Code == keyvault.ErrorCodeSecretNotFound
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
		if p.repo == nil {
			return domain.ResourceStatus{}, nil, nil, errors.New("dépôt KeyVault indisponible")
		}
		if _, err := p.repo.EnsureResourceVault(ctx, r.TenantUID, r.UID, r.Name, p.vaultBaseURL(r)); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		if _, err := p.repo.PutSecretVersion(ctx, r.TenantUID, r.UID, r.Name, p.vaultBaseURL(r), name, keyvault.SecretSetParameters{Value: &value}); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		refs := map[string]string{}
		for k, v := range r.SecretRefs {
			refs[k] = v
		}
		refs[name] = "secret://" + r.UID + "/" + name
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
		if p.repo == nil {
			return domain.ResourceStatus{}, nil, nil, errors.New("dépôt KeyVault indisponible")
		}
		if _, err := p.repo.DeleteSecretVersion(ctx, r.TenantUID, r.UID, r.Name, p.vaultBaseURL(r), name, ""); err != nil && !isSecretNotFound(err) {
			return domain.ResourceStatus{}, nil, nil, err
		}
		refs := map[string]string{}
		for k, v := range r.SecretRefs {
			refs[k] = v
		}
		delete(refs, name)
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
