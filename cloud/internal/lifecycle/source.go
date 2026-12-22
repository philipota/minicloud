package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type ReleaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

type GitHubRelease struct {
	TagName string         `json:"tag_name"`
	Assets  []ReleaseAsset `json:"assets"`
}

type FetchedArchive struct {
	Path    string
	Version string
	Sum     string
	Cleanup func()
}

func defaultHTTP() *http.Client { return &http.Client{Timeout: 60 * time.Second} }

func githubAPIBase() string {
	if v := strings.TrimSpace(os.Getenv("MINICLOUD_GITHUB_API_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "https://api.github.com"
}

func fetchBytes(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	if client == nil {
		client = defaultHTTP()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "minicloud")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d pour %s", res.StatusCode, rawURL)
	}
	return io.ReadAll(io.LimitReader(res.Body, 512<<20))
}

func downloadToTemp(ctx context.Context, client *http.Client, rawURL, version, goos, goarch string) (*FetchedArchive, error) {
	data, err := fetchBytes(ctx, client, rawURL)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "minicloud-download-*")
	if err != nil {
		return nil, err
	}
	name := ArchiveName(version, goos, goarch)
	path := filepath.Join(tmp, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		os.RemoveAll(tmp)
		return nil, err
	}
	return &FetchedArchive{Path: path, Version: version, Cleanup: func() { _ = os.RemoveAll(tmp) }}, nil
}

func githubRepoPath(repo string) (string, error) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return "", errors.New("dépôt GitHub requis")
	}
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", fmt.Errorf("dépôt GitHub invalide (owner/repo attendu): %q", repo)
	}
	return url.PathEscape(strings.TrimSpace(parts[0])) + "/" + url.PathEscape(strings.TrimSpace(parts[1])), nil
}

// ResolveGitHubRelease finds a release tagged minicloud-v* and verified assets.
func ResolveGitHubRelease(ctx context.Context, client *http.Client, repo, version string) (*FetchedArchive, error) {
	repoPath, err := githubRepoPath(repo)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = defaultHTTP()
	}
	base := githubAPIBase()
	var release GitHubRelease
	if version == "" || strings.EqualFold(version, "latest") {
		raw, err := fetchBytes(ctx, client, base+"/repos/"+repoPath+"/releases?per_page=50")
		if err != nil {
			return nil, err
		}
		var list []GitHubRelease
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		found := false
		for _, rel := range list {
			if strings.HasPrefix(rel.TagName, "minicloud-v") {
				release = rel
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("aucune release MiniCloud trouvée")
		}
	} else {
		tag := version
		if !strings.HasPrefix(tag, "minicloud-v") {
			tag = "minicloud-v" + strings.TrimPrefix(tag, "v")
		}
		raw, err := fetchBytes(ctx, client, base+"/repos/"+repoPath+"/releases/tags/"+url.PathEscape(tag))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &release); err != nil {
			return nil, err
		}
	}
	ver := strings.TrimPrefix(release.TagName, "minicloud-v")
	if !versionRE.MatchString(ver) {
		return nil, fmt.Errorf("tag de release invalide: %s", release.TagName)
	}
	if version != "" && !strings.EqualFold(version, "latest") {
		requested := strings.TrimPrefix(version, "v")
		if requested != ver {
			return nil, fmt.Errorf("version demandée %s différente de la release %s", version, ver)
		}
	}
	wantArchive := ArchiveName(ver, runtime.GOOS, runtime.GOARCH)
	var archiveURL, sumsURL string
	for _, asset := range release.Assets {
		switch asset.Name {
		case wantArchive:
			archiveURL = asset.URL
		case ChecksumsName():
			sumsURL = asset.URL
		}
	}
	if archiveURL == "" || sumsURL == "" {
		return nil, fmt.Errorf("assets %s / %s absents de la release", wantArchive, ChecksumsName())
	}
	sums, err := fetchBytes(ctx, client, sumsURL)
	if err != nil {
		return nil, err
	}
	sum, err := ChecksumFor(string(sums), wantArchive)
	if err != nil {
		return nil, err
	}
	fetched, err := downloadToTemp(ctx, client, archiveURL, ver, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	if err := VerifyChecksum(fetched.Path, sum); err != nil {
		fetched.Cleanup()
		return nil, err
	}
	fetched.Sum = sum
	return fetched, nil
}

func ResolveArchive(ctx context.Context, client *http.Client, archive, sha, repo, version string) (*FetchedArchive, error) {
	archive = strings.TrimSpace(archive)
	if archive == "" {
		return ResolveGitHubRelease(ctx, client, repo, version)
	}
	if strings.HasPrefix(archive, "http://") || strings.HasPrefix(archive, "https://") {
		data, err := fetchBytes(ctx, client, archive)
		if err != nil {
			return nil, err
		}
		u, _ := url.Parse(archive)
		name := filepath.Base(u.Path)
		tmp, err := os.MkdirTemp("", "minicloud-archive-*")
		if err != nil {
			return nil, err
		}
		path := filepath.Join(tmp, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			os.RemoveAll(tmp)
			return nil, err
		}
		if sha == "" {
			os.RemoveAll(tmp)
			return nil, errors.New("--sha256 requis pour une archive distante")
		}
		if err := VerifyChecksum(path, sha); err != nil {
			os.RemoveAll(tmp)
			return nil, err
		}
		return &FetchedArchive{Path: path, Version: strings.TrimPrefix(version, "v"), Sum: sha, Cleanup: func() { _ = os.RemoveAll(tmp) }}, nil
	}
	if _, err := os.Stat(archive); err != nil {
		return nil, fmt.Errorf("archive introuvable: %w", err)
	}
	if sha != "" {
		if err := VerifyChecksum(archive, sha); err != nil {
			return nil, err
		}
	}
	return &FetchedArchive{Path: archive, Version: strings.TrimPrefix(version, "v"), Sum: sha, Cleanup: func() {}}, nil
}

func archiveVersion(fetched *FetchedArchive, requested string) (string, error) {
	version := ""
	if fetched != nil {
		version = strings.TrimSpace(fetched.Version)
	}
	if version == "" || strings.EqualFold(version, "latest") {
		peeked, err := PeekArchiveVersion(fetched.Path)
		if err != nil {
			return "", fmt.Errorf("lecture de la version de l'archive: %w", err)
		}
		version = peeked
	}
	version = strings.TrimPrefix(version, "v")
	if version == "" || strings.EqualFold(version, "latest") {
		version = strings.TrimPrefix(strings.TrimSpace(requested), "v")
	}
	if !versionRE.MatchString(version) {
		return "", fmt.Errorf("version invalide: %q", version)
	}
	return version, nil
}

func runtimeGOOS() string   { return runtime.GOOS }
func runtimeGOARCH() string { return runtime.GOARCH }
