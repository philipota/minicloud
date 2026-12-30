package providers

import (
	"context"
	"errors"
	"strings"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
)

// ensureManagedOIDCClientSecret provisions (or reuses) the KeyVault-held OIDC
// client secret for a managed identity client and keeps the identity store's
// OAuth secret hash in sync with the projected value. It returns the plaintext
// secret and records the secret reference under key in refs. The clientID must
// name a managed OIDC application (EnsureGitClient/EnsureDriveClient) that the
// caller has already ensured exists.
func ensureManagedOIDCClientSecret(ctx context.Context, p *simpleProvider, r domain.Resource, refs map[string]string, key, clientID string) (string, error) {
	if p == nil || p.sec == nil || p.st == nil {
		return "", errors.New("managed OIDC: secrets/store indisponibles")
	}
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return "", errors.New("managed OIDC: clientId requis")
	}
	_, secret, err := ensureDBStudioSecret(ctx, p.sec, r, refs, key, func() (string, error) { return auth.NewRandomToken(32) })
	if err != nil {
		return "", err
	}
	hash, err := auth.HashSecret(secret)
	if err != nil {
		return "", err
	}
	if err := p.st.SetManagedClientSecret(ctx, r.TenantUID, clientID, hash); err != nil {
		return "", err
	}
	return secret, nil
}
