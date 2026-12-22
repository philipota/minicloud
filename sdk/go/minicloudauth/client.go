// Package minicloudauth is a small OIDC/OAuth2 client for MiniCloud Identity.
// It uses the standard discovery document and authorization code + PKCE,
// refresh tokens, revocation, introspection and userinfo endpoints.
package minicloudauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURI  string
	Scopes       []string
	HTTPClient   *http.Client
}

type Discovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
	EndSessionEndpoint    string `json:"end_session_endpoint"`
	RevocationEndpoint    string `json:"revocation_endpoint"`
	IntrospectionEndpoint string `json:"introspection_endpoint"`
}

type Client struct {
	cfg       Config
	discovery Discovery
	http      *http.Client
}

type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	IDToken      string `json:"id_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

func New(ctx context.Context, cfg Config) (*Client, error) {
	cfg.Issuer = strings.TrimRight(strings.TrimSpace(cfg.Issuer), "/")
	cfg.ClientID = strings.TrimSpace(cfg.ClientID)
	if cfg.Issuer == "" || cfg.ClientID == "" {
		return nil, errors.New("issuer et clientId requis")
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	c := &Client{cfg: cfg, http: httpClient}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.Issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return nil, fmt.Errorf("découverte OIDC: HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(raw)))
	}
	if err := json.NewDecoder(res.Body).Decode(&c.discovery); err != nil {
		return nil, err
	}
	if c.discovery.AuthorizationEndpoint == "" || c.discovery.TokenEndpoint == "" {
		return nil, errors.New("découverte OIDC incomplète")
	}
	return c, nil
}

func (c *Client) Discovery() Discovery { return c.discovery }

func PKCE() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func (c *Client) AuthCodeURL(state, nonce, verifier string) string {
	u, _ := url.Parse(c.discovery.AuthorizationEndpoint)
	scopes := c.cfg.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email", "groups"}
	}
	q := u.Query()
	q.Set("client_id", c.cfg.ClientID)
	q.Set("redirect_uri", c.cfg.RedirectURI)
	q.Set("response_type", "code")
	q.Set("scope", strings.Join(scopes, " "))
	if state != "" {
		q.Set("state", state)
	}
	if nonce != "" {
		q.Set("nonce", nonce)
	}
	if verifier != "" {
		sum := sha256.Sum256([]byte(verifier))
		q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
		q.Set("code_challenge_method", "S256")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (c *Client) postForm(ctx context.Context, endpoint string, form url.Values, accessToken string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if errObj, ok := out["error"].(map[string]any); ok {
			if m, ok := errObj["message"].(string); ok {
				msg = m
			}
		}
		return out, fmt.Errorf("MiniCloud Identity: HTTP %d: %s", res.StatusCode, msg)
	}
	return out, nil
}

func decodeTokens(out map[string]any) (*TokenResponse, error) {
	raw, _ := json.Marshal(out)
	var tok TokenResponse
	if err := json.Unmarshal(raw, &tok); err != nil {
		return nil, err
	}
	if tok.AccessToken == "" {
		return nil, errors.New("access_token absent")
	}
	return &tok, nil
}

func (c *Client) Exchange(ctx context.Context, code, verifier string) (*TokenResponse, error) {
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.cfg.RedirectURI},
		"client_id": {c.cfg.ClientID},
	}
	if c.cfg.ClientSecret != "" {
		form.Set("client_secret", c.cfg.ClientSecret)
	}
	if verifier != "" {
		form.Set("code_verifier", verifier)
	}
	out, err := c.postForm(ctx, c.discovery.TokenEndpoint, form, "")
	if err != nil {
		return nil, err
	}
	return decodeTokens(out)
}

func (c *Client) Refresh(ctx context.Context, refreshToken string) (*TokenResponse, error) {
	form := url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}, "client_id": {c.cfg.ClientID},
	}
	if c.cfg.ClientSecret != "" {
		form.Set("client_secret", c.cfg.ClientSecret)
	}
	out, err := c.postForm(ctx, c.discovery.TokenEndpoint, form, "")
	if err != nil {
		return nil, err
	}
	return decodeTokens(out)
}

func (c *Client) ClientCredentials(ctx context.Context, scopes []string) (*TokenResponse, error) {
	if c.cfg.ClientSecret == "" {
		return nil, errors.New("clientSecret requis pour client_credentials")
	}
	if len(scopes) == 0 {
		scopes = c.cfg.Scopes
	}
	if len(scopes) == 0 {
		scopes = []string{"api://minicloud/all"}
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {c.cfg.ClientID}, "client_secret": {c.cfg.ClientSecret}, "scope": {strings.Join(scopes, " ")}}
	out, err := c.postForm(ctx, c.discovery.TokenEndpoint, form, "")
	if err != nil {
		return nil, err
	}
	return decodeTokens(out)
}

func (c *Client) UserInfo(ctx context.Context, accessToken string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.discovery.UserinfoEndpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode != http.StatusOK {
		return out, fmt.Errorf("userinfo: HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(raw)))
	}
	return out, nil
}

func (c *Client) Revoke(ctx context.Context, token string) error {
	if c.discovery.RevocationEndpoint == "" {
		return errors.New("revocation_endpoint absent")
	}
	_, err := c.postForm(ctx, c.discovery.RevocationEndpoint, url.Values{"token": {token}}, "")
	return err
}

func (c *Client) Introspect(ctx context.Context, token string) (map[string]any, error) {
	if c.discovery.IntrospectionEndpoint == "" {
		return nil, errors.New("introspection_endpoint absent")
	}
	return c.postForm(ctx, c.discovery.IntrospectionEndpoint, url.Values{"token": {token}}, "")
}
