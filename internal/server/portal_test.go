package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPortalRouteServesHTMLAndKeepsAPIJSON404(t *testing.T) {
	e := newEnv(t)
	res, err := http.Get(e.ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("portal=%d ct=%q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if res.Header.Get("Content-Security-Policy") == "" || res.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing security headers: csp=%q xfo=%q", res.Header.Get("Content-Security-Policy"), res.Header.Get("X-Frame-Options"))
	}
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/v1/unknown", nil)
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != 404 || !strings.Contains(res2.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("api unknown=%d ct=%q", res2.StatusCode, res2.Header.Get("Content-Type"))
	}
	_ = httptest.NewRecorder
}
