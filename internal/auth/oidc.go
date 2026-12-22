package auth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

type OIDCVerifier struct {
	provider *oidc.Provider
	clientID string
	client   *http.Client
	issuer   string
}
type oidcClaims struct {
	Subject, PreferredUsername, Name, Email string
	Groups                                  []string
}

func NewOIDCVerifier(ctx context.Context, issuer, clientID, caFile string) (*OIDCVerifier, error) {
	if strings.TrimSpace(issuer) == "" || strings.TrimSpace(clientID) == "" {
		return nil, errors.New("oidc issuer and client id required")
	}
	client := &http.Client{Timeout: 15 * time.Second}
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
			return nil, errors.New("invalid CA PEM")
		}
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(oidc.ClientContext(cctx, client), issuer)
	if err != nil {
		return nil, err
	}
	return &OIDCVerifier{provider: provider, clientID: clientID, client: client, issuer: issuer}, nil
}

type tlsConfig struct{ RootCAs *x509.CertPool }

func (v *OIDCVerifier) Authenticate(ctx context.Context, r *http.Request) (Principal, error) {
	raw := bearerToken(r)
	if raw == "" {
		return Principal{}, ErrUnauthenticated
	}
	tok, err := v.provider.Verifier(&oidc.Config{ClientID: v.clientID}).Verify(oidc.ClientContext(ctx, v.client), raw)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	var claims oidcClaims
	if err := tok.Claims(&claims); err != nil {
		return Principal{}, ErrUnauthenticated
	}
	sub := claims.Subject
	if sub == "" {
		sub = tok.Subject
	}
	if sub == "" {
		return Principal{}, ErrUnauthenticated
	}
	name := claims.Name
	if name == "" {
		name = claims.PreferredUsername
	}
	return Principal{UID: "oidc:" + sub, Kind: "user", Subject: sub, Email: claims.Email, Name: name, Groups: claims.Groups}, nil
}
