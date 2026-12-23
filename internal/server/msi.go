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

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/store"
)

const msiTokenTTL = msipkg.TokenTTLSeconds * time.Second

func (s *Server) identityIssuerForTenant(tenant domain.Tenant) string {
	base := strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	if base == "" {
		base = "http://localhost"
	}
	return base + "/identity/" + tenant.Name + "/v1"
}

// ensureManagedIdentityCertificate issues (or reuses) the client certificate
// bound to a managed identity. The private key is written only under the PKI
// leaf directory mounted read-only into the pod-local sidecar; the application
// container never receives it. Only the certificate fingerprint is stored in
// the control-plane database.
func (s *Server) ensureManagedIdentityCertificate(ctx context.Context, mi domain.ManagedIdentity) (string, error) {
	if s.pki == nil {
		return "", errors.New("PKI interne indisponible")
	}
	uri, err := url.Parse("urn:minicloud:msi:" + mi.ResourceUID)
	if err != nil {
		return "", err
	}
	req := pki.CertificateRequest{
		CommonName: mi.ClientID,
		URIs:       []*url.URL{uri},
		ClientAuth: true,
	}
	issued, _, files, err := s.pki.EnsureLeaf(msipkg.LeafName(mi.ResourceUID), req, time.Time{})
	if err != nil {
		return "", err
	}
	cert, err := pki.ParseCertificate(issued.CertificatePEM)
	if err != nil {
		return "", err
	}
	fingerprint := pki.KeyFingerprint(cert)
	tenant, err := s.deps.Store.GetTenant(ctx, mi.TenantUID)
	if err != nil {
		return "", err
	}
	if err := writeIdentitySidecarConfig(files.Dir, s.identityIssuerForTenant(tenant)+"/token", mi); err != nil {
		return "", err
	}
	if err := s.chownIdentityCertDir(files.Dir); err != nil {
		return "", err
	}
	if err := s.deps.Store.SetManagedIdentityCertificateFingerprint(ctx, mi.ResourceUID, fingerprint); err != nil {
		return "", err
	}
	return fingerprint, nil
}

func writeIdentitySidecarConfig(dir, tokenURL string, mi domain.ManagedIdentity) error {
	raw, err := json.MarshalIndent(map[string]string{
		"tokenUrl":   tokenURL,
		"clientId":   mi.ClientID,
		"objectId":   mi.PrincipalUID,
		"resourceId": mi.ResourceUID,
	}, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	path := dir + "/config.json"
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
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
	mode := os.FileMode(0o700)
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
			if cerr := os.Chown(path, uid, gid); cerr != nil {
				return cerr
			}
			return nil
		})
	}
	return os.Chmod(dir, mode)
}

func (s *Server) removeManagedIdentityCertificate(resourceUID string) error {
	if s.pki == nil {
		return nil
	}
	if err := s.pki.RemoveLeaf(msipkg.LeafName(resourceUID)); err != nil {
		return err
	}
	dir, err := msipkg.EnsureCertDir(s.cfg.StateDir, resourceUID)
	if err != nil {
		return err
	}
	if s.cfg.AppUID != 0 || s.cfg.AppGID != 0 {
		uid, gid := s.cfg.AppUID, s.cfg.AppGID
		if uid == 0 {
			uid = os.Geteuid()
		}
		if gid == 0 {
			gid = os.Getegid()
		}
		if err := os.Chown(dir, uid, gid); err != nil {
			return err
		}
	}
	return nil
}

// SyncManagedIdentityCertificates reconciles certificate files and stored
// fingerprints for every managed identity. It runs at startup and from the
// periodic maintenance loop so certificate rotation is reflected in the
// control plane before the next sidecar assertion.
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
		}
		_ = s.SyncManagedIdentityCertificates(ctx)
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

func (s *Server) authenticateManagedIdentityAssertion(r *http.Request, ten domain.Tenant, clientID, assertion, issuer string) (domain.ManagedIdentity, domain.Principal, error) {
	if s.pki == nil {
		return domain.ManagedIdentity{}, domain.Principal{}, errors.New("PKI interne indisponible")
	}
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(assertion) == "" {
		return domain.ManagedIdentity{}, domain.Principal{}, errors.New("client_id et client_assertion requis")
	}
	bundle, err := s.pki.TrustBundlePEM()
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	expectedAudience := strings.TrimRight(issuer, "/") + "/token"
	verified, err := msipkg.VerifyAssertion(assertion, bundle, clientID, expectedAudience, time.Now().UTC())
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	mi, fingerprint, err := s.deps.Store.GetManagedIdentityByClientID(r.Context(), ten.UID, clientID)
	if err != nil {
		return domain.ManagedIdentity{}, domain.Principal{}, err
	}
	if strings.TrimSpace(fingerprint) == "" || fingerprint != pki.KeyFingerprint(verified.Certificate) {
		return domain.ManagedIdentity{}, domain.Principal{}, errors.New("certificat d'identité non lié")
	}
	p, err := s.deps.Store.GetPrincipal(r.Context(), mi.PrincipalUID)
	if err != nil || p.Disabled || p.TenantUID != ten.UID {
		return domain.ManagedIdentity{}, domain.Principal{}, errors.New("identité managée désactivée")
	}
	return mi, p, nil
}

func (s *Server) principalFromMSIToken(ctx context.Context, raw string) (auth.Principal, bool) {
	claims, err := s.idp.VerifyAccessToken(raw)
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
	if resourceUID == "" || clientID == "" || principalUID == "" || tenantUID == "" {
		return auth.Principal{}, false
	}
	mi, err := s.deps.Store.GetManagedIdentityByResource(ctx, resourceUID)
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
