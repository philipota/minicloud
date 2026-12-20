package server

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type oidcManager struct {
	provider *oidc.Provider
	config   oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
}

type oidcClaims struct {
	Subject           string    `json:"sub"`
	PreferredUsername string    `json:"preferred_username"`
	Name              string    `json:"name"`
	Email             string    `json:"email"`
	Groups            groupList `json:"groups"`
}

// groupList accepts both a JSON array of strings and a comma-separated string
// (providers differ, Authelia/LLDAP emits an array).
type groupList []string

func (g *groupList) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		out := make([]string, 0, len(list))
		for _, item := range list {
			if v := strings.TrimSpace(item); v != "" {
				out = append(out, v)
			}
		}
		*g = out
		return nil
	}
	var single string
	if err := json.Unmarshal(data, &single); err != nil {
		return errors.New("groups doit être une liste ou une chaîne")
	}
	out := make([]string, 0)
	for _, item := range strings.Split(single, ",") {
		if v := strings.TrimSpace(item); v != "" {
			out = append(out, v)
		}
	}
	*g = out
	return nil
}

func newHTTPClient(caFile string, timeout time.Duration) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if strings.TrimSpace(caFile) != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("lecture CA %s: %w", caFile, err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("CA PEM invalide: %s", caFile)
		}
	}
	transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	transport.TLSClientConfig.RootCAs = pool
	return &http.Client{Transport: transport, Timeout: timeout}, nil
}

func newOIDCManager(ctx context.Context, issuer, clientID, clientSecret, redirectURL, caFile string) (*oidcManager, error) {
	baseClient, err := newHTTPClient(caFile, 15*time.Second)
	if err != nil {
		return nil, err
	}
	discoveryCtx, cancel := context.WithTimeout(oidc.ClientContext(ctx, baseClient), 15*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(discoveryCtx, issuer)
	if err != nil {
		return nil, fmt.Errorf("découverte OIDC %s: %w", issuer, err)
	}
	conf := oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  redirectURL,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email", "groups"},
	}
	return &oidcManager{
		provider: provider,
		config:   conf,
		verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
		client:   baseClient,
	}, nil
}

func pkcePair() (verifier, challenge string, err error) {
	verifier, err = randomToken(32)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func (m *oidcManager) exchangeAndVerify(ctx context.Context, code, nonce, verifier string) (User, error) {
	oauthCtx := context.WithValue(ctx, oauth2.HTTPClient, m.client)
	token, err := m.config.Exchange(oauthCtx, code, oauth2.SetAuthURLParam("code_verifier", verifier))
	if err != nil {
		return User{}, fmt.Errorf("échange code OIDC: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || strings.TrimSpace(rawIDToken) == "" {
		return User{}, errors.New("id_token absent")
	}
	idToken, err := m.verifier.Verify(oauthCtx, rawIDToken)
	if err != nil {
		return User{}, fmt.Errorf("vérification id_token: %w", err)
	}
	if idToken.Nonce == "" || idToken.Nonce != nonce {
		return User{}, errors.New("nonce OIDC invalide")
	}
	var claims oidcClaims
	if err := idToken.Claims(&claims); err != nil {
		return User{}, fmt.Errorf("claims OIDC invalides: %w", err)
	}
	subject := strings.TrimSpace(claims.Subject)
	if subject == "" {
		subject = idToken.Subject
	}
	if subject == "" {
		return User{}, errors.New("claim sub absent")
	}
	username := strings.TrimSpace(claims.PreferredUsername)
	if username == "" {
		username = strings.TrimSpace(claims.Email)
	}
	if username == "" {
		username = subject
	}
	user := User{
		Subject:  subject,
		Username: username,
		Name:     strings.TrimSpace(claims.Name),
		Email:    strings.TrimSpace(claims.Email),
		Groups:   append([]string(nil), claims.Groups...),
	}
	return user, nil
}
