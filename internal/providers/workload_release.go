package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/releases"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

type workloadReleaseSpec struct {
	Forge      string `json:"forge"`
	Repository string `json:"repository"`
	Asset      string `json:"asset,omitempty"`
	Track      string `json:"track,omitempty"`
}

func validateWorkloadReleaseSpec(rel *workloadReleaseSpec) error {
	if rel == nil {
		return nil
	}
	if strings.TrimSpace(rel.Forge) == "" || strings.ContainsAny(rel.Forge, " \t\r\n\x00/\\") {
		return fmt.Errorf("release.forge invalide: %q", rel.Forge)
	}
	if strings.TrimSpace(rel.Repository) == "" || strings.ContainsAny(rel.Repository, " \t\r\n\x00\\") || strings.Count(strings.Trim(rel.Repository, "/"), "/") != 1 {
		return fmt.Errorf("release.repository invalide (owner/repo attendu): %q", rel.Repository)
	}
	if asset := strings.TrimSpace(rel.Asset); asset != "" && (strings.ContainsAny(asset, "/\\ \t\r\n\x00") || strings.Contains(asset, "..")) {
		return fmt.Errorf("release.asset invalide: %q", rel.Asset)
	}
	track := strings.ToLower(strings.TrimSpace(rel.Track))
	if track != "" && track != "stable" {
		return fmt.Errorf("release.track non supporté: %q", rel.Track)
	}
	return nil
}

func validateWorkloadImageSource(image string, rel *workloadReleaseSpec) error {
	if rel != nil {
		if strings.TrimSpace(image) != "" {
			return errors.New("spec.image et spec.release sont mutuellement exclusifs")
		}
		return validateWorkloadReleaseSpec(rel)
	}
	if strings.TrimSpace(image) == "" {
		return errors.New("spec.image ou spec.release requis")
	}
	return nil
}

func gitResourceBaseURL(stateDir string, outputs map[string]any) string {
	// Prefer the locally published host/port so providers and runners do not
	// depend on internal DNS resolution for the Forgejo pod.
	if port := sqlPort(outputs["port"]); port > 0 {
		host, _ := outputs["host"].(string)
		if strings.TrimSpace(host) == "" {
			host = "127.0.0.1"
		}
		scheme := "http"
		if strings.TrimSpace(stateDir) != "" {
			scheme = "https"
		}
		return scheme + "://" + net.JoinHostPort(strings.TrimSpace(host), fmt.Sprintf("%d", port))
	}
	if raw, _ := outputs["internalUrl"].(string); strings.TrimSpace(raw) != "" {
		if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
			return strings.TrimRight(strings.TrimSpace(raw), "/")
		}
	}
	return ""
}

func resolveGitAdminAuth(ctx context.Context, st *store.Store, sec *secrets.Service, r domain.Resource, forgeRef string) (*domain.Resource, string, string, error) {
	if st == nil || sec == nil {
		return nil, "", "", errors.New("release: store ou secrets indisponible")
	}
	list, err := st.ListResources(ctx, r.TenantUID, r.ProjectUID, "")
	if err != nil {
		return nil, "", "", err
	}
	var git *domain.Resource
	for i := range list {
		x := &list[i]
		if x.TenantUID != r.TenantUID || x.ProjectUID != r.ProjectUID || x.Provider != "dev" || x.Type != "git" {
			continue
		}
		if x.UID == forgeRef || x.Name == forgeRef || x.ID == forgeRef || fmt.Sprintf("%s/%s/%s", x.Provider, x.Type, x.Name) == forgeRef {
			git = x
			break
		}
	}
	if git == nil {
		return nil, "", "", fmt.Errorf("release.forge %q introuvable dans le projet", forgeRef)
	}
	var gitSpec struct {
		Vault string `json:"vault"`
		Admin *struct {
			Username       string `json:"username"`
			PasswordSecret string `json:"passwordSecret"`
		} `json:"admin"`
	}
	if err := json.Unmarshal(git.Spec, &gitSpec); err != nil {
		return nil, "", "", fmt.Errorf("spec git invalide: %w", err)
	}
	if gitSpec.Admin == nil || strings.TrimSpace(gitSpec.Admin.Username) == "" || strings.TrimSpace(gitSpec.Admin.PasswordSecret) == "" {
		return nil, "", "", errors.New("release: compte admin Forgejo requis sur la ressource dev/git")
	}
	var vault *domain.Resource
	for i := range list {
		x := &list[i]
		if x.TenantUID != r.TenantUID || x.ProjectUID != r.ProjectUID || x.Provider != "security" || x.Type != "keyvault" {
			continue
		}
		if gitSpec.Vault == "" || x.Name == gitSpec.Vault {
			if vault != nil && gitSpec.Vault == "" {
				return nil, "", "", errors.New("plusieurs KeyVault dans le projet: préciser spec.vault sur dev/git")
			}
			vault = x
		}
	}
	if vault == nil {
		return nil, "", "", fmt.Errorf("KeyVault introuvable: %s", gitSpec.Vault)
	}
	ref := vault.SecretRefs[strings.TrimSpace(gitSpec.Admin.PasswordSecret)]
	if ref == "" {
		return nil, "", "", fmt.Errorf("secret admin Forgejo introuvable: %s", gitSpec.Admin.PasswordSecret)
	}
	plain, err := sec.Reveal(ctx, r.TenantUID, ref)
	if err != nil {
		return nil, "", "", err
	}
	return git, strings.TrimSpace(gitSpec.Admin.Username), string(plain), nil
}

func resolveWorkloadRelease(ctx context.Context, st *store.Store, sec *secrets.Service, stateDir string, r domain.Resource, rel *workloadReleaseSpec) (releases.ReleaseInfo, error) {
	if err := validateWorkloadReleaseSpec(rel); err != nil {
		return releases.ReleaseInfo{}, err
	}
	git, adminUser, adminPassword, err := resolveGitAdminAuth(ctx, st, sec, r, rel.Forge)
	if err != nil {
		return releases.ReleaseInfo{}, err
	}
	baseURL := gitResourceBaseURL(stateDir, git.Outputs)
	if baseURL == "" {
		return releases.ReleaseInfo{}, errors.New("release: URL API Forgejo introuvable")
	}
	keyPath := filepath.Join(strings.TrimSpace(stateDir), "release-attestation.key")
	key, err := releases.LoadOrCreateKey(keyPath)
	if err != nil {
		return releases.ReleaseInfo{}, err
	}
	client := &releases.ForgejoClient{
		BaseURL: baseURL, Username: adminUser, Password: adminPassword,
		HTTPClient: providerForgejoHTTPClient(stateDir, git.Outputs, 30*time.Second),
	}
	tenant, project := strings.TrimSpace(r.Tenant), strings.TrimSpace(r.Project)
	if tenant == "" {
		tenant = r.TenantUID
	}
	if project == "" {
		project = r.ProjectUID
	}
	return client.Resolve(ctx, rel.Repository, rel.Asset, key, tenant, project)
}

func releaseOutputs(rel releases.ReleaseInfo) map[string]any {
	return map[string]any{
		"releaseTag": rel.Tag, "releaseVersion": rel.Version,
		"imageDigest": rel.Digest, "releaseTask": rel.Task,
	}
}
