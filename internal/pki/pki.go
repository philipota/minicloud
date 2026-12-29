// Package pki implements MiniCloud's internal certificate authority.
//
// Profiles follow the platform contract: ECDSA P-384 roots and intermediate
// CAs signed with SHA-384, ECDSA P-256 leaf certificates signed with SHA-256,
// PKCS#8 private keys stored with 0600 permissions, and overlapping CA
// rotation through a shared trust bundle.
package pki

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	DefaultRootTTL         = 5 * 365 * 24 * time.Hour
	DefaultIntermediateTTL = 365 * 24 * time.Hour
	DefaultLeafTTL         = 90 * 24 * time.Hour
	DefaultRenewDays       = 30 * 24 * time.Hour
)

// Config tunes lifetimes and clock injection. Zero values use the platform
// defaults.
type Config struct {
	Now             func() time.Time
	RootTTL         time.Duration
	IntermediateTTL time.Duration
	LeafTTL         time.Duration
	RenewDays       time.Duration
}

// Manager owns the on-disk internal CA and leaf certificate store.
type Manager struct {
	mu              sync.Mutex
	dir             string
	now             func() time.Time
	rootTTL         time.Duration
	intermediateTTL time.Duration
	leafTTL         time.Duration
	renewDays       time.Duration
}

// CertificateRequest describes a leaf certificate to issue.
type CertificateRequest struct {
	CommonName  string
	DNSNames    []string
	IPAddresses []net.IP
	URIs        []*url.URL
	TTL         time.Duration
	ClientAuth  bool
	ServerAuth  bool
}

// IssuedCertificate is a complete leaf certificate bundle held in memory.
type IssuedCertificate struct {
	CertificatePEM []byte
	PrivateKeyPEM  []byte
	ChainPEM       []byte
	FullChainPEM   []byte
	RootPEM        []byte
	SerialNumber   string
	NotBefore      time.Time
	NotAfter       time.Time
	DNSNames       []string
	IPAddresses    []net.IP
}

// LeafFiles records the paths of a saved leaf bundle.
type LeafFiles struct {
	Dir           string
	CertPath      string
	KeyPath       string
	ChainPath     string
	FullChainPath string
	CAPath        string
}

// RotationResult reports what a maintenance cycle changed.
type RotationResult struct {
	RootRotated         bool
	IntermediateRotated bool
	TrustBundleChanged  bool
}

var leafNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// NewManager creates a Manager rooted in <stateDir>/pki.
func NewManager(stateDir string) (*Manager, error) {
	return NewManagerWithConfig(stateDir, Config{})
}

// NewManagerWithConfig creates a Manager with custom lifetimes or clock.
func NewManagerWithConfig(stateDir string, cfg Config) (*Manager, error) {
	if strings.TrimSpace(stateDir) == "" {
		return nil, errors.New("state dir requis pour la PKI interne")
	}
	dir := filepath.Join(stateDir, "pki")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{
		dir:             dir,
		now:             cfg.Now,
		rootTTL:         cfg.RootTTL,
		intermediateTTL: cfg.IntermediateTTL,
		leafTTL:         cfg.LeafTTL,
		renewDays:       cfg.RenewDays,
	}
	if m.now == nil {
		m.now = time.Now
	}
	if m.rootTTL <= 0 {
		m.rootTTL = DefaultRootTTL
	}
	if m.intermediateTTL <= 0 {
		m.intermediateTTL = DefaultIntermediateTTL
	}
	if m.leafTTL <= 0 {
		m.leafTTL = DefaultLeafTTL
	}
	if m.renewDays <= 0 {
		m.renewDays = DefaultRenewDays
	}
	return m, nil
}

func (m *Manager) currentTime() time.Time { return m.now().UTC() }

func (m *Manager) rootPath() string         { return filepath.Join(m.dir, "root.pem") }
func (m *Manager) rootKeyPath() string      { return filepath.Join(m.dir, "root.key") }
func (m *Manager) intermediatePath() string { return filepath.Join(m.dir, "intermediate.pem") }
func (m *Manager) intermediateKeyPath() string {
	return filepath.Join(m.dir, "intermediate.key")
}
func (m *Manager) trustBundlePath() string { return filepath.Join(m.dir, "trust-bundle.pem") }
func (m *Manager) previousDir() string     { return filepath.Join(m.dir, "previous") }
func (m *Manager) leavesDir() string       { return filepath.Join(m.dir, "leaves") }

func atomicWrite(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func encodeCert(cert *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
}

func encodeKey(key *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func decodeCertificate(data []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("certificat PEM invalide")
	}
	return x509.ParseCertificate(block.Bytes)
}

func decodePrivateKey(data []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("clé privée PEM invalide")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		ec, ok := key.(*ecdsa.PrivateKey)
		if !ok {
			return nil, errors.New("clé privée ECDSA requise")
		}
		return ec, nil
	}
	if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, errors.New("clé privée ECDSA illisible")
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 127)
	for {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return nil, err
		}
		if n.Sign() > 0 {
			return n, nil
		}
	}
}

func subjectKeyID(pub *ecdsa.PublicKey) ([]byte, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(der)
	return sum[:20], nil
}

func newCAKey() (*ecdsa.PrivateKey, error) {
	return ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
}

func newLeafKey() (*ecdsa.PrivateKey, error) {
	return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
}

func (m *Manager) newRoot(now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := newCAKey()
	if err != nil {
		return nil, nil, err
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, err
	}
	ski, err := subjectKeyID(&key.PublicKey)
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"MiniCloud"},
			CommonName:   "MiniCloud Internal Root CA",
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(m.rootTTL),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            1,
		MaxPathLenZero:        false,
		SubjectKeyId:          ski,
		AuthorityKeyId:        ski,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func (m *Manager) newIntermediate(parent *x509.Certificate, parentKey *ecdsa.PrivateKey, now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := newCAKey()
	if err != nil {
		return nil, nil, err
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, err
	}
	ski, err := subjectKeyID(&key.PublicKey)
	if err != nil {
		return nil, nil, err
	}
	notAfter := now.Add(m.intermediateTTL)
	if parent.NotAfter.Before(notAfter) {
		notAfter = parent.NotAfter
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"MiniCloud"},
			CommonName:   "MiniCloud Internal Intermediate CA",
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		SubjectKeyId:          ski,
		AuthorityKeyId:        parent.SubjectKeyId,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func (m *Manager) writeCA(root *x509.Certificate, rootKey *ecdsa.PrivateKey, inter *x509.Certificate, interKey *ecdsa.PrivateKey) error {
	rootKeyPEM, err := encodeKey(rootKey)
	if err != nil {
		return err
	}
	interKeyPEM, err := encodeKey(interKey)
	if err != nil {
		return err
	}
	if err := atomicWrite(m.rootPath(), encodeCert(root), 0o644); err != nil {
		return err
	}
	if err := atomicWrite(m.rootKeyPath(), rootKeyPEM, 0o600); err != nil {
		return err
	}
	if err := atomicWrite(m.intermediatePath(), encodeCert(inter), 0o644); err != nil {
		return err
	}
	if err := atomicWrite(m.intermediateKeyPath(), interKeyPEM, 0o600); err != nil {
		return err
	}
	return m.rebuildTrustBundle(root, inter)
}

func (m *Manager) readCA() (*x509.Certificate, *ecdsa.PrivateKey, *x509.Certificate, *ecdsa.PrivateKey, error) {
	rootRaw, err := os.ReadFile(m.rootPath())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	root, err := decodeCertificate(rootRaw)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("racine PKI: %w", err)
	}
	rootKeyRaw, err := os.ReadFile(m.rootKeyPath())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	rootKey, err := decodePrivateKey(rootKeyRaw)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("clé racine PKI: %w", err)
	}
	interRaw, err := os.ReadFile(m.intermediatePath())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	inter, err := decodeCertificate(interRaw)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("intermédiaire PKI: %w", err)
	}
	interKeyRaw, err := os.ReadFile(m.intermediateKeyPath())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	interKey, err := decodePrivateKey(interKeyRaw)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("clé intermédiaire PKI: %w", err)
	}
	if !root.IsCA || !inter.IsCA {
		return nil, nil, nil, nil, errors.New("certificats CA invalides")
	}
	if root.PublicKeyAlgorithm != x509.ECDSA || inter.PublicKeyAlgorithm != x509.ECDSA {
		return nil, nil, nil, nil, errors.New("courbe CA non ECDSA")
	}
	return root, rootKey, inter, interKey, nil
}

func certsFromPEM(data []byte) []*x509.Certificate {
	var out []*x509.Certificate
	for {
		block, rest := pem.Decode(data)
		if block == nil {
			break
		}
		data = rest
		if block.Type != "CERTIFICATE" {
			continue
		}
		if cert, err := x509.ParseCertificate(block.Bytes); err == nil {
			out = append(out, cert)
		}
	}
	return out
}

func (m *Manager) rebuildTrustBundle(root, inter *x509.Certificate) error {
	now := m.currentTime()
	seen := map[string]bool{}
	var certs []*x509.Certificate
	add := func(c *x509.Certificate) {
		if c == nil || now.After(c.NotAfter) {
			return
		}
		key := hex.EncodeToString(c.Raw)
		if seen[key] {
			return
		}
		seen[key] = true
		certs = append(certs, c)
	}
	add(inter)
	add(root)
	entries, _ := os.ReadDir(m.previousDir())
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".pem") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(m.previousDir(), entry.Name()))
		if err != nil {
			continue
		}
		for _, c := range certsFromPEM(raw) {
			add(c)
		}
	}
	var buf bytes.Buffer
	for _, c := range certs {
		buf.Write(encodeCert(c))
	}
	return atomicWrite(m.trustBundlePath(), buf.Bytes(), 0o644)
}

func (m *Manager) archivePrevious(kind string, cert *x509.Certificate) error {
	if cert == nil {
		return nil
	}
	name := fmt.Sprintf("%s-%s.pem", kind, cert.SerialNumber.Text(16))
	return atomicWrite(filepath.Join(m.previousDir(), name), encodeCert(cert), 0o644)
}

// CAInfo exposes non-secret certificate metadata.
type CAInfo struct {
	Subject   string    `json:"subject"`
	Issuer    string    `json:"issuer"`
	NotBefore time.Time `json:"notBefore"`
	NotAfter  time.Time `json:"notAfter"`
}

// LeafInfo exposes metadata for a stored leaf certificate (never its key).
type LeafInfo struct {
	Name      string    `json:"name"`
	Subject   string    `json:"subject"`
	NotBefore time.Time `json:"notBefore"`
	NotAfter  time.Time `json:"notAfter"`
	DNSNames  []string  `json:"dnsNames,omitempty"`
}

// Status is the safe PKI dashboard view.
type Status struct {
	Root         CAInfo     `json:"root"`
	Intermediate CAInfo     `json:"intermediate"`
	Leaves       []LeafInfo `json:"leaves"`
	TrustBundle  string     `json:"trustBundle"`
}

func (m *Manager) Status() (Status, error) {
	root, err := m.RootCertificate()
	if err != nil {
		return Status{}, err
	}
	inter, err := m.IntermediateCertificate()
	if err != nil {
		return Status{}, err
	}
	out := Status{
		Root:         CAInfo{Subject: root.Subject.String(), Issuer: root.Issuer.String(), NotBefore: root.NotBefore.UTC(), NotAfter: root.NotAfter.UTC()},
		Intermediate: CAInfo{Subject: inter.Subject.String(), Issuer: inter.Issuer.String(), NotBefore: inter.NotBefore.UTC(), NotAfter: inter.NotAfter.UTC()},
		Leaves:       []LeafInfo{},
		TrustBundle:  m.trustBundlePath(),
	}
	entries, err := os.ReadDir(m.leavesDir())
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return Status{}, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(m.leavesDir(), entry.Name(), "cert.pem"))
		if rerr != nil {
			continue
		}
		cert, cerr := decodeCertificate(raw)
		if cerr != nil {
			continue
		}
		out.Leaves = append(out.Leaves, LeafInfo{
			Name: entry.Name(), Subject: cert.Subject.String(),
			NotBefore: cert.NotBefore.UTC(), NotAfter: cert.NotAfter.UTC(), DNSNames: cert.DNSNames,
		})
	}
	return out, nil
}

// Ensure initializes the CA hierarchy on first use and validates existing
// files on later calls.
func (m *Manager) Ensure() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ensureLocked()
}

func (m *Manager) ensureLocked() error {
	_, rootKeyErr := os.Stat(m.rootKeyPath())
	_, rootErr := os.Stat(m.rootPath())
	_, interKeyErr := os.Stat(m.intermediateKeyPath())
	_, interErr := os.Stat(m.intermediatePath())
	if rootErr == nil && rootKeyErr == nil && interErr == nil && interKeyErr == nil {
		if _, _, _, _, err := m.readCA(); err != nil {
			return err
		}
		root, _, inter, _, err := m.readCA()
		if err != nil {
			return err
		}
		return m.rebuildTrustBundle(root, inter)
	}
	if !os.IsNotExist(rootErr) || !os.IsNotExist(rootKeyErr) || !os.IsNotExist(interErr) || !os.IsNotExist(interKeyErr) {
		if rootErr != nil || rootKeyErr != nil || interErr != nil || interKeyErr != nil {
			return errors.New("PKI interne incomplète: racine et intermédiaire requis")
		}
	}
	now := m.currentTime()
	root, rootKey, err := m.newRoot(now)
	if err != nil {
		return err
	}
	inter, interKey, err := m.newIntermediate(root, rootKey, now)
	if err != nil {
		return err
	}
	return m.writeCA(root, rootKey, inter, interKey)
}

// ShouldRenew reports whether a certificate has entered the renewal window:
// less than one third of its lifetime remaining or less than the configured
// renewal days.
func (m *Manager) ShouldRenew(notBefore, notAfter, now time.Time) bool {
	if now.IsZero() {
		now = m.currentTime()
	}
	if !now.Before(notAfter) {
		return true
	}
	lifetime := notAfter.Sub(notBefore)
	if lifetime <= 0 {
		return true
	}
	remaining := notAfter.Sub(now)
	if remaining <= lifetime/3 {
		return true
	}
	return remaining <= m.renewDays
}

// CheckAndRotate rotates the intermediate and/or root CA when they enter the
// renewal window, archiving the previous public certificates so the trust
// bundle keeps validating existing leaves throughout the overlap.
func (m *Manager) CheckAndRotate(now time.Time) (RotationResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureLocked(); err != nil {
		return RotationResult{}, err
	}
	if now.IsZero() {
		now = m.currentTime()
	}
	var result RotationResult
	root, rootKey, inter, interKey, err := m.readCA()
	if err != nil {
		return result, err
	}
	if !m.ShouldRenew(root.NotBefore, root.NotAfter, now) && !m.ShouldRenew(inter.NotBefore, inter.NotAfter, now) {
		return result, nil
	}
	if m.ShouldRenew(root.NotBefore, root.NotAfter, now) {
		if err := m.archivePrevious("root", root); err != nil {
			return result, err
		}
		if err := m.archivePrevious("intermediate", inter); err != nil {
			return result, err
		}
		newRoot, newRootKey, err := m.newRoot(now)
		if err != nil {
			return result, err
		}
		newInter, newInterKey, err := m.newIntermediate(newRoot, newRootKey, now)
		if err != nil {
			return result, err
		}
		if err := m.writeCA(newRoot, newRootKey, newInter, newInterKey); err != nil {
			return result, err
		}
		result.RootRotated = true
		result.IntermediateRotated = true
		result.TrustBundleChanged = true
		return result, m.pruneExpired(now)
	}
	if m.ShouldRenew(inter.NotBefore, inter.NotAfter, now) {
		if err := m.archivePrevious("intermediate", inter); err != nil {
			return result, err
		}
		newInter, newInterKey, err := m.newIntermediate(root, rootKey, now)
		if err != nil {
			return result, err
		}
		rootKeyPEM, err := encodeKey(rootKey)
		if err != nil {
			return result, err
		}
		interKeyPEM, err := encodeKey(newInterKey)
		if err != nil {
			return result, err
		}
		if err := atomicWrite(m.rootPath(), encodeCert(root), 0o644); err != nil {
			return result, err
		}
		if err := atomicWrite(m.rootKeyPath(), rootKeyPEM, 0o600); err != nil {
			return result, err
		}
		if err := atomicWrite(m.intermediatePath(), encodeCert(newInter), 0o644); err != nil {
			return result, err
		}
		if err := atomicWrite(m.intermediateKeyPath(), interKeyPEM, 0o600); err != nil {
			return result, err
		}
		if err := m.rebuildTrustBundle(root, newInter); err != nil {
			return result, err
		}
		result.IntermediateRotated = true
		result.TrustBundleChanged = true
		return result, m.pruneExpired(now)
	}
	_ = interKey
	return result, nil
}

func (m *Manager) pruneExpired(now time.Time) error {
	entries, err := os.ReadDir(m.previousDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".pem") {
			continue
		}
		path := filepath.Join(m.previousDir(), entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		keep := false
		for _, c := range certsFromPEM(raw) {
			if now.Before(c.NotAfter) {
				keep = true
			}
		}
		if !keep {
			_ = os.Remove(path)
		}
	}
	return nil
}

// RootCertificate returns the active root certificate.
func (m *Manager) RootCertificate() (*x509.Certificate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureLocked(); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(m.rootPath())
	if err != nil {
		return nil, err
	}
	return decodeCertificate(raw)
}

// IntermediateCertificate returns the active intermediate certificate.
func (m *Manager) IntermediateCertificate() (*x509.Certificate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureLocked(); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(m.intermediatePath())
	if err != nil {
		return nil, err
	}
	return decodeCertificate(raw)
}

// TrustBundlePEM returns the trust bundle containing active and overlapping
// root/intermediate certificates.
func (m *Manager) TrustBundlePEM() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureLocked(); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(m.trustBundlePath())
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// TrustBundlePath returns the path of the shared trust bundle file.
func (m *Manager) TrustBundlePath() string { return m.trustBundlePath() }

// LeafStoreDir returns the base directory used to persist leaves by name.
func (m *Manager) LeafStoreDir() string { return m.leavesDir() }

func normalizeDNSNames(names []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func normalizeIPs(ips []net.IP) []net.IP {
	seen := map[string]bool{}
	out := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		if ip == nil {
			continue
		}
		key := ip.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ip)
	}
	return out
}

// IssueCertificate signs a new ECDSA P-256 leaf with the active intermediate.
func (m *Manager) IssueCertificate(req CertificateRequest) (IssuedCertificate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureLocked(); err != nil {
		return IssuedCertificate{}, err
	}
	root, _, inter, interKey, err := m.readCA()
	if err != nil {
		return IssuedCertificate{}, err
	}
	now := m.currentTime()
	ttl := req.TTL
	if ttl <= 0 {
		ttl = m.leafTTL
	}
	if ttl > 365*24*time.Hour {
		return IssuedCertificate{}, errors.New("durée de vie de feuille maximale dépassée")
	}
	notAfter := now.Add(ttl)
	// A leaf must never outlive its issuing intermediate.
	if notAfter.After(inter.NotAfter) {
		notAfter = inter.NotAfter
	}
	dnsNames := normalizeDNSNames(req.DNSNames)
	ips := normalizeIPs(req.IPAddresses)
	if len(dnsNames) == 0 && len(ips) == 0 && len(req.URIs) == 0 && strings.TrimSpace(req.CommonName) == "" {
		return IssuedCertificate{}, errors.New("sujet de certificat requis")
	}
	cn := strings.TrimSpace(req.CommonName)
	if cn == "" {
		if len(dnsNames) > 0 {
			cn = dnsNames[0]
		} else if len(ips) > 0 {
			cn = ips[0].String()
		}
	}
	key, err := newLeafKey()
	if err != nil {
		return IssuedCertificate{}, err
	}
	serial, err := randomSerial()
	if err != nil {
		return IssuedCertificate{}, err
	}
	ski, err := subjectKeyID(&key.PublicKey)
	if err != nil {
		return IssuedCertificate{}, err
	}
	ext := []x509.ExtKeyUsage{}
	if req.ClientAuth {
		ext = append(ext, x509.ExtKeyUsageClientAuth)
	}
	if req.ServerAuth || (!req.ClientAuth && !req.ServerAuth) {
		ext = append(ext, x509.ExtKeyUsageServerAuth)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"MiniCloud"},
			CommonName:   cn,
		},
		NotBefore:             now.Add(-1 * time.Minute),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           ext,
		BasicConstraintsValid: true,
		IsCA:                  false,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
		URIs:                  req.URIs,
		SubjectKeyId:          ski,
		AuthorityKeyId:        inter.SubjectKeyId,
		SignatureAlgorithm:    x509.ECDSAWithSHA256,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, inter, &key.PublicKey, interKey)
	if err != nil {
		return IssuedCertificate{}, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return IssuedCertificate{}, err
	}
	keyPEM, err := encodeKey(key)
	if err != nil {
		return IssuedCertificate{}, err
	}
	leafPEM := encodeCert(cert)
	interPEM := encodeCert(inter)
	rootPEM := encodeCert(root)
	full := append(append(append([]byte{}, leafPEM...), interPEM...), rootPEM...)
	return IssuedCertificate{
		CertificatePEM: leafPEM,
		PrivateKeyPEM:  keyPEM,
		ChainPEM:       interPEM,
		FullChainPEM:   full,
		RootPEM:        rootPEM,
		SerialNumber:   cert.SerialNumber.Text(16),
		NotBefore:      cert.NotBefore,
		NotAfter:       cert.NotAfter,
		DNSNames:       dnsNames,
		IPAddresses:    ips,
	}, nil
}

// ServerLeafRequest returns the standard internal server certificate request
// for a workload pod: loopback, localhost, the rootless host-loopback alias,
// the resource-specific internal name and the wildcard for the configured
// internal domain. The 169.254.1.2 alias lets isolated rootless pods verify
// TLS when reaching loopback-only host services through pasta forwarding.
func ServerLeafRequest(resourceUID, internalDomain string) CertificateRequest {
	domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(internalDomain)), ".")
	if domain == "" {
		domain = "home.lab"
	}
	return CertificateRequest{
		CommonName:  "minicloud-" + resourceUID,
		DNSNames:    []string{"localhost", resourceUID + "." + domain, "*." + domain},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1"), net.ParseIP("169.254.1.2")},
		ServerAuth:  true,
	}
}

// IssueServerCertificate issues a server-auth certificate for the supplied
// DNS names and IP addresses.
func (m *Manager) IssueServerCertificate(hosts []string, ips []net.IP, ttl time.Duration) (IssuedCertificate, error) {
	return m.IssueCertificate(CertificateRequest{DNSNames: hosts, IPAddresses: ips, TTL: ttl, ServerAuth: true})
}

// IssueClientCertificate issues a client-auth certificate.
func (m *Manager) IssueClientCertificate(commonName string, uris []*url.URL, ttl time.Duration) (IssuedCertificate, error) {
	return m.IssueCertificate(CertificateRequest{CommonName: commonName, URIs: uris, TTL: ttl, ClientAuth: true})
}

// LeafPath returns the directory for a named leaf certificate.
func (m *Manager) LeafPath(name string) (string, error) {
	if !leafNameRE.MatchString(name) {
		return "", fmt.Errorf("nom de feuille invalide: %q", name)
	}
	return filepath.Join(m.leavesDir(), name), nil
}

// SaveLeaf writes a leaf bundle atomically into the named leaf directory.
// Existing valid files are left untouched if writing any temp file fails.
func (m *Manager) SaveLeaf(name string, cert IssuedCertificate) (LeafFiles, error) {
	dir, err := m.LeafPath(name)
	if err != nil {
		return LeafFiles{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return LeafFiles{}, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return LeafFiles{}, err
	}
	trust, err := m.TrustBundlePEM()
	if err != nil {
		return LeafFiles{}, err
	}
	chain := cert.ChainPEM
	if len(chain) == 0 {
		im, err := m.IntermediateCertificate()
		if err != nil {
			return LeafFiles{}, err
		}
		chain = encodeCert(im)
	}
	files := []struct {
		name string
		data []byte
		perm os.FileMode
	}{
		{"cert.pem", cert.CertificatePEM, 0o644},
		{"chain.pem", chain, 0o644},
		{"fullchain.pem", append(append([]byte{}, cert.CertificatePEM...), chain...), 0o644},
		{"key.pem", cert.PrivateKeyPEM, 0o600},
		{"ca.crt", trust, 0o644},
	}
	tmps := make([]string, len(files))
	cleanup := func() {
		for _, p := range tmps {
			if p != "" {
				_ = os.Remove(p)
			}
		}
	}
	for i, f := range files {
		tmp, err := os.CreateTemp(dir, ".tmp-*")
		if err != nil {
			cleanup()
			return LeafFiles{}, err
		}
		tmps[i] = tmp.Name()
		if err := tmp.Chmod(f.perm); err != nil {
			_ = tmp.Close()
			cleanup()
			return LeafFiles{}, err
		}
		if _, err := tmp.Write(f.data); err != nil {
			_ = tmp.Close()
			cleanup()
			return LeafFiles{}, err
		}
		if err := tmp.Sync(); err != nil {
			_ = tmp.Close()
			cleanup()
			return LeafFiles{}, err
		}
		if err := tmp.Close(); err != nil {
			cleanup()
			return LeafFiles{}, err
		}
	}
	for i, f := range files {
		if err := os.Rename(tmps[i], filepath.Join(dir, f.name)); err != nil {
			cleanup()
			return LeafFiles{}, err
		}
		tmps[i] = ""
	}
	return LeafFiles{
		Dir:           dir,
		CertPath:      filepath.Join(dir, "cert.pem"),
		KeyPath:       filepath.Join(dir, "key.pem"),
		ChainPath:     filepath.Join(dir, "chain.pem"),
		FullChainPath: filepath.Join(dir, "fullchain.pem"),
		CAPath:        filepath.Join(dir, "ca.crt"),
	}, nil
}

func certMatchesRequest(cert *x509.Certificate, req CertificateRequest) bool {
	wantDNS := normalizeDNSNames(req.DNSNames)
	gotDNS := normalizeDNSNames(cert.DNSNames)
	if len(wantDNS) != len(gotDNS) {
		return false
	}
	dnsSet := map[string]bool{}
	for _, n := range gotDNS {
		dnsSet[n] = true
	}
	for _, n := range wantDNS {
		if !dnsSet[n] {
			return false
		}
	}
	wantIPs := normalizeIPs(req.IPAddresses)
	if len(wantIPs) != len(cert.IPAddresses) {
		return false
	}
	ipSet := map[string]bool{}
	for _, ip := range cert.IPAddresses {
		ipSet[ip.String()] = true
	}
	for _, ip := range wantIPs {
		if !ipSet[ip.String()] {
			return false
		}
	}
	if strings.TrimSpace(req.CommonName) != "" && cert.Subject.CommonName != strings.TrimSpace(req.CommonName) {
		// CommonName defaults to the first SAN; only compare when it carries a
		// deliberate explicit value not already covered by SANs.
		if len(wantDNS) == 0 && len(wantIPs) == 0 {
			return false
		}
	}
	if req.ClientAuth {
		hasClient := false
		for _, ext := range cert.ExtKeyUsage {
			if ext == x509.ExtKeyUsageClientAuth {
				hasClient = true
			}
		}
		if !hasClient {
			return false
		}
	}
	return true
}

type leafMetadata struct {
	CommonName  string   `json:"commonName,omitempty"`
	DNSNames    []string `json:"dnsNames,omitempty"`
	IPAddresses []string `json:"ipAddresses,omitempty"`
	URIs        []string `json:"uris,omitempty"`
	TTLSeconds  int64    `json:"ttlSeconds,omitempty"`
	ClientAuth  bool     `json:"clientAuth,omitempty"`
	ServerAuth  bool     `json:"serverAuth,omitempty"`
}

func metadataFromRequest(req CertificateRequest) leafMetadata {
	meta := leafMetadata{CommonName: req.CommonName, DNSNames: normalizeDNSNames(req.DNSNames), TTLSeconds: int64(req.TTL / time.Second), ClientAuth: req.ClientAuth, ServerAuth: req.ServerAuth}
	for _, ip := range normalizeIPs(req.IPAddresses) {
		meta.IPAddresses = append(meta.IPAddresses, ip.String())
	}
	for _, u := range req.URIs {
		if u != nil {
			meta.URIs = append(meta.URIs, u.String())
		}
	}
	return meta
}

func requestFromMetadata(meta leafMetadata) CertificateRequest {
	req := CertificateRequest{CommonName: meta.CommonName, DNSNames: meta.DNSNames, TTL: time.Duration(meta.TTLSeconds) * time.Second, ClientAuth: meta.ClientAuth, ServerAuth: meta.ServerAuth}
	for _, raw := range meta.IPAddresses {
		if ip := net.ParseIP(raw); ip != nil {
			req.IPAddresses = append(req.IPAddresses, ip)
		}
	}
	for _, raw := range meta.URIs {
		if u, err := url.Parse(raw); err == nil {
			req.URIs = append(req.URIs, u)
		}
	}
	return req
}

// WriteLeafMetadata persists the issuance request next to a leaf so the
// maintenance loop can renew it transparently without caller callbacks.
func (m *Manager) WriteLeafMetadata(name string, req CertificateRequest) error {
	dir, err := m.LeafPath(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(metadataFromRequest(req), "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(dir, "meta.json"), append(raw, '\n'), 0o644)
}

// RenewDueLeaves scans stored leaves and renews every certificate whose
// metadata is present and whose lifetime entered the renewal window. It
// returns the names of renewed leaves.
func (m *Manager) RenewDueLeaves(now time.Time) ([]string, error) {
	if now.IsZero() {
		now = m.currentTime()
	}
	entries, err := os.ReadDir(m.leavesDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var renewed []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		dir := filepath.Join(m.leavesDir(), name)
		metaRaw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			continue
		}
		var meta leafMetadata
		if err := json.Unmarshal(metaRaw, &meta); err != nil {
			continue
		}
		req := requestFromMetadata(meta)
		certRaw, cerr := os.ReadFile(filepath.Join(dir, "cert.pem"))
		needs := cerr != nil
		if cerr == nil {
			if cert, perr := decodeCertificate(certRaw); perr != nil || !certMatchesRequest(cert, req) || m.ShouldRenew(cert.NotBefore, cert.NotAfter, now) {
				needs = true
			}
		}
		if !needs {
			continue
		}
		issued, err := m.IssueCertificate(req)
		if err != nil {
			return renewed, fmt.Errorf("renouvellement feuille %s: %w", name, err)
		}
		if _, err := m.SaveLeaf(name, issued); err != nil {
			return renewed, fmt.Errorf("écriture feuille %s: %w", name, err)
		}
		if err := m.WriteLeafMetadata(name, req); err != nil {
			return renewed, err
		}
		renewed = append(renewed, name)
	}
	return renewed, nil
}

// EnsureLeaf loads the named leaf and issues it on first use, when its SANs
// no longer match the request, or when it enters the renewal window. On
// renewal failure the previously valid files remain in place.
func (m *Manager) EnsureLeaf(name string, req CertificateRequest, now time.Time) (IssuedCertificate, bool, LeafFiles, error) {
	if now.IsZero() {
		now = m.currentTime()
	}
	lf, err := m.leafFiles(name)
	if err != nil {
		return IssuedCertificate{}, false, LeafFiles{}, err
	}
	if raw, rerr := os.ReadFile(lf.CertPath); rerr == nil {
		if cert, perr := decodeCertificate(raw); perr == nil && certMatchesRequest(cert, req) {
			if !m.ShouldRenew(cert.NotBefore, cert.NotAfter, now) {
				keyRaw, kerr := os.ReadFile(lf.KeyPath)
				if kerr == nil {
					chainRaw, _ := os.ReadFile(lf.ChainPath)
					rootRaw, _ := os.ReadFile(m.rootPath())
					full := append(append([]byte{}, raw...), chainRaw...)
					if len(rootRaw) > 0 {
						full = append(full, rootRaw...)
					}
					return IssuedCertificate{
						CertificatePEM: raw,
						PrivateKeyPEM:  keyRaw,
						ChainPEM:       chainRaw,
						FullChainPEM:   full,
						RootPEM:        rootRaw,
						NotBefore:      cert.NotBefore,
						NotAfter:       cert.NotAfter,
						SerialNumber:   cert.SerialNumber.Text(16),
						DNSNames:       cert.DNSNames,
						IPAddresses:    cert.IPAddresses,
					}, false, lf, nil
				}
			}
		}
	}
	issued, err := m.IssueCertificate(req)
	if err != nil {
		return IssuedCertificate{}, false, lf, err
	}
	saved, err := m.SaveLeaf(name, issued)
	if err != nil {
		return IssuedCertificate{}, false, lf, err
	}
	if err := m.WriteLeafMetadata(name, req); err != nil {
		return IssuedCertificate{}, false, lf, err
	}
	return issued, true, saved, nil
}

func (m *Manager) leafFiles(name string) (LeafFiles, error) {
	dir, err := m.LeafPath(name)
	if err != nil {
		return LeafFiles{}, err
	}
	return LeafFiles{
		Dir:           dir,
		CertPath:      filepath.Join(dir, "cert.pem"),
		KeyPath:       filepath.Join(dir, "key.pem"),
		ChainPath:     filepath.Join(dir, "chain.pem"),
		FullChainPath: filepath.Join(dir, "fullchain.pem"),
		CAPath:        filepath.Join(dir, "ca.crt"),
	}, nil
}

// LoadLeaf loads a TLS keypair for a stored leaf.
func (m *Manager) LoadLeaf(name string) (tls.Certificate, LeafFiles, error) {
	lf, err := m.leafFiles(name)
	if err != nil {
		return tls.Certificate{}, LeafFiles{}, err
	}
	cert, err := tls.LoadX509KeyPair(lf.FullChainPath, lf.KeyPath)
	if err != nil {
		return tls.Certificate{}, lf, err
	}
	return cert, lf, nil
}

// RemoveLeaf removes a stored leaf directory.
func (m *Manager) RemoveLeaf(name string) error {
	dir, err := m.LeafPath(name)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// VerifyLeaf verifies a leaf certificate against the trust bundle and
// optional DNS name, returning the parsed certificate.
func VerifyLeaf(certPEM, bundlePEM []byte, dnsName string) (*x509.Certificate, error) {
	return VerifyLeafAt(certPEM, bundlePEM, dnsName, time.Time{})
}

// VerifyLeafAt verifies a leaf at a specific time (zero means now).
func VerifyLeafAt(certPEM, bundlePEM []byte, dnsName string, at time.Time) (*x509.Certificate, error) {
	leaf, err := decodeCertificate(certPEM)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(bundlePEM) {
		return nil, errors.New("bundle de confiance vide ou invalide")
	}
	inter := x509.NewCertPool()
	// Trust anchors and intermediate CAs both live in the shared bundle.
	opts := x509.VerifyOptions{Roots: roots, Intermediates: inter, DNSName: dnsName, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}, CurrentTime: at}
	if _, err := leaf.Verify(opts); err != nil {
		return nil, err
	}
	return leaf, nil
}

// ParseCertificate parses the first PEM certificate.
func ParseCertificate(data []byte) (*x509.Certificate, error) { return decodeCertificate(data) }

// PEMFromCert encodes a certificate to PEM.
func PEMFromCert(cert *x509.Certificate) []byte { return encodeCert(cert) }

// KeyFingerprint returns the hex SHA-256 fingerprint of a certificate DER.
func KeyFingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return strings.ToLower(hex.EncodeToString(sum[:]))
}

// RunMaintenance runs CheckAndRotate periodically until ctx is cancelled.
func (m *Manager) RunMaintenance(ctx context.Context, interval time.Duration, onRotate func(RotationResult)) {
	if interval <= 0 {
		interval = time.Hour
	}
	tick := func() {
		res, err := m.CheckAndRotate(time.Time{})
		if err == nil {
			if _, rerr := m.RenewDueLeaves(time.Time{}); rerr == nil && (res.RootRotated || res.IntermediateRotated) && onRotate != nil {
				onRotate(res)
			}
		}
	}
	tick()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick()
		}
	}
}
