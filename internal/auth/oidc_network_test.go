package auth

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestValidateExternalIssuerURLRejectsUnsafeTargets(t *testing.T) {
	t.Setenv("MINICLOUD_OIDC_ALLOW_LOOPBACK", "")
	for _, raw := range []string{
		"http://issuer.example.test",
		"http://127.0.0.1:1234",
		"https://127.0.0.1:1234",
		"https://169.254.169.254/latest",
		"https://10.0.0.1",
		"https://172.16.0.1",
		"https://192.168.1.1",
		"https://[::1]:8443",
		"https://user@issuer.example.test",
	} {
		if err := ValidateExternalIssuerURL(raw); err == nil {
			t.Fatalf("unsafe issuer accepted: %s", raw)
		}
	}
	if err := ValidateExternalIssuerURL("https://issuer.example.test"); err != nil {
		t.Fatalf("public issuer rejected: %v", err)
	}
	t.Setenv("MINICLOUD_OIDC_ALLOW_LOOPBACK", "1")
	if loopbackOIDCAllowed(false) {
		t.Fatal("loopback opt-in honored outside a test binary")
	}
	if err := ValidateExternalIssuerURL("http://127.0.0.1:1234"); err != nil {
		t.Fatalf("explicit loopback test issuer rejected: %v", err)
	}
}

func TestOIDCHTTPClientBlocksPrivateAndLoopbackByDefault(t *testing.T) {
	t.Setenv("MINICLOUD_OIDC_ALLOW_LOOPBACK", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	client, err := newOIDCHTTPClient("")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	if _, err := client.Do(req); err == nil {
		t.Fatal("loopback OIDC fetch allowed without explicit opt-in")
	}

	conn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := safeOIDCDialContext(context.Background(), "tcp", conn.Addr().String()); err == nil {
		t.Fatal("safe dialer allowed loopback without explicit opt-in")
	}
}
