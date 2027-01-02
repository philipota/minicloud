package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Reclaimer removes unreferenced tags/manifests from the native MiniCloud
// registry through the distribution HTTP API, using a short-lived internal
// ES256 admin token signed by the control-plane registry signer.
type Reclaimer struct {
	BaseURL    string
	Service    string
	Signer     *Signer
	HTTPClient *http.Client
	TTL        time.Duration
	Now        func() time.Time
}

func (r *Reclaimer) client() *http.Client {
	if r != nil && r.HTTPClient != nil {
		return r.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (r *Reclaimer) token(ctx context.Context, access []Access) (string, error) {
	svc := &TokenService{Signer: r.Signer, Issuer: "minicloud", TTL: r.TTL, Now: r.Now}
	if svc.TTL <= 0 {
		svc.TTL = 5 * time.Minute
	}
	tok, _, err := svc.Issue("platform:registry-gc", r.Service, access)
	return tok, err
}

func (r *Reclaimer) request(ctx context.Context, method, path string, token string) ([]byte, http.Header, int, error) {
	base := strings.TrimRight(strings.TrimSpace(r.BaseURL), "/")
	if base == "" {
		return nil, nil, 0, errors.New("registry gc: endpoint registry absent")
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, nil)
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json")
	resp, err := r.client().Do(req)
	if err != nil {
		return nil, nil, 0, errors.New("registry gc: requête registry impossible")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return raw, resp.Header, resp.StatusCode, nil
}

func (r *Reclaimer) repositoryToken(ctx context.Context, repo string) (string, error) {
	return r.token(ctx, []Access{
		{Type: "registry", Name: "catalog", Actions: []string{"*"}},
		{Type: "repository", Name: repo, Actions: []string{"*"}},
	})
}

func (r *Reclaimer) listRepositories(ctx context.Context) ([]string, error) {
	tok, err := r.token(ctx, []Access{{Type: "registry", Name: "catalog", Actions: []string{"*"}}})
	if err != nil {
		return nil, err
	}
	raw, _, status, err := r.request(ctx, http.MethodGet, "/v2/_catalog", tok)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("registry gc: catalog HTTP %d", status)
	}
	var body struct {
		Repositories []string `json:"repositories"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, errors.New("registry gc: catalog invalide")
	}
	return body.Repositories, nil
}

func (r *Reclaimer) listTags(ctx context.Context, tok, repo string) ([]string, error) {
	raw, _, status, err := r.request(ctx, http.MethodGet, "/v2/"+url.PathEscape(repo)+"/tags/list", tok)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("registry gc: tags HTTP %d", status)
	}
	var body struct {
		Tags []string `json:"tags"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, errors.New("registry gc: tags invalides")
	}
	return body.Tags, nil
}

func (r *Reclaimer) manifestDigest(ctx context.Context, tok, repo, tag string) (string, error) {
	raw, headers, status, err := r.request(ctx, http.MethodGet, "/v2/"+url.PathEscape(repo)+"/manifests/"+url.PathEscape(tag), tok)
	if err != nil {
		return "", err
	}
	if status == http.StatusNotFound {
		return "", nil
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("registry gc: manifest HTTP %d", status)
	}
	digest := strings.TrimSpace(headers.Get("Docker-Content-Digest"))
	if digest == "" {
		sum := sha256Sum(raw)
		digest = "sha256:" + sum
	}
	return digest, nil
}

// PruneRegistry deletes unreferenced tags beyond the retention window. All
// digests present in referenced (workloads + rollbacks) are always preserved.
func (r *Reclaimer) PruneRegistry(ctx context.Context, referenced map[string]struct{}, keep int) (int, error) {
	if r == nil || r.Signer == nil || r.Signer.Key == nil {
		return 0, errors.New("registry gc: signer requis")
	}
	if keep <= 0 {
		keep = 10
	}
	repos, err := r.listRepositories(ctx)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		tok, err := r.repositoryToken(ctx, repo)
		if err != nil {
			return removed, err
		}
		tags, err := r.listTags(ctx, tok, repo)
		if err != nil {
			return removed, err
		}
		sort.Strings(tags)
		type candidate struct {
			tag    string
			digest string
		}
		var candidates []candidate
		for _, tag := range tags {
			digest, err := r.manifestDigest(ctx, tok, repo, tag)
			if err != nil {
				return removed, err
			}
			if digest == "" {
				continue
			}
			if _, ok := referenced[digest]; ok {
				continue
			}
			candidates = append(candidates, candidate{tag: tag, digest: digest})
		}
		if len(candidates) <= keep {
			continue
		}
		deleteList := candidates[:len(candidates)-keep]
		for _, item := range deleteList {
			_, _, status, err := r.request(ctx, http.MethodDelete, "/v2/"+url.PathEscape(repo)+"/manifests/"+url.PathEscape(item.digest), tok)
			if err != nil {
				return removed, err
			}
			if status == http.StatusAccepted || status == http.StatusOK || status == http.StatusNoContent || status == http.StatusNotFound {
				removed++
			}
		}
	}
	return removed, nil
}

func sha256Sum(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
