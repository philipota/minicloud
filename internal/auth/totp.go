package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32NoPad.EncodeToString(buf), nil
}

func hotp(secret string, counter uint64, digits int) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(secret))
	key, err := base32NoPad.DecodeString(normalized)
	if err != nil {
		return "", err
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 | uint32(sum[offset+1])<<16 | uint32(sum[offset+2])<<8 | uint32(sum[offset+3])
	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, value%mod), nil
}

func TOTPCodeAt(secret string, at time.Time, digits, period, skew int) (string, int64, error) {
	if period <= 0 {
		period = 30
	}
	if digits <= 0 {
		digits = 6
	}
	counter := uint64(at.Unix() / int64(period))
	code, err := hotp(secret, counter, digits)
	return code, int64(counter), err
}

// VerifyTOTP returns the matched time-step. If minStep > 0, steps at or below
// the last consumed step are rejected to prevent replay.
func VerifyTOTP(secret, code string, at time.Time, period, skew int, minStep int64) (int64, bool) {
	code = strings.TrimSpace(code)
	if code == "" {
		return 0, false
	}
	if period <= 0 {
		period = 30
	}
	if skew < 0 {
		skew = 0
	}
	nowStep := at.Unix() / int64(period)
	for delta := int64(-skew); delta <= int64(skew); delta++ {
		step := nowStep + delta
		if step <= 0 {
			continue
		}
		candidate, err := hotp(secret, uint64(step), 6)
		if err == nil && subtle.ConstantTimeCompare([]byte(candidate), []byte(code)) == 1 {
			if minStep > 0 && step <= minStep {
				return 0, false
			}
			return step, true
		}
	}
	return 0, false
}

func TOTPURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", strings.ToUpper(strings.TrimSpace(secret)))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

func GenerateRecoveryCodes(count int) ([]string, error) {
	if count <= 0 {
		count = 10
	}
	codes := make([]string, 0, count)
	seen := map[string]bool{}
	for len(codes) < count {
		buf := make([]byte, 10)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		raw := base32NoPad.EncodeToString(buf)
		code := raw[:4] + "-" + raw[4:8] + "-" + raw[8:12] + "-" + raw[12:16]
		if seen[code] {
			continue
		}
		seen[code] = true
		codes = append(codes, code)
	}
	return codes, nil
}

func normalizeRecoveryCode(code string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
}

func HashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte(normalizeRecoveryCode(code)))
	return hex.EncodeToString(sum[:])
}

func ConsumeRecoveryHash(hashes []string, code string) ([]string, bool) {
	target := []byte(HashRecoveryCode(code))
	matched := -1
	for i, hash := range hashes {
		if subtle.ConstantTimeCompare([]byte(hash), target) == 1 {
			matched = i
		}
	}
	if matched < 0 {
		return hashes, false
	}
	out := make([]string, 0, len(hashes)-1)
	out = append(out, hashes[:matched]...)
	out = append(out, hashes[matched+1:]...)
	return out, true
}
