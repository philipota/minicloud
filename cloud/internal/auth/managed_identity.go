package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
)

func NewManagedIdentityKey() (raw, hash string, err error) {
	raw, err = randomB64(32)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(raw))
	return raw, hex.EncodeToString(sum[:]), nil
}

func VerifyManagedIdentityKey(hash, raw string) bool {
	if hash == "" || raw == "" {
		return false
	}
	sum := sha256.Sum256([]byte(raw))
	return subtle.ConstantTimeCompare([]byte(hash), []byte(hex.EncodeToString(sum[:]))) == 1
}
