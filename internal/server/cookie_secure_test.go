package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func cookieValue(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("cookie %q not set", name)
	return nil
}

func TestSetWebCookieSecureOnHTTPSPublicURL(t *testing.T) {
	srv := &Server{cfg: Config{PublicURL: "https://minicloud.example"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "https://minicloud.example/auth/login", nil)
	srv.setWebCookie(rec, req, "minicloud_session", "session-value", "/", 3600, http.SameSiteLaxMode)
	c := cookieValue(t, rec, "minicloud_session")
	if !c.Secure {
		t.Fatal("expected Secure cookie for an HTTPS public URL")
	}
	if !c.HttpOnly {
		t.Fatal("expected HttpOnly session cookie")
	}
}

func TestSetWebCookieSecureViaForwardedProto(t *testing.T) {
	srv := &Server{cfg: Config{}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://minicloud.example/auth/login", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	srv.setWebCookie(rec, req, "minicloud_session", "session-value", "/", 3600, http.SameSiteStrictMode)
	if c := cookieValue(t, rec, "minicloud_session"); !c.Secure {
		t.Fatal("expected Secure cookie when X-Forwarded-Proto is https")
	}
}

func TestSetWebCookieNotSecureOnPlainHTTP(t *testing.T) {
	srv := &Server{cfg: Config{PublicURL: "http://localhost:8080"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://localhost:8080/auth/login", nil)
	srv.setWebCookie(rec, req, "minicloud_session", "session-value", "/", 3600, http.SameSiteLaxMode)
	if c := cookieValue(t, rec, "minicloud_session"); c.Secure {
		t.Fatal("expected non-Secure cookie for a plain HTTP localhost deployment")
	}
}
