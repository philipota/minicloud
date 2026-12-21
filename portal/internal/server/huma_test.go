package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestHumaGeneratesOpenAPIAndServesSwaggerUI(t *testing.T) {
	p := newTestPortal(t, []string{"admins"}, "alice")
	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	res := mustDo(t, anon, "GET", p.ts.URL+"/api/v1/openapi.json", nil, nil)
	specBody := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("openapi.json = %d body=%s", res.StatusCode, specBody[:min(len(specBody), 500)])
	}
	if !strings.Contains(res.Header.Get("Content-Type"), "openapi+json") {
		t.Fatalf("openapi.json content-type = %q", res.Header.Get("Content-Type"))
	}
	for _, needle := range []string{
		`"openapi":"3.1.0"`,
		`"title":"ARP Cloud Portal API"`,
		`"/api/v1/me"`,
		`"/api/v1/services"`,
		`"/api/v1/services/{id}"`,
		`"/api/v1/status"`,
		`"/api/v1/system"`,
		`"/api/v1/units"`,
		`"/api/v1/units/{unit}/action"`,
		`"/api/v1/units/{unit}/logs"`,
		`"/api/v1/architecture"`,
		`"/api/v1/identity"`,
		`"/api/v1/directory/users"`,
		`"/api/v1/directory/groups"`,
		`"cookieAuth"`,
		`"X-CSRF-Token"`,
		`"operationId":"unitAction"`,
		`"operationId":"getIdentity"`,
		`"operationId":"listDirectoryUsers"`,
		`"operationId":"listDirectoryGroups"`,
	} {
		if !strings.Contains(specBody, needle) {
			t.Fatalf("openapi.json missing %q", needle)
		}
	}
	_ = res.Body.Close()

	res = mustDo(t, anon, "GET", p.ts.URL+"/api/v1/openapi.yaml", nil, nil)
	yamlBody := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "openapi+yaml") {
		t.Fatalf("openapi.yaml = %d ct=%q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	for _, needle := range []string{"openapi: 3.1.0", "/api/v1/me:", "/api/v1/units/{unit}/action:"} {
		if !strings.Contains(yamlBody, needle) {
			t.Fatalf("openapi.yaml missing %q", needle)
		}
	}
	_ = res.Body.Close()

	for _, asset := range []string{"/swagger-ui/swagger-ui-bundle.js", "/swagger-ui/swagger-ui.css", "/swagger-ui/LICENSE"} {
		res = mustDo(t, anon, "GET", p.ts.URL+asset, nil, nil)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("swagger asset %s = %d", asset, res.StatusCode)
		}
		_ = res.Body.Close()
	}

	res = mustDo(t, anon, "GET", p.ts.URL+"/api/docs", nil, nil)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/auth/login" {
		t.Fatalf("unauth /api/docs = %d loc=%s", res.StatusCode, res.Header.Get("Location"))
	}
	_ = res.Body.Close()

	c := p.client(t)
	p.login(t, c)
	res = mustDo(t, c, "GET", p.ts.URL+"/api/docs", nil, nil)
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `id="app"`) {
		t.Fatalf("auth /api/docs = %d body=%s", res.StatusCode, body[:min(len(body), 400)])
	}
	_ = res.Body.Close()
}

func TestHumaValidationUsesPortalErrorEnvelope(t *testing.T) {
	p := newTestPortal(t, []string{"admins"}, "alice")
	admin, csrf := p.adminSession(t)

	res := mustDo(t, admin, "POST", p.ts.URL+"/api/v1/units/forgejo.service/action",
		strings.NewReader(`{"action":"eviltest"}`),
		map[string]string{"Content-Type": "application/json", "X-CSRF-Token": csrf})
	body := readAll(t, res)
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid action = %d body=%s", res.StatusCode, body)
	}
	if !strings.Contains(res.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("validation error content-type = %q", res.Header.Get("Content-Type"))
	}
	if !strings.Contains(body, `"error"`) || !strings.Contains(body, `"code":"validation_error"`) {
		t.Fatalf("validation error envelope = %s", body)
	}
	_ = res.Body.Close()

	res = mustDo(t, admin, "POST", p.ts.URL+"/api/v1/units/forgejo.service/action",
		strings.NewReader(`{"action":"restart"}`),
		map[string]string{"Content-Type": "text/plain", "X-CSRF-Token": csrf})
	body = readAll(t, res)
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("unsupported content-type = %d body=%s", res.StatusCode, body)
	}
	if !strings.Contains(body, `"error"`) || !strings.Contains(body, `"code":"unsupported_media_type"`) {
		t.Fatalf("unsupported content-type envelope = %s", body)
	}
	_ = res.Body.Close()
}
