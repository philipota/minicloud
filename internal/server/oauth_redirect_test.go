package server

import (
	"net/http/httptest"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestOAuthNativeAppCustomSchemeRedirects(t *testing.T) {
	const native = "gotify://oidc/callback"
	if !validateRedirectURI(native) {
		t.Fatalf("validateRedirectURI rejected native app redirect %q", native)
	}
	if !validRegisteredRedirect(native) {
		t.Fatalf("validRegisteredRedirect rejected native app redirect %q", native)
	}
	client := domain.OAuthClient{RedirectURIs: []string{
		"https://gotify.ar-philipot.fr/auth/oidc/callback",
		native,
	}}
	req := httptest.NewRequest("GET", "https://minicloud.ar-philipot.fr/identity/acme/v1/authorize", nil)
	srv := &Server{}
	if !srv.clientAllowsRedirect(client, req, native) {
		t.Fatalf("clientAllowsRedirect rejected registered native redirect %q", native)
	}
	if srv.clientAllowsRedirect(client, req, "gotify://oidc/other") {
		t.Fatal("clientAllowsRedirect accepted unregistered native redirect")
	}
	for _, bad := range []string{
		"javascript:alert(1)", "data:text/html,x", "file:///etc/passwd", "vbscript:msgbox",
		"gotify://oidc/callback#fragment", "gotify://user@oidc/callback", "gotify://",
	} {
		if validateRedirectURI(bad) {
			t.Fatalf("validateRedirectURI accepted dangerous redirect %q", bad)
		}
		if validRegisteredRedirect(bad) {
			t.Fatalf("validRegisteredRedirect accepted dangerous redirect %q", bad)
		}
	}
}
