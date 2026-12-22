package auth

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/philipota/arp-homelab/cloud/internal/store"
	"golang.org/x/oauth2"
)

type OIDCIdentity struct {
	Subject string
	Email   string
	Name    string
	Groups  []string
}

type oidcFlow struct {
	Nonce    string
	Verifier string
	Expires  time.Time
}

type OIDCManager struct {
	provider *oidc.Provider
	config   oauth2.Config
	verifier *oidc.IDTokenVerifier
	http     *http.Client
	mu       sync.Mutex
	flows    map[string]oidcFlow
	st       *store.Store
}

func newOIDCHTTPClient(caFile string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if strings.TrimSpace(caFile) != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		pool, _ := x509.SystemCertPool()
		if pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("CA PEM invalide")
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: transport, Timeout: 15 * time.Second}, nil
}

func NewOIDCManager(ctx context.Context, issuer, clientID, clientSecret, redirectURL, caFile string) (*OIDCManager, error) {
	return NewOIDCManagerWithStore(ctx, issuer, clientID, clientSecret, redirectURL, caFile, nil)
}

func NewOIDCManagerWithStore(ctx context.Context, issuer, clientID, clientSecret, redirectURL, caFile string, st *store.Store) (*OIDCManager, error) {
	client, err := newOIDCHTTPClient(caFile)
	if err != nil {
		return nil, err
	}
	dctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, client), 15*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(dctx, issuer)
	if err != nil {
		return nil, err
	}
	return &OIDCManager{
		provider: provider,
		config:   oauth2.Config{ClientID: clientID, ClientSecret: clientSecret, Endpoint: provider.Endpoint(), RedirectURL: redirectURL, Scopes: []string{oidc.ScopeOpenID, "profile", "email", "groups"}},
		verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
		http:     client, flows: map[string]oidcFlow{}, st: st,
	}, nil
}

func pkce(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (m *OIDCManager) Start() (string, string, error) {
	state, err := randomB64(32)
	if err != nil {
		return "", "", err
	}
	nonce, err := randomB64(32)
	if err != nil {
		return "", "", err
	}
	verifier, err := randomB64(32)
	if err != nil {
		return "", "", err
	}
	now := time.Now().UTC()
	flow := oidcFlow{Nonce: nonce, Verifier: verifier, Expires: now.Add(10 * time.Minute)}
	if m.st != nil {
		payload, err := json.Marshal(flow)
		if err != nil {
			return "", "", err
		}
		if err := m.st.PutAuthFlow(context.Background(), "oidc-flow", state, payload, flow.Expires); err != nil {
			return "", "", err
		}
	} else {
		m.mu.Lock()
		for k, f := range m.flows {
			if now.After(f.Expires) {
				delete(m.flows, k)
			}
		}
		if len(m.flows) > 1000 {
			m.mu.Unlock()
			return "", "", errors.New("trop de connexions en attente")
		}
		m.flows[state] = flow
		m.mu.Unlock()
	}
	url := m.config.AuthCodeURL(state, oauth2.SetAuthURLParam("nonce", nonce), oauth2.SetAuthURLParam("code_challenge", pkce(verifier)), oauth2.SetAuthURLParam("code_challenge_method", "S256"))
	return url, state, nil
}

type oidcFlowClaims struct {
	Email             string          `json:"email"`
	Name              string          `json:"name"`
	PreferredUsername string          `json:"preferred_username"`
	Groups            json.RawMessage `json:"groups"`
}

func parseGroups(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		var out []string
		for _, g := range strings.Split(single, ",") {
			if g = strings.TrimSpace(g); g != "" {
				out = append(out, g)
			}
		}
		return out
	}
	return nil
}

func (m *OIDCManager) Exchange(ctx context.Context, state, code string) (OIDCIdentity, error) {
	var flow oidcFlow
	if m.st != nil {
		rec, err := m.st.ConsumeAuthFlow(ctx, "oidc-flow", state)
		if err != nil {
			return OIDCIdentity{}, errors.New("state OIDC expiré ou inconnu")
		}
		if err := json.Unmarshal(rec.Payload, &flow); err != nil {
			return OIDCIdentity{}, errors.New("state OIDC expiré ou inconnu")
		}
	} else {
		m.mu.Lock()
		var ok bool
		flow, ok = m.flows[state]
		if ok {
			delete(m.flows, state)
		}
		m.mu.Unlock()
		if !ok {
			return OIDCIdentity{}, errors.New("state OIDC expiré ou inconnu")
		}
	}
	if time.Now().UTC().After(flow.Expires) {
		return OIDCIdentity{}, errors.New("state OIDC expiré ou inconnu")
	}
	octx := oidc.ClientContext(ctx, m.http)
	token, err := m.config.Exchange(octx, code, oauth2.SetAuthURLParam("code_verifier", flow.Verifier))
	if err != nil {
		return OIDCIdentity{}, err
	}
	rawID, ok := token.Extra("id_token").(string)
	if !ok || rawID == "" {
		return OIDCIdentity{}, errors.New("id_token absent")
	}
	idToken, err := m.verifier.Verify(octx, rawID)
	if err != nil {
		return OIDCIdentity{}, err
	}
	if idToken.Nonce == "" || idToken.Nonce != flow.Nonce {
		return OIDCIdentity{}, errors.New("nonce OIDC invalide")
	}
	var claims oidcFlowClaims
	if err := idToken.Claims(&claims); err != nil {
		return OIDCIdentity{}, err
	}
	sub := idToken.Subject
	if sub == "" {
		return OIDCIdentity{}, errors.New("claim sub absent")
	}
	name := claims.Name
	if name == "" {
		name = claims.PreferredUsername
	}
	return OIDCIdentity{Subject: sub, Email: claims.Email, Name: name, Groups: parseGroups(claims.Groups)}, nil
}
