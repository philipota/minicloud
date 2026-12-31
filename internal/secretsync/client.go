package secretsync

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/msi"
)

// TokenSource returns a short-lived bearer token scoped to the KeyVault data
// plane. It never exposes secret values.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// AssertionTokenSource mints tokens from the control-plane token endpoint using
// the managed-identity certificate assertion built by internal/msi. The
// certificate and key are read from files mounted read-only into the
// secret-sync container only.
type AssertionTokenSource struct {
	TokenURL string
	// Audience optionally separates the assertion audience (public issuer URL)
	// from the endpoint URL used for the token request (internal control-plane
	// loopback address reachable without public edge).
	Audience      string
	ClientID      string
	Scope         string // "resource" requested from the token endpoint
	CertFile      string
	FullChainFile string
	KeyFile       string
	CAFile        string
	HTTPClient    *http.Client
	Now           func() time.Time

	mu        sync.Mutex
	accessTok string
	expiresAt time.Time
	stamp     string
}

func (s *AssertionTokenSource) Token(ctx context.Context) (string, error) {
	if strings.TrimSpace(s.TokenURL) == "" {
		return "", errors.New("url de jeton requise")
	}
	if strings.TrimSpace(s.ClientID) == "" {
		return "", errors.New("client_id requis")
	}
	scope := strings.TrimSpace(s.Scope)
	if scope == "" {
		scope = "api://minicloud/keyvault"
	}
	now := s.Now
	if now == nil {
		now = time.Now
	}
	stamp := fileStamp(s.FullChainFile) + "|" + fileStamp(s.KeyFile)
	s.mu.Lock()
	if s.accessTok != "" && s.stamp == stamp && now().UTC().Add(time.Minute).Before(s.expiresAt) {
		tok := s.accessTok
		s.mu.Unlock()
		return tok, nil
	}
	s.mu.Unlock()

	chainPEM, err := os.ReadFile(s.FullChainFile)
	if err != nil {
		return "", fmt.Errorf("lecture chaîne d'identité: %w", err)
	}
	keyPEM, err := os.ReadFile(s.KeyFile)
	if err != nil {
		return "", fmt.Errorf("lecture clé d'identité: %w", err)
	}
	audience := strings.TrimSpace(s.Audience)
	if audience == "" {
		audience = s.TokenURL
	}
	assertion, err := msi.BuildAssertion(s.ClientID, audience, chainPEM, keyPEM, now(), 5*time.Minute)
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", s.ClientID)
	form.Set("client_assertion_type", msi.ClientAssertionType)
	form.Set("client_assertion", assertion)
	form.Set("resource", scope)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := s.HTTPClient
	if client == nil {
		client = tokenHTTPClient(s.CAFile)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("endpoint de jeton a retourné HTTP %d", resp.StatusCode)
	}
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
		ExpiresOn   int64  `json:"expires_on"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", errors.New("réponse de jeton invalide")
	}
	if strings.TrimSpace(body.AccessToken) == "" {
		return "", errors.New("access_token absent")
	}
	expiresAt := time.Unix(body.ExpiresOn, 0).UTC()
	if body.ExpiresOn <= 0 {
		ttl := body.ExpiresIn
		if ttl <= 0 {
			ttl = int64(msi.TokenTTLSeconds)
		}
		expiresAt = now().UTC().Add(time.Duration(ttl) * time.Second)
	}
	s.mu.Lock()
	s.accessTok = body.AccessToken
	s.expiresAt = expiresAt
	s.stamp = stamp
	s.mu.Unlock()
	return body.AccessToken, nil
}

// Client implements Fetcher against the KeyVault data plane using a scoped
// bearer token. It never includes a secret value in an error.
type Client struct {
	VaultURL   string
	Source     TokenSource
	HTTPClient *http.Client
}

func (c *Client) GetSecret(ctx context.Context, ref, version string) ([]byte, string, string, error) {
	name, err := secretName(ref)
	if err != nil {
		return nil, "", "", err
	}
	base := strings.TrimRight(strings.TrimSpace(c.VaultURL), "/")
	if base == "" {
		return nil, "", "", errors.New("url de coffre requise")
	}
	u := base + "/secrets/" + url.PathEscape(name)
	if version != "" {
		u += "/" + url.PathEscape(version)
	}
	u += "?api-version=7.4"

	token, err := c.token(ctx)
	if err != nil {
		return nil, "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("lecture du secret %q: HTTP %d", ref, resp.StatusCode)
	}
	var bundle struct {
		Value string `json:"value"`
		ID    string `json:"id"`
	}
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return nil, "", "", fmt.Errorf("réponse de secret invalide pour %q", ref)
	}
	resolved := lastPathSegment(bundle.ID)
	if resolved == "" {
		resolved = version
	}
	etag := strings.Trim(resp.Header.Get("ETag"), `"`)
	if etag == "" {
		etag = resolved
	}
	return []byte(bundle.Value), resolved, etag, nil
}

func (c *Client) token(ctx context.Context) (string, error) {
	if c.Source == nil {
		return "", errors.New("source de jeton requise")
	}
	return c.Source.Token(ctx)
}

// NewFetcher builds a Fetcher from a sidecar Config. It resolves secrets by
// their full ref against the projection read endpoint (cfg.VaultURL), which
// serves both provider-generated refs and configured KeyVault refs under a
// scoped managed identity.
func NewFetcher(cfg Config) Fetcher {
	return &ProjectionClient{
		Endpoint: cfg.VaultURL,
		Source: &AssertionTokenSource{
			TokenURL:      cfg.TokenURL,
			Audience:      cfg.TokenAudience,
			ClientID:      cfg.ClientID,
			Scope:         cfg.Scope,
			CertFile:      cfg.CertFile,
			FullChainFile: cfg.FullChainFile,
			KeyFile:       cfg.KeyFile,
			CAFile:        cfg.CAFile,
		},
	}
}

// ProjectionClient implements Fetcher against the projection read endpoint. It
// sends the full secret ref (never a bare name) so the control plane can
// authorize the identity for that exact ref. It never includes a secret value in
// an error.
type ProjectionClient struct {
	Endpoint   string
	Source     TokenSource
	HTTPClient *http.Client
}

func (c *ProjectionClient) GetSecret(ctx context.Context, ref, version string) ([]byte, string, string, error) {
	if strings.TrimSpace(ref) == "" {
		return nil, "", "", errors.New("référence de secret vide")
	}
	base := strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	if base == "" {
		return nil, "", "", errors.New("url de projection requise")
	}
	u := base + "?ref=" + url.QueryEscape(ref)
	if strings.TrimSpace(version) != "" {
		u += "&version=" + url.QueryEscape(version)
	}
	token, err := c.token(ctx)
	if err != nil {
		return nil, "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("lecture du secret %q: HTTP %d", ref, resp.StatusCode)
	}
	var body struct {
		Value   string `json:"value"`
		Version string `json:"version"`
		ETag    string `json:"etag"`
		ID      string `json:"id"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, "", "", fmt.Errorf("réponse de secret invalide pour %q", ref)
	}
	resolved := strings.TrimSpace(body.Version)
	if resolved == "" {
		resolved = lastPathSegment(body.ID)
	}
	if resolved == "" {
		resolved = version
	}
	etag := strings.TrimSpace(body.ETag)
	if etag == "" {
		etag = resolved
	}
	return []byte(body.Value), resolved, etag, nil
}

func (c *ProjectionClient) token(ctx context.Context) (string, error) {
	if c.Source == nil {
		return "", errors.New("source de jeton requise")
	}
	return c.Source.Token(ctx)
}

// LoadConfig reads the read-only sidecar configuration (refs/paths/token URL,
// no secret values) and resolves relative certificate paths against its
// directory.
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("lecture de la configuration secret-sync: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("configuration secret-sync invalide: %w", err)
	}
	base := filepath.Dir(path)
	cfg.CertFile = resolvePath(base, cfg.CertFile)
	cfg.KeyFile = resolvePath(base, cfg.KeyFile)
	cfg.FullChainFile = resolvePath(base, cfg.FullChainFile)
	cfg.CAFile = resolvePath(base, cfg.CAFile)
	return cfg, nil
}

// RunCommand is the `secret-sync` subcommand entrypoint. It supports --once
// (blocking first sync, writes .ready, exits non-zero on failure) and the
// default long-running --watch loop.
func RunCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("secret-sync", flag.ContinueOnError)
	once := fs.Bool("once", false, "synchroniser une fois puis quitter")
	watch := fs.Bool("watch", false, "synchroniser en boucle (défaut)")
	configPath := fs.String("config", "", "chemin du fichier de configuration JSON")
	root := fs.String("root", "", "répertoire racine de projection")
	interval := fs.Duration("interval", defaultSyncInterval, "intervalle de scrutation")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*configPath) == "" {
		*configPath = os.Getenv("MINICLOUD_SECRET_SYNC_CONFIG")
	}
	if strings.TrimSpace(*root) == "" {
		*root = os.Getenv("MINICLOUD_SECRET_SYNC_ROOT")
	}
	if strings.TrimSpace(*root) == "" {
		*root = "/run/minicloud/secrets"
	}
	if strings.TrimSpace(*configPath) == "" {
		return errors.New("configuration secret-sync requise (--config ou MINICLOUD_SECRET_SYNC_CONFIG)")
	}
	cfg, err := LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if cfg.Logf == nil {
		logger := log.New(os.Stderr, "secret-sync: ", 0)
		cfg.Logf = func(format string, a ...any) { logger.Printf(format, a...) }
	}
	fetcher := NewFetcher(cfg)
	if *once && !*watch {
		report, err := SyncOnce(ctx, *root, cfg.Bindings, fetcher)
		if err != nil {
			return err
		}
		cfg.Logf("secret-sync: initialisé bindings=%d écrits=%d inchangés=%d", report.Bindings, report.Written, report.Unchanged)
		return nil
	}
	return Run(ctx, *root, cfg, fetcher, *interval)
}

func secretName(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errors.New("référence de secret vide")
	}
	rest := strings.TrimPrefix(ref, "secret://")
	idx := strings.LastIndex(rest, "/")
	name := rest
	if idx >= 0 {
		name = rest[idx+1:]
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return "", fmt.Errorf("nom de secret invalide: %q", ref)
	}
	return name, nil
}

func lastPathSegment(id string) string {
	idx := strings.LastIndex(id, "/")
	if idx >= 0 && idx+1 < len(id) {
		return id[idx+1:]
	}
	return ""
}

func fileStamp(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "missing"
	}
	return strconv.FormatInt(info.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(info.Size(), 10)
}

func resolvePath(baseDir, value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "/") || baseDir == "" {
		return value
	}
	return baseDir + "/" + value
}

func tokenHTTPClient(caFile string) *http.Client {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(caFile) != "" {
		if raw, err := os.ReadFile(caFile); err == nil {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(raw) {
				tlsCfg.RootCAs = pool
			}
		}
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsCfg}}
}
