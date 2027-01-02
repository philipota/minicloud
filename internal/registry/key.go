package registry

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Signer struct {
	Key     *ecdsa.PrivateKey
	CertPEM []byte
	KeyID   string
}

// LoadOrCreateSigner loads the registry token signing key/certificate from dir
// or creates a self-signed ES256 pair atomically (key 0600, cert 0644).
func LoadOrCreateSigner(dir string) (*Signer, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, errors.New("répertoire de clé registry requis")
	}
	keyPath := filepath.Join(dir, "registry-token.key")
	certPath := filepath.Join(dir, "registry-token.crt")
	if keyRaw, kerr := os.ReadFile(keyPath); kerr == nil {
		if certRaw, cerr := os.ReadFile(certPath); cerr == nil {
			key, err := parseECKey(keyRaw)
			if err != nil {
				return nil, err
			}
			return &Signer{Key: key, CertPEM: certRaw, KeyID: RegistryKeyID(&key.PublicKey)}, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "MiniCloud Container Registry token signer"},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(10, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := writeAtomic(keyPath, keyPEM, 0o600); err != nil {
		return nil, err
	}
	if err := writeAtomic(certPath, certPEM, 0o644); err != nil {
		return nil, err
	}
	return &Signer{Key: key, CertPEM: certPEM, KeyID: RegistryKeyID(&key.PublicKey)}, nil
}

func parseECKey(keyPEM []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return nil, errors.New("clé registry PEM invalide")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("clé registry ECDSA P-256 requise")
	}
	return key, nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// RegistryKeyID returns the RFC 7638 JWK thumbprint of an EC P-256 public key,
// which is the key ID expected by distribution v3 rootcertbundle token auth.
func RegistryKeyID(pub *ecdsa.PublicKey) string {
	if pub == nil || pub.X == nil || pub.Y == nil {
		return ""
	}
	enc := func(v *big.Int) string {
		buf := make([]byte, 32)
		v.FillBytes(buf)
		return base64.RawURLEncoding.EncodeToString(buf)
	}
	canonical := fmt.Sprintf(`{"crv":"P-256","kty":"EC","x":"%s","y":"%s"}`, enc(pub.X), enc(pub.Y))
	sum := sha256.Sum256([]byte(canonical))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
