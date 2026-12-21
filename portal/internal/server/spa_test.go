package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSPAServingAuthGuardCSPAndStaticAssets(t *testing.T) {
	p := newTestPortal(t, []string{"admins"}, "alice")
	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	for _, path := range []string{"/", "/services", "/services/git", "/architecture", "/account", "/identity"} {
		res := mustDo(t, anon, "GET", p.ts.URL+path, nil, nil)
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/auth/login" {
			t.Fatalf("unauth %s = %d loc=%s", path, res.StatusCode, res.Header.Get("Location"))
		}
		_ = res.Body.Close()
	}

	res := mustDo(t, anon, "GET", p.ts.URL+"/favicon.svg", nil, nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("favicon status=%d ct=%s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	_ = res.Body.Close()

	res = mustDo(t, anon, "GET", p.ts.URL+"/error.css", nil, nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("error.css status=%d ct=%s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	_ = res.Body.Close()

	c := p.client(t)
	p.login(t, c)
	res = mustDo(t, c, "GET", p.ts.URL+"/", nil, nil)
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `id="app"`) || !strings.Contains(body, `/_app/`) {
		t.Fatalf("spa shell status=%d body=%s", res.StatusCode, body[:min(len(body), 500)])
	}
	csp := res.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "'sha256-") {
		t.Fatalf("CSP should allow self and inline script hash: %q", csp)
	}
	if strings.Contains(csp, "'unsafe-inline'") || strings.Contains(csp, "'unsafe-eval'") {
		t.Fatalf("main CSP must stay strict: %q", csp)
	}
	if res.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("X-Frame-Options = %q", res.Header.Get("X-Frame-Options"))
	}
	if !strings.Contains(res.Header.Get("Cache-Control"), "no-store") {
		t.Fatalf("index cache-control = %q", res.Header.Get("Cache-Control"))
	}
	_ = res.Body.Close()

	for _, path := range []string{"/services", "/services/git", "/architecture", "/account", "/identity"} {
		res = mustDo(t, c, "GET", p.ts.URL+path, nil, nil)
		body = readAll(t, res)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `id="app"`) {
			t.Fatalf("auth %s = %d", path, res.StatusCode)
		}
		_ = res.Body.Close()
	}

	res = mustDo(t, c, "GET", p.ts.URL+"/static/favicon.svg", nil, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("legacy static alias = %d", res.StatusCode)
	}
	_ = res.Body.Close()

	res = mustDo(t, c, "GET", p.ts.URL+"/inconnu", nil, nil)
	body = readAll(t, res)
	if res.StatusCode != http.StatusNotFound || !strings.Contains(body, `id="app"`) {
		t.Fatalf("unknown SPA route = %d", res.StatusCode)
	}
	_ = res.Body.Close()

	res = mustDo(t, c, "GET", p.ts.URL+"/api/v1/inconnu", nil, nil)
	apiBody := readAll(t, res)
	if res.StatusCode != http.StatusNotFound || !strings.Contains(apiBody, `"code":"not_found"`) {
		t.Fatalf("unknown API = %d body=%s", res.StatusCode, apiBody)
	}
	_ = res.Body.Close()

	// OIDC/auth error pages remain server-rendered with the exact HTTP status.
	res = mustDo(t, anon, "GET", p.ts.URL+"/auth/callback?state=forged&code=x", nil, nil)
	errBody := readAll(t, res)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(errBody, "Réponse OIDC invalide") || !strings.Contains(errBody, "/error.css") {
		t.Fatalf("OIDC error page = %d body=%s", res.StatusCode, errBody[:min(len(errBody), 400)])
	}
	_ = res.Body.Close()
}

func TestAPIArchitectureAndPasskeysMetadata(t *testing.T) {
	p := newTestPortal(t, []string{"admins"}, "alice")
	admin, _ := p.adminSession(t)

	res := mustDo(t, admin, "GET", p.ts.URL+"/api/v1/me", nil, nil)
	meBody := readAll(t, res)
	var me struct {
		User        User   `json:"user"`
		CSRFToken   string `json:"csrf_token"`
		PasskeysURL string `json:"passkeys_url"`
	}
	if err := json.Unmarshal([]byte(meBody), &me); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("me = %d body=%s", res.StatusCode, meBody)
	}
	wantPasskeys := p.oidc.server.URL + "/settings/two-factor-authentication"
	if me.PasskeysURL != wantPasskeys {
		t.Fatalf("passkeys_url = %q, want %q", me.PasskeysURL, wantPasskeys)
	}
	_ = res.Body.Close()

	res = mustDo(t, admin, "GET", p.ts.URL+"/api/v1/architecture", nil, nil)
	archBody := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("architecture API = %d body=%s", res.StatusCode, archBody)
	}
	var arch struct {
		Width  int `json:"width"`
		Height int `json:"height"`
		Layers []struct {
			ID string `json:"id"`
		} `json:"layers"`
		Nodes []struct {
			ID            string `json:"id"`
			ServiceID     string `json:"service_id"`
			ServiceExists bool   `json:"service_exists"`
			UnitLabel     string `json:"unit_label"`
			HealthLabel   string `json:"health_label"`
		} `json:"nodes"`
		Edges []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"edges"`
	}
	if err := json.Unmarshal([]byte(archBody), &arch); err != nil {
		t.Fatalf("architecture JSON: %v body=%s", err, archBody)
	}
	if arch.Width == 0 || arch.Height == 0 || len(arch.Layers) < 5 || len(arch.Nodes) < 10 || len(arch.Edges) < 10 {
		t.Fatalf("architecture data incomplete: %+v", arch)
	}
	var gitFound bool
	for _, n := range arch.Nodes {
		if n.ID == "git" {
			gitFound = true
			if !n.ServiceExists || n.ServiceID != "git" || n.UnitLabel != "Actif" || n.HealthLabel != "Hors ligne" {
				t.Fatalf("git node decoration = %+v", n)
			}
		}
	}
	if !gitFound {
		t.Fatal("architecture API missing git node")
	}
	var edgeFound bool
	for _, e := range arch.Edges {
		if e.From == "portal" && e.To == "portal_agent" {
			edgeFound = true
		}
	}
	if !edgeFound {
		t.Fatal("architecture API missing portal -> portal_agent edge")
	}
	_ = res.Body.Close()

	res = mustDo(t, admin, "GET", p.ts.URL+"/api/v1/services/git", nil, nil)
	detailBody := readAll(t, res)
	var detail struct {
		ID        string `json:"id"`
		Protected *bool  `json:"protected"`
	}
	if err := json.Unmarshal([]byte(detailBody), &detail); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("service detail = %d body=%s", res.StatusCode, detailBody)
	}
	if detail.ID != "git" || detail.Protected == nil || *detail.Protected {
		t.Fatalf("service detail protected metadata = %+v", detail)
	}
	_ = res.Body.Close()

	// The legacy SSR form action remains compatible for CSRF/forced actions.
	form := url.Values{"csrf": {"invalid"}, "action": {"stop"}}
	res = mustDo(t, admin, "POST", p.ts.URL+"/services/git/action", strings.NewReader(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("invalid form CSRF = %d", res.StatusCode)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
}
