package auth

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"time"
)

// ParseClientCertificate parses a PEM encoded client certificate and returns
// the certificate and its normalized PEM form.
func ParseClientCertificate(raw string) (*x509.Certificate, string, error) {
	trimmed := strings.TrimSpace(raw)
	block, _ := pem.Decode([]byte(trimmed))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, "", errors.New("certificat client PEM invalide")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, "", errors.New("certificat client invalide")
	}
	if cert.IsCA {
		return nil, "", errors.New("certificat client ne peut pas être une CA")
	}
	if time.Now().UTC().After(cert.NotAfter) {
		return nil, "", errors.New("certificat client expiré")
	}
	normalized := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
	return cert, normalized, nil
}

// VerifyClientAssertion verifies a private_key_jwt client assertion signed by
// the application certificate (ES256, RS256, PS256 or EdDSA), including its
// issuer/subject/audience/jti and short lifetime.
func VerifyClientAssertion(token string, cert *x509.Certificate, clientID, expectedAudience string, now time.Time) (map[string]any, error) {
	if cert == nil {
		return nil, errors.New("certificat client absent")
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return nil, errors.New("assertion client invalide")
	}
	enc := base64.RawURLEncoding
	headerRaw, err := enc.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("en-tête d'assertion invalide")
	}
	var header struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerRaw, &header); err != nil {
		return nil, errors.New("en-tête d'assertion invalide")
	}
	payloadRaw, err := enc.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("charge d'assertion invalide")
	}
	var claims map[string]any
	if err := json.Unmarshal(payloadRaw, &claims); err != nil {
		return nil, errors.New("charge d'assertion invalide")
	}
	sig, err := enc.DecodeString(parts[2])
	if err != nil || len(sig) == 0 {
		return nil, errors.New("signature d'assertion invalide")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	switch header.Alg {
	case "ES256":
		pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
		if !ok || pub.Curve.Params().BitSize != 256 {
			return nil, errors.New("certificat ECDSA P-256 requis pour ES256")
		}
		if len(sig) != 64 {
			return nil, errors.New("signature ES256 invalide")
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		if !ecdsa.Verify(pub, sum[:], r, s) {
			return nil, errors.New("signature d'assertion invalide")
		}
	case "RS256":
		pub, ok := cert.PublicKey.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("certificat RSA requis pour RS256")
		}
		if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
			return nil, errors.New("signature d'assertion invalide")
		}
	case "PS256":
		pub, ok := cert.PublicKey.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("certificat RSA requis pour PS256")
		}
		if err := rsa.VerifyPSS(pub, crypto.SHA256, sum[:], sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash}); err != nil {
			return nil, errors.New("signature d'assertion invalide")
		}
	case "EdDSA":
		pub, ok := cert.PublicKey.(ed25519.PublicKey)
		if !ok || !ed25519.Verify(pub, []byte(parts[0]+"."+parts[1]), sig) {
			return nil, errors.New("signature d'assertion invalide")
		}
	default:
		return nil, errors.New("algorithme d'assertion non supporté")
	}
	iss, _ := claims["iss"].(string)
	sub, _ := claims["sub"].(string)
	if iss != clientID || (sub != "" && sub != clientID) {
		return nil, errors.New("émetteur d'assertion invalide")
	}
	if !audienceMatches(claims["aud"], expectedAudience) {
		return nil, errors.New("audience d'assertion invalide")
	}
	exp, okExp := claimInt64(claims["exp"])
	iat, okIat := claimInt64(claims["iat"])
	nbf, okNbf := claimInt64(claims["nbf"])
	if !okExp || !okIat || !okNbf {
		return nil, errors.New("dates d'assertion manquantes")
	}
	if now.IsZero() {
		now = time.Now()
	}
	unix := now.UTC().Unix()
	if unix >= exp {
		return nil, errors.New("assertion expirée")
	}
	if unix < nbf-30 || unix < iat-30 {
		return nil, errors.New("assertion pas encore valide")
	}
	if exp-iat > int64((10*time.Minute).Seconds()) || exp-iat <= 0 {
		return nil, errors.New("durée d'assertion invalide")
	}
	if jti, _ := claims["jti"].(string); strings.TrimSpace(jti) == "" {
		return nil, errors.New("jti d'assertion manquant")
	}
	return claims, nil
}

func audienceMatches(aud any, expected string) bool {
	if expected == "" {
		return true
	}
	switch v := aud.(type) {
	case string:
		return v == expected
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == expected {
				return true
			}
		}
	}
	return false
}
