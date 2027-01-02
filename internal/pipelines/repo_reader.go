package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

// RepoReader reads a repository file at an exact git reference/SHA. It is used
// by the CI policy to verify the workflow that triggered a build before
// issuing registry push credentials or a release attestation.
type RepoReader interface {
	ReadFileAtRef(ctx context.Context, repository, path, ref string) ([]byte, error)
}

// ForgejoRepoReader reads files from a Forgejo repository through the API.
type ForgejoRepoReader struct {
	BaseURL    string
	Token      string
	Username   string
	Password   string
	HTTPClient *http.Client
}

func (r *ForgejoRepoReader) client() *http.Client {
	if r != nil && r.HTTPClient != nil {
		return r.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (r *ForgejoRepoReader) ReadFileAtRef(ctx context.Context, repository, path, ref string) ([]byte, error) {
	if r == nil {
		return nil, errors.New("pipelines: lecteur Forgejo requis")
	}
	owner, name, err := splitRepository(repository)
	if err != nil {
		return nil, err
	}
	path = strings.Trim(strings.TrimSpace(path), "/")
	ref = strings.TrimSpace(ref)
	if path == "" || strings.Contains(path, "..") || strings.ContainsAny(path, "\\\r\n\x00") {
		return nil, fmt.Errorf("pipelines: chemin de fichier invalide: %q", path)
	}
	if ref == "" || strings.ContainsAny(ref, "\r\n\x00 ") {
		return nil, errors.New("pipelines: référence git invalide")
	}
	base := strings.TrimRight(strings.TrimSpace(r.BaseURL), "/")
	if base == "" {
		return nil, errors.New("pipelines: URL Forgejo requise")
	}
	segments := strings.Split(path, "/")
	for i := range segments {
		segments[i] = url.PathEscape(segments[i])
	}
	endpoint := base + "/api/v1/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name) +
		"/raw/" + strings.Join(segments, "/") + "?ref=" + url.QueryEscape(ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(r.Username) != "" {
		req.SetBasicAuth(strings.TrimSpace(r.Username), r.Password)
	} else if strings.TrimSpace(r.Token) != "" {
		req.Header.Set("Authorization", "token "+strings.TrimSpace(r.Token))
	}
	resp, err := r.client().Do(req)
	if err != nil {
		return nil, errors.New("pipelines: lecture dépôt Forgejo impossible")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil, fmt.Errorf("pipelines: lecture dépôt Forgejo HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, errors.New("pipelines: lecture dépôt Forgejo interrompue")
	}
	return raw, nil
}

func splitRepository(repository string) (string, string, error) {
	parts := strings.Split(strings.Trim(strings.TrimSpace(repository), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(repository, " \t\r\n\x00\\") {
		return "", "", fmt.Errorf("pipelines: dépôt invalide (owner/repo attendu): %q", repository)
	}
	return parts[0], parts[1], nil
}

// IsRefProtected verifies via the Forgejo API that the repository has a tag or
// branch protection rule matching ref. Forgejo 15/16 emits ref_protected=false
// in Actions OIDC tokens even when protection is configured, so MiniCloud
// performs this authoritative server-side check instead of blindly trusting
// the claim.
func (r *ForgejoRepoReader) IsRefProtected(ctx context.Context, repository, ref string) (bool, error) {
	if r == nil {
		return false, errors.New("pipelines: lecteur Forgejo requis")
	}
	owner, name, err := splitRepository(repository)
	if err != nil {
		return false, err
	}
	ref = strings.TrimSpace(ref)
	var endpoint, kind, patternKey string
	switch {
	case strings.HasPrefix(ref, "refs/tags/"):
		kind, patternKey = "tag", "name_pattern"
		endpoint = "/tag_protections"
	case strings.HasPrefix(ref, "refs/heads/"):
		kind, patternKey = "branch", "rule_name"
		endpoint = "/branch_protections"
	default:
		return false, errors.New("pipelines: référence protégée non supportée")
	}
	base := strings.TrimRight(strings.TrimSpace(r.BaseURL), "/")
	if base == "" {
		return false, errors.New("pipelines: URL Forgejo requise")
	}
	rawURL := base + "/api/v1/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + endpoint
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(r.Username) != "" {
		req.SetBasicAuth(strings.TrimSpace(r.Username), r.Password)
	} else if strings.TrimSpace(r.Token) != "" {
		req.Header.Set("Authorization", "token "+strings.TrimSpace(r.Token))
	}
	resp, err := r.client().Do(req)
	if err != nil {
		return false, errors.New("pipelines: lecture protection Forgejo impossible")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return false, fmt.Errorf("pipelines: protection Forgejo HTTP %d", resp.StatusCode)
	}
	var rules []map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rules); err != nil {
		return false, errors.New("pipelines: réponse protection Forgejo invalide")
	}
	target := ref
	switch kind {
	case "tag":
		target = strings.TrimPrefix(ref, "refs/tags/")
	case "branch":
		target = strings.TrimPrefix(ref, "refs/heads/")
	}
	for _, rule := range rules {
		pattern, _ := rule[patternKey].(string)
		if pattern == "" {
			pattern, _ = rule["branch_name"].(string)
		}
		if pattern != "" && matchProtectionPattern(pattern, target) {
			return true, nil
		}
	}
	return false, nil
}

func matchProtectionPattern(pattern, name string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	if ok, err := path.Match(pattern, name); err == nil && ok {
		return true
	}
	if len(pattern) <= 256 && !strings.ContainsAny(pattern, "\r\n\x00") {
		if re, err := regexp.Compile("^(?:" + pattern + ")$"); err == nil && re.MatchString(name) {
			return true
		}
	}
	return false
}
