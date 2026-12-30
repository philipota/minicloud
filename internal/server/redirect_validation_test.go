package server

import (
	"net/http/httptest"
	"testing"
)

func TestSafeRedirectTargetRejectsExternalTargets(t *testing.T) {
	srv := &Server{cfg: Config{PublicURL: "https://minicloud.example"}}
	req := httptest.NewRequest("GET", "https://minicloud.example/auth/callback", nil)
	for _, bad := range []string{
		"https://evil.example/phish",
		"http://evil.example/phish",
		"//evil.example/phish",
		"https://minicloud.example.evil.example/phish",
		"/\\evil.example",
		"javascript:alert(1)",
		"data:text/html,x",
		"",
		"   ",
	} {
		if target, ok := srv.safeRedirectTarget(req, bad); ok {
			t.Fatalf("safeRedirectTarget accepted external target %q -> %q", bad, target)
		}
	}
}

func TestSafeRedirectTargetAcceptsInternalAndConfiguredURLs(t *testing.T) {
	srv := &Server{cfg: Config{PublicURL: "https://minicloud.example"}}
	req := httptest.NewRequest("GET", "https://minicloud.example/auth/callback", nil)
	for _, good := range []string{
		"/",
		"/dashboard",
		"/auth/callback?code=abc&state=xyz",
		"https://minicloud.example/dashboard",
	} {
		if target, ok := srv.safeRedirectTarget(req, good); !ok || target != good {
			t.Fatalf("safeRedirectTarget rejected allowed target %q (got %q, %v)", good, target, ok)
		}
	}
}

