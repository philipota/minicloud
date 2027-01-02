package providers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/store"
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
	GroupClaim         string   `json:"groupClaim,omitempty"`
	AdminGroup         string   `json:"adminGroup,omitempty"`
	Enabled            *bool    `json:"enabled,omitempty"`
	// Managed requests the identity-managed OIDC client (EnsureGitClient /
	// EnsureDriveClient) instead of a static clientId/clientSecretSecret pair.
	Managed *bool `json:"managed,omitempty"`
}

const (
	defaultGitOIDCGroupClaim = "groups"
	defaultGitOIDCAdminGroup = "admins"
)

func gitOIDCGroupClaim(oidc *gitOIDCSpec) string {
	if oidc != nil {
		if claim := strings.TrimSpace(oidc.GroupClaim); claim != "" {
			return claim
		}
	}
	return defaultGitOIDCGroupClaim
}

func gitOIDCAdminGroup(oidc *gitOIDCSpec) string {
	if oidc != nil {
		if group := strings.TrimSpace(oidc.AdminGroup); group != "" {
			return group
		}
	}
	return defaultGitOIDCAdminGroup
}

func gitOIDCEnabled(oidc *gitOIDCSpec) bool {
	return oidc != nil && (oidc.Enabled == nil || *oidc.Enabled)
}

// gitOIDCManaged reports whether the OIDC block requests the identity-managed
// client helper rather than a static clientId/clientSecretSecret pair.
func gitOIDCManaged(oidc *gitOIDCSpec) bool {
	return oidc != nil && oidc.Managed != nil && *oidc.Managed
}

type gitSpec struct {
	Vault string        `json:"vault"`
	Admin *gitAdminSpec `json:"admin"`
	OIDC  *gitOIDCSpec  `json:"oidc"`
}

type gitProvider struct {
	*simpleProvider
	apiBase func(r domain.Resource, outputs map[string]any) string
}

func defaultGitAPIBase(r domain.Resource, outputs map[string]any) string {
	return gitAPIBaseFor("", r, outputs)
}

func gitAPIBaseFor(stateDir string, r domain.Resource, outputs map[string]any) string {
	host, _ := outputs["host"].(string)
	if host == "" {
		host = "127.0.0.1"
	}
	port := sqlPort(outputs["port"])
	if port <= 0 {
		return ""
	}
	scheme := "http"
	if strings.TrimSpace(stateDir) != "" {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
}

func updateForgejoUserEmail(ctx context.Context, baseURL, username, password, email string) error {
	return updateForgejoUserEmailWithClient(ctx, baseURL, username, password, email, &http.Client{Timeout: 10 * time.Second})
}

func updateForgejoUserEmailWithClient(ctx context.Context, baseURL, username, password, email string, client *http.Client) error {
	if baseURL == "" {
		return errors.New("URL API Forgejo indisponible")
	}
	payload, _ := json.Marshal(map[string]string{"email": email})
	return retryForgejoAdminAPI(ctx, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPatch, strings.TrimRight(baseURL, "/")+"/api/v1/admin/users/"+url.PathEscape(username), bytes.NewReader(payload))
		if err != nil {
			return forgejoPermanentError("API Forgejo PATCH utilisateur: requête invalide")
		}
		req.SetBasicAuth(username, password)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			// Do not wrap the underlying error or URL: BasicAuth carries the
			// admin password and is never included in error messages.
			if ctx.Err() != nil {
				return forgejoPermanentError("API Forgejo PATCH utilisateur: requête échouée")
			}
			return forgejoRetryableError("API Forgejo PATCH utilisateur: requête échouée")
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			if resp.StatusCode >= 500 {
				return forgejoRetryableError("API Forgejo PATCH utilisateur: HTTP %d", resp.StatusCode)
			}
			return forgejoPermanentError("API Forgejo PATCH utilisateur: HTTP %d", resp.StatusCode)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	})
}

func authSourceID(listOut []byte, name string) string {
	for _, line := range strings.Split(string(listOut), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		for _, field := range fields {
			if strings.Trim(field, ",") == name {
				for _, candidate := range fields {
					if _, err := strconv.Atoi(candidate); err == nil {
						return candidate
					}
				}
				return ""
			}
		}
	}
	return ""
}

func preserveGitMetadata(r domain.Resource, out map[string]any) map[string]any {
	merged := copyOutputs(out)
	for _, key := range []string{
		"gitAdminUser", "gitAdminEmail", "gitAdminPasswordHash",
		"gitOIDCName", "gitOIDCIssuer", "gitOIDCClientID", "gitOIDCScopes", "gitOIDCSecretHash",
		"gitOIDCGroupClaim", "gitOIDCAdminGroup",
	} {
		if _, ok := merged[key]; !ok {
			if v, ok := r.Outputs[key]; ok {
				merged[key] = v
			}
		}
	}
	return merged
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
		if gitOIDCManaged(spec.OIDC) {
			if strings.TrimSpace(spec.OIDC.Name) == "" || strings.TrimSpace(spec.OIDC.Issuer) == "" {
				return spec, errors.New("spec.oidc requiert name et issuer")
			}
		} else if strings.TrimSpace(spec.OIDC.Name) == "" || strings.TrimSpace(spec.OIDC.Issuer) == "" || strings.TrimSpace(spec.OIDC.ClientID) == "" || strings.TrimSpace(spec.OIDC.ClientSecretSecret) == "" {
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

func (p *gitProvider) deleteGitAdmin(ctx context.Context, r domain.Resource, username string) error {
	_, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "user", "delete", "--username", username}, nil, nil)
	return err
}

func (p *gitProvider) deleteGitOIDC(ctx context.Context, r domain.Resource, name string) error {
	listOut, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "auth", "list"}, nil, nil)
	if err != nil {
		return err
	}
	id := authSourceID(listOut, name)
	if id == "" {
		return nil
	}
	_, err = p.execInResource(ctx, r, []string{"forgejo", "admin", "auth", "delete", "--id", id}, nil, nil)
	return err
}

func (p *gitProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	spec, err := parseGitSpec(r.Spec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	oidcDesired := gitOIDCEnabled(spec.OIDC)
	prevAdminUser, _ := r.Outputs["gitAdminUser"].(string)
	prevOIDCName, _ := r.Outputs["gitOIDCName"].(string)
	if spec.Admin == nil && !oidcDesired && prevAdminUser == "" && prevOIDCName == "" {
		return p.simpleProvider.Apply(ctx, op, r)
	}
	var adminPassword, oidcSecret string
	managedRefs := map[string]string{}
	if spec.Admin != nil || oidcDesired {
		vault, err := p.findVaultResource(ctx, r, spec.Vault)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		if spec.Admin != nil {
			adminPassword, err = p.revealVaultSecret(ctx, r, vault, spec.Admin.PasswordSecret)
			if err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
		}
		if oidcDesired {
			if gitOIDCManaged(spec.OIDC) {
				if p.st == nil {
					return domain.ResourceStatus{}, nil, nil, errors.New("git: store indisponible pour l'OIDC géré")
				}
				if _, err := p.st.EnsureGitClient(ctx, r.TenantUID); err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
				if strings.TrimSpace(spec.OIDC.ClientID) == "" {
					spec.OIDC.ClientID = store.GitManagedClientID
				}
				oidcSecret, err = ensureManagedOIDCClientSecret(ctx, p.simpleProvider, r, managedRefs, "gitOIDCClientSecret", spec.OIDC.ClientID)
				if err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
			} else {
				oidcSecret, err = p.revealVaultSecret(ctx, r, vault, spec.OIDC.ClientSecretSecret)
				if err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
			}
		}
	}
	status, out, refs, err := p.simpleProvider.Apply(ctx, op, r)
	if err != nil {
		return status, out, refs, err
	}
	outputs := preserveGitMetadata(r, out)
	refs = mergeRefs(r.SecretRefs, refs)
	for k, v := range managedRefs {
		refs[k] = v
	}

	if spec.Admin == nil {
		if prevAdminUser != "" {
			if err := p.deleteGitAdmin(ctx, r, prevAdminUser); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user delete: %w", err)
			}
			delete(outputs, "gitAdminUser")
			delete(outputs, "gitAdminEmail")
			delete(outputs, "gitAdminPasswordHash")
		}
		delete(outputs, "gitPrivacyReport")
	} else {
		if prevAdminUser != "" && prevAdminUser != spec.Admin.Username {
			if err := p.deleteGitAdmin(ctx, r, prevAdminUser); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user delete: %w", err)
			}
		}
		listOut, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "user", "list"}, nil, nil)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user list: %w", err)
		}
		exists := outputHasLineToken(listOut, spec.Admin.Username)
		newHash := sha256Hex(adminPassword)
		if !exists {
			// The admin password is read from stdin, never argv, so it never
			// appears in a process argument list.
			cmd := []string{"forgejo", "admin", "user", "create", "--username", spec.Admin.Username, "--email", spec.Admin.Email, "--admin", "--must-change-password=false"}
			if _, err := p.execInResource(ctx, r, cmd, nil, []byte(adminPassword)); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user create: %w", err)
			}
		} else {
			storedEmail, _ := r.Outputs["gitAdminEmail"].(string)
			storedHash, _ := r.Outputs["gitAdminPasswordHash"].(string)
			if storedHash != newHash {
				cmd := []string{"forgejo", "admin", "user", "change-password", "--username", spec.Admin.Username}
				if _, err := p.execInResource(ctx, r, cmd, nil, []byte(adminPassword)); err != nil {
					return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user change-password: %w", err)
				}
			}
			if storedEmail != spec.Admin.Email {
				base := ""
				if p.apiBase != nil {
					base = p.apiBase(r, outputs)
				} else {
					base = gitAPIBaseFor(p.stateDir, r, outputs)
				}
				if err := updateForgejoUserEmailWithClient(ctx, base, spec.Admin.Username, adminPassword, spec.Admin.Email, providerForgejoHTTPClient(p.stateDir, outputs, 10*time.Second)); err != nil {
					return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin user email update: %w", err)
				}
			}
		}
		outputs["gitAdminUser"] = spec.Admin.Username
		outputs["gitAdminEmail"] = spec.Admin.Email
		outputs["gitAdminPasswordHash"] = newHash

		// Reconcile pre-existing Forgejo entities to private visibility on
		// every Apply. The admin credentials are required for the Forgejo
		// admin API; without them the provider cannot enforce the migration.
		report, err := p.reconcileGitPrivacy(ctx, r, outputs, spec.Admin.Username, adminPassword)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		outputs["gitPrivacyReport"] = report
	}

	if !oidcDesired {
		if prevOIDCName != "" {
			if err := p.deleteGitOIDC(ctx, r, prevOIDCName); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin auth delete: %w", err)
			}
			for _, key := range []string{"gitOIDCName", "gitOIDCIssuer", "gitOIDCClientID", "gitOIDCScopes", "gitOIDCSecretHash", "gitOIDCGroupClaim", "gitOIDCAdminGroup"} {
				delete(outputs, key)
			}
		}
	} else {
		if prevOIDCName != "" && prevOIDCName != spec.OIDC.Name {
			if err := p.deleteGitOIDC(ctx, r, prevOIDCName); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin auth delete: %w", err)
			}
		}
		listOut, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "auth", "list"}, nil, nil)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin auth list: %w", err)
		}
		exists := outputHasLineToken(listOut, spec.OIDC.Name)
		sourceID := authSourceID(listOut, spec.OIDC.Name)
		discovery := strings.TrimRight(spec.OIDC.Issuer, "/") + "/.well-known/openid-configuration"
		scopes := strings.Join(spec.OIDC.Scopes, ",")
		groupClaim := gitOIDCGroupClaim(spec.OIDC)
		adminGroup := gitOIDCAdminGroup(spec.OIDC)
		secretHash := sha256Hex(oidcSecret)
		needsUpdate := !exists
		if exists {
			storedIssuer, _ := r.Outputs["gitOIDCIssuer"].(string)
			storedClient, _ := r.Outputs["gitOIDCClientID"].(string)
			storedScopes, _ := r.Outputs["gitOIDCScopes"].(string)
			storedHash, _ := r.Outputs["gitOIDCSecretHash"].(string)
			storedGroupClaim, _ := r.Outputs["gitOIDCGroupClaim"].(string)
			storedAdminGroup, _ := r.Outputs["gitOIDCAdminGroup"].(string)
			needsUpdate = storedIssuer != spec.OIDC.Issuer || storedClient != spec.OIDC.ClientID || storedScopes != scopes || storedHash != secretHash ||
				storedGroupClaim != groupClaim || storedAdminGroup != adminGroup
		}
		if needsUpdate {
			subcmd := "update-oauth"
			if !exists {
				subcmd = "add-oauth"
			}
			cmd := []string{"forgejo", "admin", "auth", subcmd}
			if exists && sourceID != "" {
				cmd = append(cmd, "--id", sourceID)
			}
			cmd = append(cmd, "--name", spec.OIDC.Name, "--provider", "openidConnect", "--key", spec.OIDC.ClientID, "--secret", oidcSecret, "--auto-discover-url", discovery)
			if scopes != "" {
				cmd = append(cmd, "--scopes", scopes)
			}
			cmd = append(cmd, "--group-claim-name", groupClaim, "--admin-group", adminGroup)
			// NOTE: unlike `forgejo admin user create`, the auth add-oauth/update-oauth
			// subcommands read the OAuth client secret only from the --secret CLI flag;
			// Forgejo has no stdin or environment fallback for it (Forgejo #15687/#15688).
			// The secret therefore has to be passed on the command line here. Migrate to
			// a secret file or API once Forgejo supports one.
			if _, err := p.execInResource(ctx, r, cmd, nil, nil); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("forgejo admin auth %s: %w", subcmd, err)
			}
		}
		outputs["gitOIDCName"] = spec.OIDC.Name
		outputs["gitOIDCIssuer"] = spec.OIDC.Issuer
		outputs["gitOIDCClientID"] = spec.OIDC.ClientID
		outputs["gitOIDCScopes"] = scopes
		outputs["gitOIDCSecretHash"] = secretHash
		outputs["gitOIDCGroupClaim"] = groupClaim
		outputs["gitOIDCAdminGroup"] = adminGroup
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
	if spec.Admin != nil {
		out, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "user", "list"}, nil, nil)
		if err != nil {
			return status, fmt.Errorf("forgejo admin user list: %w", err)
		}
		if !outputHasLineToken(out, spec.Admin.Username) {
			status.Health = "Degraded"
			return status, nil
		}
		if storedEmail, _ := r.Outputs["gitAdminEmail"].(string); storedEmail != "" && storedEmail != spec.Admin.Email {
			status.Health = "Degraded"
		}
	}
	if gitOIDCEnabled(spec.OIDC) {
		out, err := p.execInResource(ctx, r, []string{"forgejo", "admin", "auth", "list"}, nil, nil)
		if err != nil {
			return status, fmt.Errorf("forgejo admin auth list: %w", err)
		}
		if !outputHasLineToken(out, spec.OIDC.Name) {
			status.Health = "Degraded"
			return status, nil
		}
		if storedIssuer, _ := r.Outputs["gitOIDCIssuer"].(string); storedIssuer != "" && storedIssuer != spec.OIDC.Issuer {
			status.Health = "Degraded"
		}
	}
	return status, nil
}

func (p *gitProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(action, "rotate-secret") {
		status, out, refs, err := p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
		if err != nil {
			return status, out, refs, err
		}
		rCopy := r
		rCopy.Outputs = preserveGitMetadata(r, out)
		rCopy.SecretRefs = mergeRefs(r.SecretRefs, refs)
		return p.Apply(ctx, op, rCopy)
	}
	return p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
}

var _ resources.Provider = (*gitProvider)(nil)
