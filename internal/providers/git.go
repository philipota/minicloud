package providers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
)

type gitAdminSpec struct {
	Username       string `json:"username"`
	Email          string `json:"email"`
	PasswordSecret string `json:"passwordSecret"`
}

type gitOIDCSpec struct {
	Name               string   `json:"name"`
	Issuer             string   `json:"issuer"`
	ClientID           string   `json:"clientId"`
	ClientSecretSecret string   `json:"clientSecretSecret"`
	Scopes             []string `json:"scopes"`
}

type gitSpec struct {
	Vault string        `json:"vault"`
	Admin *gitAdminSpec `json:"admin"`
	OIDC  *gitOIDCSpec  `json:"oidc"`
}

type gitProvider struct {
	*simpleProvider
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func parseGitSpec(raw json.RawMessage) (gitSpec, error) {
	var spec gitSpec
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, fmt.Errorf("spec git invalide: %w", err)
		}
	}
	if spec.Admin != nil {
		if strings.TrimSpace(spec.Admin.Username) == "" || strings.TrimSpace(spec.Admin.Email) == "" || strings.TrimSpace(spec.Admin.PasswordSecret) == "" {
			return spec, errors.New("spec.admin requiert username, email et passwordSecret")
		}
	}
	if spec.OIDC != nil {
		if strings.TrimSpace(spec.OIDC.Name) == "" || strings.TrimSpace(spec.OIDC.Issuer) == "" || strings.TrimSpace(spec.OIDC.ClientID) == "" || strings.TrimSpace(spec.OIDC.ClientSecretSecret) == "" {
			return spec, errors.New("spec.oidc requiert name, issuer, clientId et clientSecretSecret")
		}
	}
	return spec, nil
}

func (p *gitProvider) revealVaultSecret(ctx context.Context, r domain.Resource, vault domain.Resource, name string) (string, error) {
	if !vaultSecretNameRE.MatchString(name) {
		return "", fmt.Errorf("nom de secret invalide: %s", name)
	}
	ref := vault.SecretRefs[name]
	if ref == "" {
		return "", fmt.Errorf("secret %q introuvable dans le KeyVault %q", name, vault.Name)
	}
	plain, err := p.sec.Reveal(ctx, r.TenantUID, ref)
	if err != nil {
		return "", fmt.Errorf("secret %q introuvable dans le KeyVault %q: %w", name, vault.Name, err)
	}
	return string(plain), nil
}

func outputHasLineToken(out []byte, token string) bool {
	for _, line := range strings.Split(string(out), "\n") {
		for _, field := range strings.Fields(line) {
			if strings.Trim(field, ",") == token {
				return true
			}
		}
	}
	return false
}

func copyOutputs(in map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (p *gitProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	spec, err := parseGitSpec(r.Spec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	if spec.Admin == nil && spec.OIDC == nil {
		return p.simpleProvider.Apply(ctx, op, r)
	}
	vault, err := p.findVaultResource(ctx, r, spec.Vault)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	var adminPassword, oidcSecret string
	if spec.Admin != nil {
		adminPassword, err = p.revealVaultSecret(ctx, r, vault, spec.Admin.PasswordSecret)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
	}
	if spec.OIDC != nil {
		oidcSecret, err = p.revealVaultSecret(ctx, r, vault, spec.OIDC.ClientSecretSecret)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
	}
	status, out, refs, err := p.simpleProvider.Apply(ctx, op, r)
	if err != nil {
		return status, out, refs, err
	}
	outputs := copyOutputs(out)

	if spec.Admin != nil {
		listOut, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "user", "list"}, nil, nil)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user list: %w", err)
		}
		exists := outputHasLineToken(listOut, spec.Admin.Username)
		if !exists {
			cmd := []string{"forgejo", "admin", "user", "create", "--username", spec.Admin.Username, "--email", spec.Admin.Email, "--admin", "--must-change-password=false"}
			env := map[string]string{"FORGEJO_ADMIN_PASSWORD": adminPassword}
			if _, err := p.execInResource(ctx, r, cmd, env, []byte(adminPassword)); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user create: %w", err)
			}
		} else {
			storedEmail, _ := r.Outputs["gitAdminEmail"].(string)
			if storedEmail != spec.Admin.Email {
				cmd := []string{"forgejo", "admin", "user", "edit", "--username", spec.Admin.Username, "--email", spec.Admin.Email}
				if _, err := p.execInResource(ctx, r, cmd, nil, nil); err != nil {
					return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user edit: %w", err)
				}
			}
			storedHash, _ := r.Outputs["gitAdminPasswordHash"].(string)
			if storedHash != sha256Hex(adminPassword) {
				cmd := []string{"forgejo", "admin", "user", "change-password", "--username", spec.Admin.Username}
				env := map[string]string{"FORGEJO_ADMIN_PASSWORD": adminPassword}
				if _, err := p.execInResource(ctx, r, cmd, env, []byte(adminPassword)); err != nil {
					return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user change-password: %w", err)
				}
			}
		}
		outputs["gitAdminUser"] = spec.Admin.Username
		outputs["gitAdminEmail"] = spec.Admin.Email
		outputs["gitAdminPasswordHash"] = sha256Hex(adminPassword)
	}

	if spec.OIDC != nil {
		listOut, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "auth", "list"}, nil, nil)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin auth list: %w", err)
		}
		exists := outputHasLineToken(listOut, spec.OIDC.Name)
		discovery := strings.TrimRight(spec.OIDC.Issuer, "/") + "/.well-known/openid-configuration"
		scopes := strings.Join(spec.OIDC.Scopes, ",")
		secretHash := sha256Hex(oidcSecret)
		needsUpdate := !exists
		if exists {
			storedIssuer, _ := r.Outputs["gitOIDCIssuer"].(string)
			storedClient, _ := r.Outputs["gitOIDCClientID"].(string)
			storedScopes, _ := r.Outputs["gitOIDCScopes"].(string)
			storedHash, _ := r.Outputs["gitOIDCSecretHash"].(string)
			needsUpdate = storedIssuer != spec.OIDC.Issuer || storedClient != spec.OIDC.ClientID || storedScopes != scopes || storedHash != secretHash
		}
		if needsUpdate {
			subcmd := "update-oauth"
			if !exists {
				subcmd = "add-oauth"
			}
			cmd := []string{"forgejo", "admin", "auth", subcmd, "--name", spec.OIDC.Name, "--provider", "openidConnect", "--key", spec.OIDC.ClientID, "--auto-discover-url", discovery}
			if scopes != "" {
				cmd = append(cmd, "--scopes", scopes)
			}
			env := map[string]string{"FORGEJO_OIDC_CLIENT_SECRET": oidcSecret}
			if _, err := p.execInResource(ctx, r, cmd, env, []byte(oidcSecret)); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin auth %s: %w", subcmd, err)
			}
		}
		outputs["gitOIDCName"] = spec.OIDC.Name
		outputs["gitOIDCIssuer"] = spec.OIDC.Issuer
		outputs["gitOIDCClientID"] = spec.OIDC.ClientID
		outputs["gitOIDCScopes"] = scopes
		outputs["gitOIDCSecretHash"] = secretHash
	}
	return status, outputs, refs, nil
}

func (p *gitProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	status, err := p.simpleProvider.Observe(ctx, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || status.Health != "Healthy" {
		return status, err
	}
	spec, err := parseGitSpec(r.Spec)
	if err != nil {
		return status, err
	}
	if spec.Admin == nil && spec.OIDC == nil {
		return status, nil
	}
	if spec.Admin != nil {
		out, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "user", "list"}, nil, nil)
		if err != nil {
			return status, fmt.Errorf("forgejo admin user list: %w", err)
		}
		if !outputHasLineToken(out, spec.Admin.Username) {
			status.Health = "Degraded"
			return status, nil
		}
	}
	if spec.OIDC != nil {
		out, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "auth", "list"}, nil, nil)
		if err != nil {
			return status, fmt.Errorf("forgejo admin auth list: %w", err)
		}
		if !outputHasLineToken(out, spec.OIDC.Name) {
			status.Health = "Degraded"
			return status, nil
		}
	}
	return status, nil
}

func (p *gitProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(action, "rotate-secret") {
		return p.Apply(ctx, op, r)
	}
	return p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
}

var _ resources.Provider = (*gitProvider)(nil)
