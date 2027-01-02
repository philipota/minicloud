package pipelines

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
