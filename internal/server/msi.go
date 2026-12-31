package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/store"
)

const msiTokenTTL = msipkg.TokenTTLSeconds * time.Second

// verifyManagedJWT verifies the RS256 signature/lifetime and requires the JWT
// to have a live, non-revoked record in the token store. This makes revocation
// immediate for every MiniCloud endpoint and for callers using introspection.
func (s *Server) verifyManagedJWT(ctx context.Context, raw string) (map[string]any, error) {
	if s.idp == nil {
		return nil, errors.New("identité OIDC indisponible")
	}
	claims, err := s.idp.VerifyAccessToken(raw)
	if err != nil {
		return nil, err
	}
	if s.deps.Tokens == nil {
		return nil, errors.New("magasin de jetons indisponible")
	}
	if _, _, ok := s.deps.Tokens.Inspect(ctx, raw); !ok {
		return nil, errors.New("jeton révoqué ou expiré")
	}
	return claims, nil
}

func (s *Server) identityIssuerForTenant(tenant domain.Tenant) string {
	base := strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	if base == "" {
		base = "http://localhost"
	}
	return base + "/identity/" + tenant.UID + "/v1"
}

// ensureManagedIdentityCertificate issues (or reuses) the client certificate
// bound to a managed identity. Only the certificate fingerprint is stored in
// the control-plane database; the private key is copied only into the
// per-resource sidecar bundle directory mounted into the sidecar container.
func (s *Server) ensureManagedIdentityCertificate(ctx context.Context, mi domain.ManagedIdentity) (string, error) {
	if s.pki == nil {
		return "", errors.New("PKI interne indisponible")
	}
	uri, err := url.Parse("urn:minicloud:msi:" + mi.PrincipalUID)
	if err != nil {
		return "", err
	}
	req := pki.CertificateRequest{
		CommonName: mi.ClientID,
		URIs:       []*url.URL{uri},
		ClientAuth: true,
	}
	leafName := msipkg.IdentityLeafName(mi.Type, mi.ResourceUID, mi.PrincipalUID)
	issued, _, _, err := s.pki.EnsureLeaf(leafName, req, time.Time{})
	if err != nil {
		return "", err
	}
	cert, err := pki.ParseCertificate(issued.CertificatePEM)
	if err != nil {
		return "", err
	}
	fingerprint := pki.KeyFingerprint(cert)
	if err := s.deps.Store.SetManagedIdentityCertificateFingerprintByPrincipal(ctx, mi.PrincipalUID, fingerprint); err != nil {
		return "", err
	}
	return fingerprint, nil
}

func writeAtomicServer(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Server) chownIdentityCertDir(dir string) error {
	if s.cfg.AppUID != 0 || s.cfg.AppGID != 0 {
		uid, gid := s.cfg.AppUID, s.cfg.AppGID
		if uid == 0 {
			uid = os.Geteuid()
		}
		if gid == 0 {
			gid = os.Getegid()
		}
		return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return os.Chown(path, uid, gid)
			}
			return os.Chown(path, uid, gid)
		})
	}
	return os.Chmod(dir, 0o700)
}

func (s *Server) chownLeafStore() {
	if s.pki == nil || (s.cfg.AppUID == 0 && s.cfg.AppGID == 0) {
		return
	}
	uid, gid := s.cfg.AppUID, s.cfg.AppGID
	if uid == 0 {
		uid = os.Geteuid()
	}
	if gid == 0 {
		gid = os.Getegid()
	}
	_ = filepath.WalkDir(s.pki.LeafStoreDir(), func(path string, d fs.DirEntry, err error) error {
		if err == nil {
			_ = os.Chown(path, uid, gid)
		}
		return nil
	})
}

type sidecarBundleConfig struct {
	Identities []msipkg.IdentityConfig `json:"identities"`
}

func (s *Server) resourceIdentities(ctx context.Context, resourceUID string) ([]domain.ManagedIdentity, error) {
	var identities []domain.ManagedIdentity
	if mi, err := s.deps.Store.GetManagedIdentityByResource(ctx, resourceUID); err == nil {
		identities = append(identities, mi)
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	uas, err := s.deps.Store.ListResourceManagedIdentities(ctx, resourceUID)
	if err != nil {
		return nil, err
	}
	identities = append(identities, uas...)
	return identities, nil
}

func (s *Server) clearResourceSidecarBundle(resourceUID string) error {
	dir, err := msipkg.EnsureCertDir(s.cfg.StateDir, resourceUID)
	if err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, "config.json"))
	for _, pattern := range []string{"*-fullchain.pem", "*-key.pem", "*-ca.crt", "*-cert.pem"} {
		matches, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, m := range matches {
			_ = os.Remove(m)
		}
	}
	return s.chownIdentityCertDir(dir)
}

// syncResourceSidecarBundle writes the config and certificate copies for all
// identities attached to a resource into its sidecar bundle directory.
func (s *Server) syncResourceSidecarBundle(ctx context.Context, ten domain.Tenant, resourceUID string) error {
	identities, err := s.resourceIdentities(ctx, resourceUID)
	if err != nil {
		return err
	}
	dir, err := msipkg.EnsureCertDir(s.cfg.StateDir, resourceUID)
	if err != nil {
		return err
	}
	if len(identities) == 0 {
		return s.clearResourceSidecarBundle(resourceUID)
	}
	tokenURL := s.identityIssuerForTenant(ten) + "/token"
	bundle := sidecarBundleConfig{}
	var keep []string
	for _, mi := range identities {
		if _, err := s.ensureManagedIdentityCertificate(ctx, mi); err != nil {
			return err
		}
		leafName := msipkg.IdentityLeafName(mi.Type, mi.ResourceUID, mi.PrincipalUID)
		leafDir, err := s.pki.LeafPath(leafName)
		if err != nil {
			return err
		}
		prefix := mi.ClientID
		certName := prefix + "-fullchain.pem"
		keyName := prefix + "-key.pem"
		caName := prefix + "-ca.crt"
		chainRaw, err := os.ReadFile(filepath.Join(leafDir, "fullchain.pem"))
		if err != nil {
			return err
		}
		keyRaw, err := os.ReadFile(filepath.Join(leafDir, "key.pem"))
		if err != nil {
			return err
		}
		caRaw, err := os.ReadFile(filepath.Join(leafDir, "ca.crt"))
		if err != nil {
			return err
		}
		if err := writeAtomicServer(filepath.Join(dir, certName), chainRaw, 0o644); err != nil {
			return err
		}
		if err := writeAtomicServer(filepath.Join(dir, keyName), keyRaw, 0o600); err != nil {
			return err
		}
		if err := writeAtomicServer(filepath.Join(dir, caName), caRaw, 0o644); err != nil {
			return err
		}
		keep = append(keep, certName, keyName, caName)
		bundle.Identities = append(bundle.Identities, msipkg.IdentityConfig{
			Type: mi.Type, ClientID: mi.ClientID, ObjectID: mi.PrincipalUID, ResourceID: mi.ResourceUID,
			TokenURL: tokenURL, CertFile: certName, KeyFile: keyName, FullChainFile: certName, CAFile: caName,
		})
	}
	raw, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomicServer(filepath.Join(dir, "config.json"), append(raw, '\n'), 0o644); err != nil {
		return err
	}
	keepSet := map[string]bool{"config.json": true}
	for _, k := range keep {
		keepSet[k] = true
	}
	for _, pattern := range []string{"*-fullchain.pem", "*-key.pem", "*-ca.crt", "*-cert.pem"} {
		matches, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, m := range matches {
			if !keepSet[filepath.Base(m)] {
				_ = os.Remove(m)
			}
		}
	}
	return s.chownIdentityCertDir(dir)
}

func (s *Server) removeManagedIdentityCertificate(resourceUID string) error {
	if s.pki != nil {
		if err := s.pki.RemoveLeaf(msipkg.LeafName(resourceUID)); err != nil {
			return err
		}
	}
	dir, err := msipkg.CertDir(s.cfg.StateDir, resourceUID)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	dir, err = msipkg.EnsureCertDir(s.cfg.StateDir, resourceUID)
	if err != nil {
		return err
	}
	return s.chownIdentityCertDir(dir)
}

// SyncManagedIdentityCertificates reconciles certificate files, fingerprints
// and per-resource sidecar bundles for every managed identity.
func (s *Server) SyncManagedIdentityCertificates(ctx context.Context) error {
	if s.deps.Store == nil {
		return nil
	}
	tenants, err := s.deps.Store.ListTenants(ctx)
	if err != nil {
		return err
	}
	for _, ten := range tenants {
		identities, err := s.deps.Store.ListManagedIdentities(ctx, ten.UID)
		if err != nil {
			return err
		}
		for _, mi := range identities {
			if _, err := s.ensureManagedIdentityCertificate(ctx, mi); err != nil {
				return err
			}
		}
		resources, err := s.deps.Store.ListResourceUIDsWithManagedIdentities(ctx, ten.UID)
		if err != nil {
			return err
		}
		for _, resourceUID := range resources {
			if err := s.syncResourceSidecarBundle(ctx, ten, resourceUID); err != nil {
				return err
			}
		}
	}
	return nil
}

// RunMaintenance rotates the internal CA and synchronizes managed identity
// certificate fingerprints until ctx is cancelled.
func (s *Server) RunMaintenance(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	run := func() {
		if s.pki != nil {
			if _, err := s.pki.CheckAndRotate(time.Time{}); err != nil {
				return
			}
			_, _ = s.pki.RenewDueLeaves(time.Time{})
			s.chownLeafStore()
		}
		_ = s.SyncManagedIdentityCertificates(ctx)
		_, _ = s.CleanupExpiredSharedMeetings(ctx, "", time.Now().UTC())
	}
	run()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

// Close releases server-owned resources. Per-resource attestation is now
// handled by pod-local sidecar containers, so no listeners live here.
func (s *Server) Close() {}

func (s *Server) verifyFederatedAssertion(ctx context.Context, mi domain.ManagedIdentity, assertion string) (domain.Principal, error) {
	creds, err := s.deps.Store.ListFederatedIdentityCredentials(ctx, mi.PrincipalUID)
	if err != nil {
		return domain.Principal{}, err
	}
	client, cerr := auth.NewExternalOIDCHTTPClient(15*time.Second, "")
	if cerr != nil {
		return domain.Principal{}, cerr
	}
	for _, cred := range creds {
		if err := auth.ValidateExternalIssuerURL(cred.Issuer); err != nil {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		provider, err := oidc.NewProvider(oidc.ClientContext(pctx, client), cred.Issuer)
		cancel()
		if err != nil {
			continue
		}
		verifyCtx, verifyCancel := context.WithTimeout(ctx, 15*time.Second)
		for _, aud := range cred.Audiences {
			verifier := provider.Verifier(&oidc.Config{ClientID: aud})
			token, err := verifier.Verify(oidc.ClientContext(verifyCtx, client), assertion)
			if err != nil {
				continue
			}
			if token.Subject != cred.Subject {
				continue
			}
			var extClaims map[string]any
			_ = token.Claims(&extClaims)
			jti, _ := extClaims["jti"].(string)
			if !s.consumeAssertionJTI(jti, jwtClaimTime(extClaims["exp"])) {
				continue
			}
			p, err := s.deps.Store.GetPrincipal(ctx, mi.PrincipalUID)
			if err != nil || p.Disabled || p.TenantUID != mi.TenantUID {
				verifyCancel()
				return domain.Principal{}, errors.New("identité managée désactivée")
			}
			verifyCancel()
			return p, nil
		}
		verifyCancel()
	}
	return domain.Principal{}, errors.New("assertion fédérée invalide")
}

func (s *Server) authenticateManagedIdentityAssertion(r *http.Request, ten domain.Tenant, clientID, assertion, issuer string) (domain.ManagedIdentity, domain.Principal, error) {
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(assertion) == "" {
		return domain.ManagedIdentity{}, domain.Principal{}, errors.New("client_id et client_assertion requis")
	}
	mi, fingerprint, err := s.deps.Store.GetManagedIdentityByClientID(r.Context(), ten.UID, clientID)
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	// First try the internal PKI certificate assertion bound to the identity.
	if s.pki != nil && strings.TrimSpace(fingerprint) != "" {
		if bundle, berr := s.pki.TrustBundlePEM(); berr == nil {
			expectedAudience := strings.TrimRight(issuer, "/") + "/token"
			if verified, verr := msipkg.VerifyAssertion(assertion, bundle, clientID, expectedAudience, time.Now().UTC()); verr == nil &&
				fingerprint == pki.KeyFingerprint(verified.Certificate) {
				jti, _ := verified.Claims["jti"].(string)
				exp := jwtClaimTime(verified.Claims["exp"])
				if !s.consumeAssertionJTI(jti, exp) {
					return domain.ManagedIdentity{}, domain.Principal{}, errors.New("assertion rejouée")
				}
				p, perr := s.deps.Store.GetPrincipal(r.Context(), mi.PrincipalUID)
				if perr != nil || p.Disabled || p.TenantUID != ten.UID {
					return domain.ManagedIdentity{}, domain.Principal{}, errors.New("identité managée désactivée")
				}
				return mi, p, nil
			}
		}
	}
	// Otherwise try federated identity credentials for user-assigned identities.
	if mi.Type == "UserAssigned" {
		p, ferr := s.verifyFederatedAssertion(r.Context(), mi, assertion)
		if ferr == nil {
			return mi, p, nil
		}
		return domain.ManagedIdentity{}, domain.Principal{}, ferr
	}
	return domain.ManagedIdentity{}, domain.Principal{}, errors.New("certificat d'identité non lié")
}

func (s *Server) principalFromMSIToken(ctx context.Context, raw string) (auth.Principal, bool) {
	claims, err := s.verifyManagedJWT(ctx, raw)
	if err != nil || s.deps.Store == nil {
		return auth.Principal{}, false
	}
	if idtyp, _ := claims["idtyp"].(string); idtyp != "app" {
		return auth.Principal{}, false
	}
	resourceUID, _ := claims["resource_uid"].(string)
	clientID, _ := claims["client_id"].(string)
	principalUID, _ := claims["oid"].(string)
	tenantUID, _ := claims["tid"].(string)
	if clientID == "" || principalUID == "" || tenantUID == "" {
		return auth.Principal{}, false
	}
	var mi domain.ManagedIdentity
	if resourceUID == "" {
		mi, _, err = s.deps.Store.GetManagedIdentityByClientID(ctx, tenantUID, clientID)
	} else {
		mi, err = s.deps.Store.GetManagedIdentityByResource(ctx, resourceUID)
	}
	if err != nil || mi.ClientID != clientID || mi.PrincipalUID != principalUID || mi.TenantUID != tenantUID {
		return auth.Principal{}, false
	}
	p, err := s.deps.Store.GetPrincipal(ctx, principalUID)
	if err != nil || p.Disabled {
		return auth.Principal{}, false
	}
	groups, _ := s.deps.Store.EffectiveGroups(ctx, p.TenantUID, p.UID)
	return auth.Principal{
		UID: p.UID, TenantUID: p.TenantUID, Kind: p.Kind, Subject: p.Subject,
		Email: p.Email, Name: p.Name, Groups: groups, ClientID: clientID,
	}, true
}

var _ = store.ErrNotFound

func jwtClaimTime(v any) time.Time {
	switch n := v.(type) {
	case float64:
		return time.Unix(int64(n), 0).UTC()
	case int64:
		return time.Unix(n, 0).UTC()
	case int:
		return time.Unix(int64(n), 0).UTC()
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return time.Unix(i, 0).UTC()
		}
	}
	return time.Time{}
}
