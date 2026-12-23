package server

import (
	"strings"
	"testing"
)

func TestPKIStatusExposesCertificateMetadataWithoutPrivateKeys(t *testing.T) {
	e := newEnv(t)
	st, body, _ := e.do("GET", "/api/v1/pki/status", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("pki status=%d %v", st, body)
	}
	raw := mustJSON(body)
	if !strings.Contains(raw, "root") || !strings.Contains(raw, "intermediate") || !strings.Contains(raw, "notAfter") || !strings.Contains(raw, "leaves") {
		t.Fatalf("incomplete pki status: %s", raw)
	}
	if strings.Contains(strings.ToUpper(raw), "PRIVATE KEY") || strings.Contains(raw, "rootKey") {
		t.Fatalf("pki status leaked private key material: %s", raw)
	}
	if st, _, _ := e.do("GET", "/api/v1/pki/status", "", nil, nil); st != 401 {
		t.Fatalf("unauthenticated pki status=%d", st)
	}
}

func TestAPIHealthAggregatesComponentsWithoutSecrets(t *testing.T) {
	e := newEnv(t)
	st, body, _ := e.do("GET", "/api/v1/health", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("health=%d %v", st, body)
	}
	raw := mustJSON(body)
	for _, key := range []string{"status", "components", "pki", "store", "sharedServices"} {
		if !strings.Contains(raw, key) {
			t.Fatalf("health missing %q: %s", key, raw)
		}
	}
	if strings.Contains(strings.ToUpper(raw), "PRIVATE KEY") || strings.Contains(strings.ToLower(raw), "password") {
		t.Fatalf("health leaked secret: %s", raw)
	}
	if st, _, _ := e.do("GET", "/api/v1/health", "", nil, nil); st != 401 {
		t.Fatalf("unauthenticated health=%d", st)
	}
}
