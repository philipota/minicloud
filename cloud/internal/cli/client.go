package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/sdk/go/minicloudauth"
)

type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("HTTP %d %s: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message)
}

type APIClient struct {
	Server       string
	Tenant       string
	Subscription string
	Token        string
	HTTP         *http.Client
	ConfigPath   string
	ProfileName  string
	Config       *Config
	env          *Env
}

func envNow(env *Env) time.Time {
	if env != nil && env.Now != nil {
		return env.Now()
	}
	return time.Now()
}

func envHTTP(env *Env) *http.Client {
	if env != nil && env.HTTPClient != nil {
		return env.HTTPClient
	}
	return http.DefaultClient
}

func envConfigPath(env *Env) string {
	if env != nil && env.ConfigPath != "" {
		return env.ConfigPath
	}
	var getenv func(string) string
	if env != nil {
		getenv = env.Getenv
	}
	return ConfigPath(getenv)
}

func sdkClient(env *Env, server, tenant, clientID, clientSecret, redirectURI string, scopes []string) (*minicloudauth.Client, error) {
	issuer := strings.TrimRight(server, "/") + "/identity/" + url.PathEscape(tenant) + "/v1"
	return minicloudauth.New(context.Background(), minicloudauth.Config{
		Issuer: issuer, ClientID: clientID, ClientSecret: clientSecret, RedirectURI: redirectURI, Scopes: scopes,
		HTTPClient: envHTTP(env),
	})
}

func NewAPIClient(env *Env, globals Globals) (*APIClient, error) {
	if env == nil {
		e := DefaultEnv()
		env = &e
	}
	path := envConfigPath(env)
	cfg, err := LoadConfig(path)
	if err != nil {
		return nil, err
	}
	profileName := strings.TrimSpace(globals.Profile)
	if profileName == "" {
		profileName = strings.TrimSpace(cfg.CurrentProfile)
	}
	if profileName == "" {
		profileName = "default"
	}
	profile, ok := cfg.Profiles[profileName]
	if !ok {
		return nil, fmt.Errorf("profil introuvable: %s (exécutez minicloud login)", profileName)
	}
	server := strings.TrimSpace(profile.Server)
	tenant := strings.TrimSpace(profile.Tenant)
	subscription := strings.TrimSpace(profile.Subscription)
	if globals.Server != "" {
		server = strings.TrimSpace(globals.Server)
	}
	if globals.Tenant != "" {
		tenant = strings.TrimSpace(globals.Tenant)
	}
	if globals.Subscription != "" {
		subscription = strings.TrimSpace(globals.Subscription)
	}
	if server == "" || tenant == "" {
		return nil, fmt.Errorf("profil incomplet: server et tenant requis")
	}
	return &APIClient{
		Server: strings.TrimRight(server, "/"), Tenant: tenant, Subscription: subscription, Token: profile.AccessToken,
		HTTP: envHTTP(env), ConfigPath: path, ProfileName: profileName, Config: &cfg, env: env,
	}, nil
}

func (c *APIClient) EnsureToken(ctx context.Context) error {
	profile, ok := c.Config.Profiles[c.ProfileName]
	if !ok {
		return fmt.Errorf("profil introuvable: %s", c.ProfileName)
	}
	now := envNow(c.env)
	if c.Token != "" && (profile.ExpiresAt.IsZero() || now.Add(60*time.Second).Before(profile.ExpiresAt)) {
		return nil
	}
	redirectURI := "http://127.0.0.1:53682/callback"
	if c.env != nil && c.env.RedirectURI != "" {
		redirectURI = c.env.RedirectURI
	}
	client, err := sdkClient(c.env, c.Server, c.Tenant, profile.ClientID, profile.ClientSecret, redirectURI, nil)
	if err != nil {
		return fmt.Errorf("minicloud login requis: %w", err)
	}
	var tokens *minicloudauth.TokenResponse
	switch {
	case profile.RefreshToken != "":
		tokens, err = client.Refresh(ctx, profile.RefreshToken)
		if err != nil {
			return fmt.Errorf("minicloud login requis: %w", err)
		}
	case profile.ClientSecret != "":
		tokens, err = client.ClientCredentials(ctx, []string{"api://minicloud/all"})
		if err != nil {
			return fmt.Errorf("minicloud login requis: %w", err)
		}
	default:
		return fmt.Errorf("minicloud login requis")
	}
	expiresIn := tokens.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	profile.AccessToken = tokens.AccessToken
	if tokens.RefreshToken != "" {
		profile.RefreshToken = tokens.RefreshToken
	}
	profile.ExpiresAt = envNow(c.env).Add(time.Duration(expiresIn) * time.Second)
	if profile.AuthMethod == "" {
		profile.AuthMethod = "service_principal"
	}
	c.Config.Profiles[c.ProfileName] = profile
	c.Token = tokens.AccessToken
	if err := SaveConfig(c.ConfigPath, *c.Config); err != nil {
		return err
	}
	return nil
}

func parseAPIError(status int, raw []byte) *APIError {
	apiErr := &APIError{Status: status, Message: strings.TrimSpace(string(raw))}
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.Error.Message != "" {
		apiErr.Code = envelope.Error.Code
		apiErr.Message = envelope.Error.Message
	}
	return apiErr
}

func (c *APIClient) newRequest(ctx context.Context, method, path string, body any, headers map[string]string) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	endpoint := c.Server + path
	if !strings.HasPrefix(path, "/") {
		endpoint = c.Server + "/" + path
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

func (c *APIClient) DoWithHeaders(ctx context.Context, method, path string, body any, headers map[string]string, out any) error {
	if err := c.EnsureToken(ctx); err != nil {
		return err
	}
	req, err := c.newRequest(ctx, method, path, body, headers)
	if err != nil {
		return err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return parseAPIError(res.StatusCode, raw)
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}

func (c *APIClient) Do(ctx context.Context, method, path string, body any, out any) error {
	return c.DoWithHeaders(ctx, method, path, body, nil, out)
}

func (c *APIClient) DoRaw(ctx context.Context, method, path string) ([]byte, error) {
	if err := c.EnsureToken(ctx); err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, method, path, nil, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "*/*")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, parseAPIError(res.StatusCode, raw)
	}
	return raw, nil
}

func (c *APIClient) TenantPath(format string, args ...any) string {
	base := "/api/v1/tenants/" + url.PathEscape(c.Tenant)
	if format == "" {
		return base
	}
	return base + fmt.Sprintf(format, args...)
}

var _ = domain.NewUID
