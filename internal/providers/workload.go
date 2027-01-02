package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/registry"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

type serviceConnectorSpec struct {
	Name     string `json:"name"`
	Resource string `json:"resource"`
}

var serviceConnectorNameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,62}$`)

func validateServiceConnectors(specs []serviceConnectorSpec) error {
	seen := map[string]bool{}
	for _, spec := range specs {
		name := strings.TrimSpace(spec.Name)
		if !serviceConnectorNameRE.MatchString(name) {
			return fmt.Errorf("serviceConnectors: nom invalide %q", spec.Name)
		}
		if seen[name] {
			return fmt.Errorf("serviceConnectors: nom dupliqué %q", name)
		}
		seen[name] = true
		resource := strings.TrimSpace(spec.Resource)
		if resource == "" || strings.Contains(resource, "..") || strings.ContainsAny(resource, " \t\r\n\x00\\") {
			return fmt.Errorf("serviceConnectors: ressource invalide pour %q: %q", name, spec.Resource)
		}
	}
	return nil
}

func isSensitiveConnectorKey(key string) bool {
	lower := strings.ToLower(key)
	for _, fragment := range []string{"secret", "password", "token", "private", "credential", "apikey"} {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}

func sanitizeConnectorValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			if isSensitiveConnectorKey(key) {
				continue
			}
			out[key] = sanitizeConnectorValue(item)
		}
		return out
	case []any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			out = append(out, sanitizeConnectorValue(item))
		}
		return out
	default:
		return value
	}
}

func sanitizeConnectorOutputs(outputs map[string]any) map[string]any {
	if outputs == nil {
		return map[string]any{}
	}
	out := map[string]any{}
	for key, value := range outputs {
		if isSensitiveConnectorKey(key) {
			continue
		}
		out[key] = sanitizeConnectorValue(value)
	}
	return out
}

func resolveServiceConnectors(ctx context.Context, st *store.Store, r domain.Resource, specs []serviceConnectorSpec) ([]byte, error) {
	if err := validateServiceConnectors(specs); err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("serviceConnectors: store indisponible")
	}
	list, err := st.ListResources(ctx, r.TenantUID, r.ProjectUID, "")
	if err != nil {
		return nil, err
	}
	payload := map[string]any{}
	for _, spec := range specs {
		name := strings.TrimSpace(spec.Name)
		ref := strings.TrimSpace(spec.Resource)
		var found *domain.Resource
		for i := range list {
			x := &list[i]
			if x.TenantUID != r.TenantUID || x.ProjectUID != r.ProjectUID {
				continue
			}
			if x.UID == ref || x.Name == ref || x.ID == ref ||
				fmt.Sprintf("%s/%s/%s", x.Provider, x.Type, x.Name) == ref {
				found = x
				break
			}
		}
		if found == nil {
			return nil, fmt.Errorf("serviceConnectors: ressource %q introuvable dans le projet", ref)
		}
		payload[name] = map[string]any{
			"resource": found.UID, "provider": found.Provider, "type": found.Type,
			"outputs": sanitizeConnectorOutputs(found.Outputs),
		}
	}
	return json.Marshal(payload)
}

func resolveImagePullSecret(ctx context.Context, st *store.Store, sec *secrets.Service, r domain.Resource, vaultName, secretName string) (string, error) {
	if st == nil || sec == nil {
		return "", fmt.Errorf("imagePullSecret: store ou secrets indisponible")
	}
	list, err := st.ListResources(ctx, r.TenantUID, r.ProjectUID, "")
	if err != nil {
		return "", err
	}
	var vault *domain.Resource
	for i := range list {
		x := &list[i]
		if x.Provider == "security" && x.Type == "keyvault" && x.TenantUID == r.TenantUID && x.ProjectUID == r.ProjectUID {
			if vaultName == "" || x.Name == vaultName {
				if vault != nil && vaultName == "" {
					return "", fmt.Errorf("plusieurs KeyVault dans le projet: préciser spec.vault")
				}
				vault = x
			}
		}
	}
	if vault == nil {
		return "", fmt.Errorf("KeyVault introuvable: %s", vaultName)
	}
	name := strings.TrimSpace(secretName)
	if !vaultSecretNameRE.MatchString(name) {
		return "", fmt.Errorf("nom de secret invalide: %s", secretName)
	}
	ref := vault.SecretRefs[name]
	if ref == "" {
		return "", fmt.Errorf("secret %q introuvable dans le KeyVault %q", name, vault.Name)
	}
	plain, err := sec.Reveal(ctx, r.TenantUID, ref)
	if err != nil {
		return "", fmt.Errorf("secret %q introuvable dans le KeyVault %q: %w", name, vault.Name, err)
	}
	if !json.Valid(plain) {
		return "", fmt.Errorf("imagePullSecret %q: contenu auth JSON invalide", name)
	}
	return string(plain), nil
}

// normalizeInternalRegistryImage maps legacy loopback/IP:port registry
// references to the canonical registry.<host> endpoint so image names never
// expose an IP address or an implementation port.
func normalizeInternalRegistryImage(stateDir, image string) string {
	image = strings.TrimSpace(image)
	dep, err := registry.LoadDeployment(stateDir)
	if err != nil || dep.HostPort <= 0 || !strings.Contains(image, "/") {
		return image
	}
	host, rest, _ := strings.Cut(image, "/")
	legacy := host == fmt.Sprintf("169.254.1.2:%d", dep.HostPort) ||
		host == fmt.Sprintf("127.0.0.1:%d", dep.HostPort) ||
		host == fmt.Sprintf("localhost:%d", dep.HostPort)
	endpoint := dep.EndpointHost()
	if legacy {
		if endpoint != "" {
			return endpoint + "/" + rest
		}
		return fmt.Sprintf("127.0.0.1:%d/%s", dep.HostPort, rest)
	}
	return image
}

func internalRegistryHost(stateDir, image string) string {
	dep, err := registry.LoadDeployment(stateDir)
	if err != nil || dep.HostPort <= 0 || !strings.Contains(image, "/") {
		return ""
	}
	host, _, _ := strings.Cut(image, "/")
	if endpoint := dep.EndpointHost(); endpoint != "" && strings.EqualFold(host, endpoint) {
		return endpoint
	}
	if host == fmt.Sprintf("127.0.0.1:%d", dep.HostPort) || host == fmt.Sprintf("169.254.1.2:%d", dep.HostPort) || host == fmt.Sprintf("localhost:%d", dep.HostPort) {
		if endpoint := dep.EndpointHost(); endpoint != "" {
			return endpoint
		}
		return fmt.Sprintf("127.0.0.1:%d", dep.HostPort)
	}
	return ""
}

// workloadRegistryAuth returns the image reference to pull and the authfile
// JSON. An explicit imagePullSecret is preserved; otherwise images from the
// platform's embedded registry receive an automatic read-scoped Podman
// credential (the token realm scopes the resulting pull token to the image
// repository).
func workloadRegistryAuth(stateDir string, r domain.Resource, image, explicitAuth string) (string, string) {
	image = normalizeInternalRegistryImage(stateDir, image)
	auth := strings.TrimSpace(explicitAuth)
	if auth != "" {
		return image, auth
	}
	host := internalRegistryHost(stateDir, image)
	if host == "" {
		return image, ""
	}
	raw, err := os.ReadFile(filepath.Join(strings.TrimSpace(stateDir), "provider-credentials.json"))
	if err != nil {
		return image, ""
	}
	var creds struct {
		Tenant       string `json:"tenant"`
		TenantUID    string `json:"tenantUid"`
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	if json.Unmarshal(raw, &creds) != nil || strings.TrimSpace(creds.ClientID) == "" || strings.TrimSpace(creds.ClientSecret) == "" {
		return image, ""
	}
	if creds.Tenant != "" && r.Tenant != "" && creds.Tenant != r.Tenant && creds.TenantUID != r.TenantUID {
		return image, ""
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(creds.ClientID + ":" + creds.ClientSecret))
	authJSON, err := json.Marshal(map[string]any{"auths": map[string]any{host: map[string]string{"auth": encoded}}})
	if err != nil {
		return image, ""
	}
	return image, string(authJSON)
}
