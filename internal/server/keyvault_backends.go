package server

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/transit"
)

// pkiCertificateBackend delegates Key Vault certificate issuance to the MiniCloud
// internal PKI (real CA-signed public cert). Import stays on the default backend
// (public certificate import). It never returns private key material.
type pkiCertificateBackend struct {
	mgr      *pki.Manager
	fallback keyvault.CertificateBackend
}

func newPKICertificateBackend(mgr *pki.Manager) keyvault.CertificateBackend {
	return &pkiCertificateBackend{mgr: mgr, fallback: keyvault.NewDefaultCertificateBackend()}
}

func (b *pkiCertificateBackend) IssueCertificate(_ context.Context, req keyvault.CertificateIssueRequest) (keyvault.CertificateMaterial, error) {
	if b == nil || b.mgr == nil {
		return keyvault.CertificateMaterial{}, errors.New("pki backend unavailable")
	}
	issued, err := b.mgr.IssueCertificate(pkiRequest(req.Name, req.Policy))
	if err != nil {
		return keyvault.CertificateMaterial{}, err
	}
	cert, err := parseLeafCertificate(issued.CertificatePEM)
	if err != nil {
		return keyvault.CertificateMaterial{}, err
	}
	return keyvault.CertificateMaterial{
		CertificateDER: cert.Raw,
		NotBefore:      issued.NotBefore,
		NotAfter:       issued.NotAfter,
		Subject:        cert.Subject.String(),
		SerialNumber:   issued.SerialNumber,
	}, nil
}

func (b *pkiCertificateBackend) ImportCertificate(ctx context.Context, req keyvault.CertificateImportRequest) (keyvault.CertificateMaterial, error) {
	if b == nil || b.fallback == nil {
		return keyvault.CertificateMaterial{}, errors.New("pki backend unavailable")
	}
	return b.fallback.ImportCertificate(ctx, req)
}

// pkiRequest maps a Key Vault certificate policy to an internal PKI leaf request.
// A deliberate subject CN is parsed from the X.509 subject string; otherwise the
// certificate name becomes the CN so issuance never fails on a missing subject.
func pkiRequest(name string, policy keyvault.CertificatePolicy) pki.CertificateRequest {
	req := pki.CertificateRequest{}
	if policy.X509Properties != nil {
		xp := policy.X509Properties
		subject := strings.TrimSpace(xp.Subject)
		cn := subject
		if strings.HasPrefix(strings.ToUpper(cn), "CN=") {
			cn = strings.TrimSpace(cn[3:])
		}
		if cn == "" {
			cn = name
		}
		req.CommonName = cn
		req.DNSNames = append([]string{}, xp.DNSNames...)
		if xp.SubjectAlternativeNames != nil {
			req.DNSNames = append(req.DNSNames, xp.SubjectAlternativeNames.DNSNames...)
			for _, ip := range xp.SubjectAlternativeNames.IPAddresses {
				if parsed := net.ParseIP(ip); parsed != nil {
					req.IPAddresses = append(req.IPAddresses, parsed)
				}
			}
		}
		if xp.ValidityInMonths > 0 {
			req.TTL = time.Duration(xp.ValidityInMonths) * 30 * 24 * time.Hour
		}
	}
	if req.CommonName == "" {
		req.CommonName = name
	}
	req.ServerAuth = true
	req.ClientAuth = true
	return req
}

func parseLeafCertificate(pemData []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(pemData)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("invalid leaf certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

// transitKeyBackendAdapter adapts *transit.Service into the keyvault.TransitBackend
// seam, translating Key Vault symmetric operations into transit encrypt/decrypt
// calls. Ciphertext crossing this boundary is transit's base64-encoded envelope;
// key material never leaves transit.
type transitKeyBackendAdapter struct {
	svc *transit.Service
}

func newTransitKeyBackend(svc *transit.Service) keyvault.TransitBackend {
	return &transitKeyBackendAdapter{svc: svc}
}

func (a *transitKeyBackendAdapter) CreateKey(ctx context.Context, tenantUID, name string, keySize int) error {
	if a == nil || a.svc == nil {
		return errors.New("transit backend unavailable")
	}
	keyType := transit.TypeAES256GCM
	if keySize == 128 {
		keyType = transit.TypeAES128GCM
	}
	if keySize != 128 && keySize != 256 {
		return errors.New("unsupported transit key size")
	}
	_, err := a.svc.CreateKey(ctx, tenantUID, "keyvault", name, transit.CreateKeyOptions{Type: keyType})
	return err
}

func (a *transitKeyBackendAdapter) DeleteKey(ctx context.Context, tenantUID, name string) error {
	if a == nil || a.svc == nil {
		return errors.New("transit backend unavailable")
	}
	err := a.svc.DeleteKey(ctx, tenantUID, name)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

func (a *transitKeyBackendAdapter) Encrypt(ctx context.Context, tenantUID, name string, plaintext []byte) ([]byte, error) {
	if a == nil || a.svc == nil {
		return nil, errors.New("transit backend unavailable")
	}
	res, err := a.svc.Encrypt(ctx, tenantUID, "keyvault", transit.EncryptRequest{Name: name, Plaintext: plaintext})
	if err != nil {
		return nil, err
	}
	return []byte(res.Ciphertext), nil
}

func (a *transitKeyBackendAdapter) Decrypt(ctx context.Context, tenantUID, name string, ciphertext []byte) ([]byte, error) {
	if a == nil || a.svc == nil {
		return nil, errors.New("transit backend unavailable")
	}
	res, err := a.svc.Decrypt(ctx, tenantUID, "keyvault", transit.DecryptRequest{Name: name, Ciphertext: string(ciphertext)})
	if err != nil {
		return nil, err
	}
	return res.Plaintext, nil
}
