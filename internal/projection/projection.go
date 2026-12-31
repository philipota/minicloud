// Package projection ensures the per-resource system-assigned projection
// identity used by the secret-sync sidecar and produces the endpoint/cert
// fields that populate cloudruntime.SecretProjection. It never carries a secret
// value: only identity references, endpoint URLs and certificate file paths.
package projection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/pki"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/store"
)

const (
	// DefaultScope is the KeyVault data-plane resource scope requested from the
	// token endpoint by the secret-sync sidecar.
	DefaultScope = "api://minicloud/keyvault"

	// ProjectionReadPath is the authenticated projection read endpoint that
	// resolves a secret by its full ref with scoped identity authorization.
	ProjectionReadPath = "/api/v1/secrets/projection"

	// allowlistName is the per-resource file in the identity bundle directory
	// that records the exact secret refs the resource's sidecar may fetch.
	allowlistName = "projection-refs.json"
)

// Config is the input to EnsureIdentity. AllowedRefs are the exact versionless
// secret refs the resource's secret-sync sidecar will fetch (generated refs and
// configured KeyVault refs). They are persisted as the scoped authorization set.
type Config struct {
	Store        *store.Store
	StateDir     string
	PublicURL    string
	TenantUID    string
	ResourceUID  string
	ResourceName string
	AllowedRefs  []string
}

// allowlist is the on-disk shape of the scoped projection authorization set.
type allowlist struct {
	Refs []string `json:"refs"`
}

// EnsureIdentity ensures a system-assigned managed identity for the resource
// (reusing an existing one), issues or reuses its PKI client leaf, registers the
// certificate fingerprint and writes the per-resource identity bundle files plus
// the scoped allowlist. It returns the SecretProjection fields the provider
// copies into the runtime spec. It never returns a secret value.
//
// Identity provisioning is fail-closed when a store is available: a store
// read/write error (including a concurrent-create conflict) is propagated, never
// silently replaced by a synthetic client id, so a projection is never returned
// without a real identity row. A concurrent create race (ErrConflict) is
// recovered by re-reading the now-existing identity. Only the explicit
// no-store test path uses a deterministic synthetic client id.
func EnsureIdentity(ctx context.Context, cfg Config) (cloudruntime.SecretProjection, error) {
	resourceUID := strings.TrimSpace(cfg.ResourceUID)
	if resourceUID == "" {
		return cloudruntime.SecretProjection{}, errors.New("resource uid requis pour l'identité de projection")
	}
	tenantUID := strings.TrimSpace(cfg.TenantUID)
	publicURL := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	if publicURL == "" {
		publicURL = "https://localhost"
	}
	// Data-plane requests can use the control-plane HTTP listener through the
	// rootless host loopback mapping, so secret projection never depends on the
	// public edge (notably Corvus itself needs its bootstrap secret before it
	// can serve public traffic). The assertion audience stays the public issuer.
	apiBase := localAPIURL(cfg.StateDir)
	if apiBase == "" {
		apiBase = publicURL
	}

	if cfg.Store == nil {
		// Explicit test-only structural projection: no store means no identity
		// row, leaf or bundle can exist, so a deterministic synthetic client id
		// keeps the shape complete for unit tests that never deploy the result.
		// Production callers always pass a store and take the fail-closed path
		// below.
		clientID := "projection-" + resourceUID
		proj := cloudruntime.SecretProjection{
			TokenURL:      apiBase + "/identity/" + tenantUID + "/v1/token",
			TokenAudience: publicURL + "/identity/" + tenantUID + "/v1/token",
			VaultURL:      apiBase + ProjectionReadPath,
			ClientID:      clientID,
			Scope:         DefaultScope,
		}
		proj.CertFile = msipkg.CertMountDir + "/" + clientID + "-fullchain.pem"
		proj.FullChainFile = proj.CertFile
		proj.KeyFile = msipkg.CertMountDir + "/" + clientID + "-key.pem"
		proj.CAFile = msipkg.CertMountDir + "/" + clientID + "-ca.crt"
		return proj, nil
	}

	mi, err := cfg.Store.GetManagedIdentityByResource(ctx, resourceUID)
	switch {
	case err == nil:
		// Reuse the existing identity.
	case errors.Is(err, store.ErrNotFound):
		created, _, cerr := cfg.Store.CreateManagedIdentity(ctx, tenantUID, resourceUID, cfg.ResourceName)
		if cerr != nil {
			if !errors.Is(cerr, store.ErrConflict) {
				return cloudruntime.SecretProjection{}, fmt.Errorf("identité de projection pour %s: %w", resourceUID, cerr)
			}
			// Concurrent creation: re-read the now-existing identity.
			got, gerr := cfg.Store.GetManagedIdentityByResource(ctx, resourceUID)
			if gerr != nil {
				return cloudruntime.SecretProjection{}, fmt.Errorf("identité de projection pour %s: %w", resourceUID, gerr)
			}
			mi = got
		} else {
			mi = created
		}
	default:
		return cloudruntime.SecretProjection{}, fmt.Errorf("identité de projection pour %s: %w", resourceUID, err)
	}

	clientID := mi.ClientID
	proj := cloudruntime.SecretProjection{
		TokenURL:      apiBase + "/identity/" + tenantUID + "/v1/token",
		TokenAudience: publicURL + "/identity/" + tenantUID + "/v1/token",
		VaultURL:      apiBase + ProjectionReadPath,
		ClientID:      clientID,
		Scope:         DefaultScope,
	}
	// Certificate file names are fixed to the <clientID>-* bundle written by
	// both this helper and the server's managed-identity maintenance, mounted
	// read-only into the secret-sync container under the MSI mount directory.
	proj.CertFile = msipkg.CertMountDir + "/" + clientID + "-fullchain.pem"
	proj.FullChainFile = proj.CertFile
	proj.KeyFile = msipkg.CertMountDir + "/" + clientID + "-key.pem"
	proj.CAFile = msipkg.CertMountDir + "/" + clientID + "-ca.crt"

	// Write the identity bundle (PKI leaf + allowlist). A missing state dir or
	// any PKI/issuance failure surfaces here instead of silently returning a
	// projection whose cert files never exist. The bundle is skipped only when
	// there is no state dir, which is the explicit structural-only path used by
	// provider unit tests; production always supplies a state dir.
	if strings.TrimSpace(cfg.StateDir) != "" {
		if err := writeIdentityBundle(ctx, cfg, mi, clientID); err != nil {
			return cloudruntime.SecretProjection{}, fmt.Errorf("identité de projection pour %s: %w", resourceUID, err)
		}
	}
	return proj, nil
}

// localAPIURL derives the rootless host-loopback control-plane HTTP URL from
// the bootstrap configuration. Empty or invalid configurations fall back to the
// public URL at the caller.
func localAPIURL(stateDir string) string {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(stateDir, "bootstrap.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		ListenAddr string `json:"listenAddr"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return ""
	}
	listen := strings.TrimSpace(cfg.ListenAddr)
	if listen == "" {
		return ""
	}
	_, port, err := net.SplitHostPort(listen)
	if err != nil || strings.TrimSpace(port) == "" {
		return ""
	}
	return "http://" + cloudruntime.RootlessHostLoopbackAddr + ":" + port
}

// writeIdentityBundle issues/renews the PKI client leaf for the identity,
// registers its fingerprint, and writes the bundle files plus the scoped
// allowlist into the per-resource identity directory. The pki.Manager is
// multi-process safe (file-locked leaf store), so concurrent server maintenance
// and provider applies converge on the same files.
func writeIdentityBundle(ctx context.Context, cfg Config, mi domain.ManagedIdentity, clientID string) error {
	if cfg.Store == nil {
		return nil
	}
	mgr, err := pki.NewManager(cfg.StateDir)
	if err != nil {
		return err
	}
	if err := mgr.Ensure(); err != nil {
		return err
	}
	uri, err := url.Parse("urn:minicloud:msi:" + mi.PrincipalUID)
	if err != nil {
		return err
	}
	req := pki.CertificateRequest{CommonName: clientID, URIs: []*url.URL{uri}, ClientAuth: true}
	issued, _, files, err := mgr.EnsureLeaf(msipkg.LeafName(cfg.ResourceUID), req, time.Time{})
	if err != nil {
		return err
	}
	cert, err := pki.ParseCertificate(issued.CertificatePEM)
	if err != nil {
		return err
	}
	if err := cfg.Store.SetManagedIdentityCertificateFingerprint(ctx, cfg.ResourceUID, pki.KeyFingerprint(cert)); err != nil {
		return err
	}

	dir, err := msipkg.EnsureCertDir(cfg.StateDir, cfg.ResourceUID)
	if err != nil {
		return err
	}
	copyFile := func(src, name string, mode os.FileMode) error {
		if strings.TrimSpace(src) == "" {
			return nil
		}
		raw, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return writeAtomic(dir, name, raw, mode)
	}
	if err := copyFile(files.FullChainPath, clientID+"-fullchain.pem", 0o644); err != nil {
		return err
	}
	if err := copyFile(files.KeyPath, clientID+"-key.pem", 0o600); err != nil {
		return err
	}
	if err := copyFile(files.CAPath, clientID+"-ca.crt", 0o644); err != nil {
		return err
	}

	refs := normalizeRefs(cfg.AllowedRefs)
	raw, err := json.MarshalIndent(allowlist{Refs: refs}, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(dir, allowlistName, append(raw, '\n'), 0o600)
}

// normalizeRefs deduplicates and trims the allowed refs, keeping a stable order.
func normalizeRefs(refs []string) []string {
	seen := make(map[string]bool, len(refs))
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	sort.Strings(out)
	return out
}

// writeAtomic writes data to name inside dir atomically with the given mode.
func writeAtomic(dir, name string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// LoadAllowlist reads the scoped projection authorization set for a resource.
// ok is false when no allowlist exists. A missing or malformed file yields an
// empty (deny-all) allowlist rather than an error, so authorization never
// degrades open.
func LoadAllowlist(stateDir, resourceUID string) (map[string]bool, bool) {
	if strings.TrimSpace(stateDir) == "" || strings.TrimSpace(resourceUID) == "" {
		return nil, false
	}
	dir, err := msipkg.CertDir(stateDir, resourceUID)
	if err != nil {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, allowlistName))
	if err != nil {
		return nil, false
	}
	var al allowlist
	if json.Unmarshal(raw, &al) != nil {
		return nil, false
	}
	set := make(map[string]bool, len(al.Refs))
	for _, ref := range al.Refs {
		ref = strings.TrimSpace(ref)
		if ref != "" {
			set[ref] = true
		}
	}
	return set, true
}
