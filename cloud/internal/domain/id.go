package domain

import (
	"crypto/rand"
	"errors"
	"regexp"
	"strings"
	"time"
)

type ScopeType string

const (
	ScopeTenant        ScopeType = "tenant"
	ScopeProject       ScopeType = "project"
	ScopeResourceGroup ScopeType = "resource_group"
	ScopeResource      ScopeType = "resource"
)

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)

func ValidName(s string) bool {
	return nameRE.MatchString(s) && !strings.HasSuffix(s, "-")
}

func ValidateScope(scopeType ScopeType, uid string) error {
	if strings.TrimSpace(uid) == "" {
		return errors.New("scope uid required")
	}
	switch scopeType {
	case ScopeTenant, ScopeProject, ScopeResourceGroup, ScopeResource:
		return nil
	default:
		return errors.New("unknown scope type")
	}
}

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func NewUID(prefix string) (string, error) {
	raw := make([]byte, 16)
	now := uint64(time.Now().UnixMilli())
	raw[0] = byte(now >> 40)
	raw[1] = byte(now >> 32)
	raw[2] = byte(now >> 24)
	raw[3] = byte(now >> 16)
	raw[4] = byte(now >> 8)
	raw[5] = byte(now)
	if _, err := rand.Read(raw[6:]); err != nil {
		return "", err
	}
	out := make([]byte, 26)
	// Encode the 128-bit value as 26 Crockford base32 characters (bitstream,
	// two leading zero bits to fill 130 bits).
	bitPos := 0
	for i := 0; i < 26; i++ {
		var v byte
		for b := 0; b < 5; b++ {
			v <<= 1
			if bitPos < len(raw)*8 {
				byteIndex := bitPos / 8
				bitOffset := 7 - (bitPos % 8)
				v |= (raw[byteIndex] >> bitOffset) & 1
			}
			bitPos++
		}
		out[i] = crockford[v]
	}
	return prefix + "_" + string(out), nil
}

func CanonicalResourceID(tenant, project, group, provider, typ, name string) string {
	return strings.Join([]string{tenant, project, group, provider, typ, name}, "/")
}
