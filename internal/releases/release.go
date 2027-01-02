package releases

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const DefaultAssetName = "release.json"

var (
	digestRE  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	tagRE     = regexp.MustCompile(`^v[0-9][A-Za-z0-9._-]*$`)
	versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([+-][A-Za-z0-9._-]+)?$`)
)

type ReleaseInfo struct {
	Version      string `json:"version"`
	Image        string `json:"image"`
	Tag          string `json:"tag"`
	Digest       string `json:"digest"`
	SourceCommit string `json:"sourceCommit,omitempty"`
	Commit       string `json:"commit,omitempty"`
	Task         string `json:"task,omitempty"`
	TaskRef      string `json:"taskRef,omitempty"`
	Builder      string `json:"builder,omitempty"`
	Repository   string `json:"repository,omitempty"`
	Attestation  string `json:"attestation,omitempty"`
}

func (r ReleaseInfo) ImageRef() string {
	base := strings.TrimSpace(r.Image)
	if idx := strings.Index(base, "@"); idx >= 0 {
		base = base[:idx]
	}
	return base + "@" + strings.TrimSpace(r.Digest)
}

func ValidateDigest(digest string) error {
	if !digestRE.MatchString(strings.TrimSpace(digest)) {
		return fmt.Errorf("digest sha256 invalide: %q", digest)
	}
	return nil
}

func ValidateImageNamespace(image, tenant, project string) error {
	image = strings.TrimSpace(image)
	if image == "" || strings.ContainsAny(image, " \t\r\n\x00\\") || strings.Contains(image, "://") || strings.Contains(image, "..") {
		return fmt.Errorf("image invalide: %q", image)
	}
	parts := strings.Split(image, "/")
	if len(parts) != 4 {
		return fmt.Errorf("namespace image invalide (attendu registry/tenant/project/app): %q", image)
	}
	if strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) != tenant || strings.TrimSpace(parts[2]) != project || strings.TrimSpace(parts[3]) == "" {
		return fmt.Errorf("image hors namespace %s/%s: %q", tenant, project, image)
	}
	return nil
}

func canonicalRelease(r ReleaseInfo) ([]byte, error) {
	r.Attestation = ""
	return json.Marshal(r)
}

func Sign(key []byte, rel ReleaseInfo) (ReleaseInfo, error) {
	if len(key) == 0 {
		return ReleaseInfo{}, errors.New("clé d'attestation requise")
	}
	if err := ValidateDigest(rel.Digest); err != nil {
		return ReleaseInfo{}, err
	}
	payload, err := canonicalRelease(rel)
	if err != nil {
		return ReleaseInfo{}, err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	rel.Attestation = base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return rel, nil
}

func VerifyAttestation(key []byte, rel ReleaseInfo) error {
	if len(key) == 0 {
		return errors.New("clé d'attestation requise")
	}
	if strings.TrimSpace(rel.Attestation) == "" {
		return errors.New("attestation de release absente")
	}
	got, err := base64.RawURLEncoding.DecodeString(rel.Attestation)
	if err != nil {
		return errors.New("attestation de release invalide")
	}
	payload, err := canonicalRelease(rel)
	if err != nil {
		return err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	want := mac.Sum(nil)
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return errors.New("attestation de release invalide")
	}
	return nil
}

func ResolveReleaseBytes(raw, key []byte, tenant, project string) (ReleaseInfo, error) {
	var rel ReleaseInfo
	if err := json.Unmarshal(raw, &rel); err != nil {
		return ReleaseInfo{}, fmt.Errorf("release.json invalide: %w", err)
	}
	if !versionRE.MatchString(strings.TrimSpace(rel.Version)) || !tagRE.MatchString(strings.TrimSpace(rel.Tag)) {
		return ReleaseInfo{}, errors.New("version ou tag de release invalide")
	}
	if err := ValidateImageNamespace(rel.Image, tenant, project); err != nil {
		return ReleaseInfo{}, err
	}
	if err := ValidateDigest(rel.Digest); err != nil {
		return ReleaseInfo{}, err
	}
	if !IsStandardTask(rel.Task) {
		return ReleaseInfo{}, fmt.Errorf("tâche Pipelines standard requise pour la release: %q", rel.Task)
	}
	if strings.TrimSpace(rel.TaskRef) != "" {
		if err := ValidateTaskRef(rel.TaskRef); err != nil {
			return ReleaseInfo{}, err
		}
	}
	if strings.TrimSpace(rel.Commit) != "" {
		if err := ValidateCommit(rel.Commit); err != nil {
			return ReleaseInfo{}, err
		}
	}
	if err := VerifyAttestation(key, rel); err != nil {
		return ReleaseInfo{}, err
	}
	return rel, nil
}

type ForgejoAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type ForgejoRelease struct {
	ID         int64          `json:"id"`
	TagName    string         `json:"tag_name"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []ForgejoAsset `json:"assets"`
}

type ForgejoClient struct {
	BaseURL    string
	Token      string
	Username   string
	Password   string
	HTTPClient *http.Client
}

// LoadOrCreateKey loads the control-plane release attestation key (32 bytes),
// creating it atomically with 0600 permissions when absent.
func LoadOrCreateKey(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("chemin de clé d'attestation requis")
	}
	if raw, err := os.ReadFile(path); err == nil {
		if len(raw) != 32 {
			return nil, errors.New("clé d'attestation invalide")
		}
		return raw, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".attestation-*.tmp")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if _, err := tmp.Write(key); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		// Concurrent creation: reuse the winner's key if present.
		if existing, readErr := os.ReadFile(path); readErr == nil && len(existing) == 32 {
			return existing, nil
		}
		return nil, err
	}
	return key, nil
}

func (c *ForgejoClient) client() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func splitRepo(repo string) (string, string, error) {
	parts := strings.Split(strings.Trim(strings.TrimSpace(repo), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("dépôt invalide (owner/repo attendu): %q", repo)
	}
	return parts[0], parts[1], nil
}

func (c *ForgejoClient) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(c.Username) != "" {
		req.SetBasicAuth(strings.TrimSpace(c.Username), c.Password)
	} else if strings.TrimSpace(c.Token) != "" {
		req.Header.Set("Authorization", "token "+strings.TrimSpace(c.Token))
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil, fmt.Errorf("API Forgejo HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

func (c *ForgejoClient) LatestOfficialRelease(ctx context.Context, repo string) (*ForgejoRelease, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		return nil, errors.New("URL Forgejo requise")
	}
	raw, err := c.get(ctx, base+"/api/v1/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name)+"/releases?limit=50")
	if err != nil {
		return nil, err
	}
	var releases []ForgejoRelease
	if err := json.Unmarshal(raw, &releases); err != nil {
		return nil, fmt.Errorf("réponse releases Forgejo invalide: %w", err)
	}
	for i := range releases {
		rel := &releases[i]
		if rel.Draft || rel.Prerelease || !tagRE.MatchString(rel.TagName) {
			continue
		}
		return rel, nil
	}
	return nil, errors.New("aucune release officielle stable trouvée")
}

func (c *ForgejoClient) Resolve(ctx context.Context, repo, asset string, key []byte, tenant, project string) (ReleaseInfo, error) {
	if strings.TrimSpace(asset) == "" {
		asset = DefaultAssetName
	}
	release, err := c.LatestOfficialRelease(ctx, repo)
	if err != nil {
		return ReleaseInfo{}, err
	}
	var assetURL string
	for _, item := range release.Assets {
		if item.Name == asset {
			assetURL = item.BrowserDownloadURL
			break
		}
	}
	if assetURL == "" {
		return ReleaseInfo{}, fmt.Errorf("asset %s absent de la release %s", asset, release.TagName)
	}
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") + "/")
	if err != nil {
		return ReleaseInfo{}, err
	}
	ref, err := url.Parse(assetURL)
	if err != nil {
		return ReleaseInfo{}, err
	}
	resolvedAssetURL := base.ResolveReference(&url.URL{Path: ref.Path, RawQuery: ref.RawQuery})
	raw, err := c.get(ctx, resolvedAssetURL.String())
	if err != nil {
		return ReleaseInfo{}, err
	}
	rel, err := ResolveReleaseBytes(raw, key, tenant, project)
	if err != nil {
		return ReleaseInfo{}, err
	}
	if rel.Tag != release.TagName {
		return ReleaseInfo{}, fmt.Errorf("tag de release %s incohérent avec %s", rel.Tag, release.TagName)
	}
	if strings.TrimSpace(rel.Repository) != "" && strings.TrimSpace(rel.Repository) != strings.Trim(repo, "/") {
		return ReleaseInfo{}, fmt.Errorf("dépôt de release %q incohérent avec %q", rel.Repository, repo)
	}
	return rel, nil
}
