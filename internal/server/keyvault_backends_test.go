package server

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net/http"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/pki"
)

func TestKeyVaultCertificateIssuedByPKIManager(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/keyvault/orders"

	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/certificates/web?api-version=7.4", e.ownerToken, map[string]any{
		"policy": map[string]any{
			"x509_props": map[string]any{
				"subject":            "CN=web.example.test",
				"dns_names":          []string{"web.example.test"},
				"validity_in_months": 3,
			},
		},
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("PUT certificate=%d body=%s", st, string(raw))
	}
	if strings.Contains(string(raw), "PRIVATE KEY") || strings.Contains(string(raw), "privateKey") {
		t.Fatalf("certificate response leaked private key material: %s", string(raw))
	}
	bundle := keyVaultDecode[keyvault.CertificateBundle](t, raw)
	der, err := base64.StdEncoding.DecodeString(bundle.Cer)
	if err != nil {
		t.Fatalf("decode cer: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse cert: %v", err)
	}
	// Signed by the internal intermediate CA, not a self-signed default leaf.
	if cert.Issuer.CommonName != "MiniCloud Internal Intermediate CA" {
		t.Fatalf("issuer=%q want internal intermediate CA (PKI-signed)", cert.Issuer.CommonName)
	}
	if cert.IsCA {
		t.Fatalf("Key Vault certificate should be a leaf, not a CA")
	}
	if cert.Subject.CommonName != "web.example.test" {
		t.Fatalf("subject CN=%q want web.example.test", cert.Subject.CommonName)
	}

	// The issued leaf must chain to the PKI trust bundle.
	trust, err := e.srv.pki.TrustBundlePEM()
	if err != nil {
		t.Fatal(err)
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if _, err := pki.VerifyLeaf(leafPEM, trust, "web.example.test"); err != nil {
		t.Fatalf("cert does not chain to PKI trust bundle: %v", err)
	}
}

func TestKeyVaultKeyOperationsDelegateToTransit(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/keyvault/orders"

	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, base+"/keys/enc-key?api-version=7.4", e.ownerToken, map[string]any{
		"kty": "oct", "key_size": 256, "key_ops": []string{"encrypt", "decrypt", "wrapKey", "unwrapKey"},
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("PUT key=%d body=%s", st, string(raw))
	}
	keyBundle := keyVaultDecode[keyvault.KeyBundle](t, raw)
	version := keyBundle.Key.Kid[strings.LastIndex(keyBundle.Key.Kid, "/")+1:]

	// Encrypt must carry the transit envelope prefix, proving delegation to
	// internal/transit (the in-process AES-GCM backend emits bare nonce+ciphertext).
	const plaintext = "transit-delegated-plaintext"
	encB64 := base64.RawURLEncoding.EncodeToString([]byte(plaintext))
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPost, base+"/keys/enc-key/"+version+"/encrypt?api-version=7.4", e.ownerToken, map[string]any{
		"alg": "A256GCM", "value": encB64,
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("encrypt=%d body=%s", st, string(raw))
	}
	enc := keyVaultDecode[keyvault.KeyOperationResult](t, raw)
	ctBytes, err := base64.RawURLEncoding.DecodeString(enc.Value)
	if err != nil {
		t.Fatalf("decode ciphertext: %v", err)
	}
	if !strings.HasPrefix(string(ctBytes), "mc:v") {
		t.Fatalf("ciphertext %q missing transit envelope prefix", string(ctBytes))
	}

	// Decrypt round-trips through transit.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPost, base+"/keys/enc-key/"+version+"/decrypt?api-version=7.4", e.ownerToken, map[string]any{
		"alg": "A256GCM", "value": enc.Value,
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("decrypt=%d body=%s", st, string(raw))
	}
	dec := keyVaultDecode[keyvault.KeyOperationResult](t, raw)
	got, err := base64.RawURLEncoding.DecodeString(dec.Value)
	if err != nil || string(got) != plaintext {
		t.Fatalf("decrypt mismatch: %q err=%v", got, err)
	}

	// wrapKey/unwrapKey also delegate through transit.
	wrapVal := base64.RawURLEncoding.EncodeToString([]byte("wrapped-key-material"))
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPost, base+"/keys/enc-key/"+version+"/wrapkey?api-version=7.4", e.ownerToken, map[string]any{
		"alg": "A256GCM", "value": wrapVal,
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("wrap=%d body=%s", st, string(raw))
	}
	wrap := keyVaultDecode[keyvault.KeyOperationResult](t, raw)
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPost, base+"/keys/enc-key/"+version+"/unwrapkey?api-version=7.4", e.ownerToken, map[string]any{
		"alg": "A256GCM", "value": wrap.Value,
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("unwrap=%d body=%s", st, string(raw))
	}
	unwrapped := keyVaultDecode[keyvault.KeyOperationResult](t, raw)
	unwrappedBytes, err := base64.RawURLEncoding.DecodeString(unwrapped.Value)
	if err != nil || string(unwrappedBytes) != "wrapped-key-material" {
		t.Fatalf("unwrap mismatch: %q err=%v", unwrappedBytes, err)
	}
}
