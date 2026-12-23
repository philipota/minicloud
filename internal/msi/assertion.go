package msi

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

const ClientAssertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"

type assertionHeader struct {
	Alg string   `json:"alg"`
	Typ string   `json:"typ"`
	X5c []string `json:"x5c"`
}

// BuildAssertion produces an ES256 client-assertion JWT signed by the managed
// identity certificate. The x5c header carries the public certificate chain so
// the token endpoint can verify the signature and certificate fingerprint.
func BuildAssertion(clientID, audience string, fullChainPEM, keyPEM []byte, now time.Time, ttl time.Duration) (string, error) {
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(audience) == "" {
		return "", errors.New("client_id et audience requis pour l'assertion")
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if ttl > 10*time.Minute {
		return "", errors.New("durée de vie d'assertion trop longue")
	}
	certs, err := parseCertificatesPEM(fullChainPEM)
	if err != nil || len(certs) == 0 {
		if err == nil {
			err = errors.New("chaîne de certificat vide")
		}
		return "", err
	}
	key, err := parseECKeyPEM(keyPEM)
	if err != nil {
		return "", err
	}
	pub, ok := certs[0].PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve.Params().BitSize != 256 {
		return "", errors.New("certificat d'identité ECDSA P-256 requis")
	}
	if !pub.Equal(&key.PublicKey) {
		return "", errors.New("clé privée incompatible avec le certificat d'identité")
	}
	x5c := make([]string, 0, len(certs))
	for _, cert := range certs {
		x5c = append(x5c, base64.StdEncoding.EncodeToString(cert.Raw))
	}
	now = now.UTC().Truncate(time.Second)
	jtiRaw := make([]byte, 16)
	if _, err := rand.Read(jtiRaw); err != nil {
		return "", err
	}
	headerRaw, _ := json.Marshal(assertionHeader{Alg: "ES256", Typ: "JWT", X5c: x5c})
	claims := map[string]any{
		"iss": clientID, "sub": clientID, "aud": audience,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(ttl).Unix(),
		"jti": base64.RawURLEncoding.EncodeToString(jtiRaw),
	}
	payloadRaw, _ := json.Marshal(claims)
	enc := base64.RawURLEncoding.EncodeToString
	signingInput := enc(headerRaw) + "." + enc(payloadRaw)
	sum := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signingInput + "." + enc(sig), nil
}

// VerifiedAssertion is the result of validating a managed identity assertion.
type VerifiedAssertion struct {
	Certificate *x509.Certificate
	Claims      map[string]any
}

// VerifyAssertion validates the ES256 signature, certificate chain against the
// internal trust bundle, audience/issuer/time claims, and returns the leaf
// certificate so the caller can compare its fingerprint with the stored
// identity binding.
func VerifyAssertion(token string, trustBundlePEM []byte, expectedClientID, expectedAudience string, now time.Time) (VerifiedAssertion, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return VerifiedAssertion{}, errors.New("assertion JWT invalide")
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return VerifiedAssertion{}, errors.New("en-tête d'assertion invalide")
	}
	var header assertionHeader
	if err := json.Unmarshal(headerRaw, &header); err != nil || header.Alg != "ES256" {
		return VerifiedAssertion{}, errors.New("algorithme d'assertion non supporté")
	}
	if len(header.X5c) == 0 || len(header.X5c) > 5 {
		return VerifiedAssertion{}, errors.New("chaîne x5c absente ou invalide")
	}
	certs := make([]*x509.Certificate, 0, len(header.X5c))
	for _, raw := range header.X5c {
		der, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return VerifiedAssertion{}, errors.New("certificat x5c invalide")
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return VerifiedAssertion{}, errors.New("certificat x5c invalide")
		}
		certs = append(certs, cert)
	}
	leaf := certs[0]
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(trustBundlePEM) {
		return VerifiedAssertion{}, errors.New("bundle de confiance invalide")
	}
	inter := x509.NewCertPool()
	for _, cert := range certs[1:] {
		inter.AddCert(cert)
	}
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: inter, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err != nil {
		return VerifiedAssertion{}, fmt.Errorf("chaîne d'assertion non valide: %w", err)
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve.Params().BitSize != 256 {
		return VerifiedAssertion{}, errors.New("clé d'assertion ECDSA P-256 requise")
	}
	payloadRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return VerifiedAssertion{}, errors.New("charge d'assertion invalide")
	}
	var claims map[string]any
	if err := json.Unmarshal(payloadRaw, &claims); err != nil {
		return VerifiedAssertion{}, errors.New("charge d'assertion invalide")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return VerifiedAssertion{}, errors.New("signature d'assertion invalide")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pub, sum[:], r, s) {
		return VerifiedAssertion{}, errors.New("signature d'assertion invalide")
	}
	iss, _ := claims["iss"].(string)
	aud, _ := claims["aud"].(string)
	if expectedClientID != "" && iss != expectedClientID {
		return VerifiedAssertion{}, errors.New("émetteur d'assertion invalide")
	}
	if expectedAudience != "" && aud != expectedAudience {
		return VerifiedAssertion{}, errors.New("audience d'assertion invalide")
	}
	exp, okExp := claimInt64(claims["exp"])
	iat, okIat := claimInt64(claims["iat"])
	nbf, okNbf := claimInt64(claims["nbf"])
	if !okExp || !okIat || !okNbf {
		return VerifiedAssertion{}, errors.New("dates d'assertion manquantes")
	}
	unix := now.Unix()
	if unix >= exp {
		return VerifiedAssertion{}, errors.New("assertion expirée")
	}
	if unix < nbf-30 || unix < iat-30 {
		return VerifiedAssertion{}, errors.New("assertion pas encore valide")
	}
	if exp-iat > int64((10*time.Minute).Seconds()) || exp-iat <= 0 {
		return VerifiedAssertion{}, errors.New("durée d'assertion invalide")
	}
	if jti, _ := claims["jti"].(string); strings.TrimSpace(jti) == "" {
		return VerifiedAssertion{}, errors.New("jti d'assertion manquant")
	}
	return VerifiedAssertion{Certificate: leaf, Claims: claims}, nil
}

func parseCertificatesPEM(raw []byte) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	rest := raw
	for {
		block, remaining := pem.Decode(rest)
		if block == nil {
			break
		}
		rest = remaining
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		out = append(out, cert)
	}
	if len(out) == 0 {
		return nil, errors.New("aucun certificat PEM")
	}
	return out, nil
}

func parseECKeyPEM(raw []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("clé privée PEM invalide")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		ec, ok := key.(*ecdsa.PrivateKey)
		if !ok {
			return nil, errors.New("clé ECDSA requise")
		}
		return ec, nil
	}
	if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, errors.New("clé ECDSA illisible")
}

func claimInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case int64:
		return n, true
	case int:
		return int64(n), true
	}
	return 0, false
}
