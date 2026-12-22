package auth

import (
	"strings"
	"testing"
	"time"
)

func TestTOTPRFC6238AndAntiReplayStep(t *testing.T) {
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	code, step, err := TOTPCodeAt(secret, time.Unix(59, 0).UTC(), 6, 30, 1)
	if err != nil {
		t.Fatal(err)
	}
	if code != "287082" || step != 1 {
		t.Fatalf("code=%q step=%d", code, step)
	}
	if !strings.Contains(TOTPURI("MiniCloud", "alice@example.test", secret), "otpauth://totp/") {
		t.Fatal("bad totp uri")
	}
	next, err := GenerateTOTPSecret()
	if err != nil || len(next) < 16 {
		t.Fatalf("secret=%q err=%v", next, err)
	}
}

func TestRecoveryCodesAreOneUseHashes(t *testing.T) {
	codes, err := GenerateRecoveryCodes(3)
	if err != nil || len(codes) != 3 {
		t.Fatalf("codes=%v err=%v", codes, err)
	}
	hashes := make([]string, 0, len(codes))
	for _, c := range codes {
		h := HashRecoveryCode(c)
		if strings.Contains(h, c) || h == "" {
			t.Fatalf("bad hash for %q: %q", c, h)
		}
		hashes = append(hashes, h)
	}
	remaining, ok := ConsumeRecoveryHash(hashes, codes[0])
	if !ok || len(remaining) != 2 {
		t.Fatalf("remaining=%v ok=%v", remaining, ok)
	}
	if _, ok := ConsumeRecoveryHash(remaining, codes[0]); ok {
		t.Fatal("recovery code reused")
	}
}
