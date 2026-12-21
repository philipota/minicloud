package server

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/portal/internal/config"
)

type mockOIDC struct {
	server        *httptest.Server
	key           *rsa.PrivateKey
	clientID      string
	clientSecret  string
	mu            sync.Mutex
	codes         map[string]mockCode
	lastAuthorize url.Values
	groups        []string
	username      string
	name          string
	email         string
	nonce         string
	subject       string
}

type mockCode struct {
	nonce         string
	redirectURI   string
	codeChallenge string
}

func newMockOIDC(t *testing.T, groups []string, username, name, email string) *mockOIDC {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	m := &mockOIDC{
		key: key, clientID: "portal", clientSecret: "test-client-value",
		codes: map[string]mockCode{}, groups: groups, username: username, name: name, email: email, subject: "sub-" + username,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		issuer := m.server.URL
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                issuer,
			"authorization_endpoint":                issuer + "/authorize",
			"token_endpoint":                        issuer + "/token",
			"jwks_uri":                              issuer + "/jwks",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
			"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		e := big.NewInt(int64(m.key.PublicKey.E)).Bytes()
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "kid": "mock-key", "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(m.key.PublicKey.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(e),
		}}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		m.mu.Lock()
		m.lastAuthorize = q
		code := "code-" + time.Now().Format("150405.000000000")
		nonce := q.Get("nonce")
		if m.nonce != "" {
			nonce = m.nonce
		}
		m.codes[code] = mockCode{nonce: nonce, redirectURI: q.Get("redirect_uri"), codeChallenge: q.Get("code_challenge")}
		m.mu.Unlock()
		loc, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "bad redirect", http.StatusBadRequest)
			return
		}
		v := loc.Query()
		v.Set("code", code)
		v.Set("state", q.Get("state"))
		loc.RawQuery = v.Encode()
		http.Redirect(w, r, loc.String(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		code := r.FormValue("code")
		m.mu.Lock()
		entry, ok := m.codes[code]
		delete(m.codes, code)
		m.mu.Unlock()
		if !ok {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		if r.FormValue("redirect_uri") != entry.redirectURI {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		verifier := r.FormValue("code_verifier")
		sum := sha256.Sum256([]byte(verifier))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != entry.codeChallenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		idToken := m.signIDToken(entry.nonce)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "mock-access", "token_type": "Bearer", "expires_in": 300, "id_token": idToken,
		})
	})
	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockOIDC) signIDToken(nonce string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"mock-key","typ":"JWT"}`))
	now := time.Now().Unix()
	claims := map[string]any{
		"iss": m.server.URL, "sub": m.subject, "aud": m.clientID, "nonce": nonce,
		"exp": now + 300, "iat": now, "preferred_username": m.username,
		"name": m.name, "email": m.email, "groups": m.groups,
	}
	rawClaims, _ := json.Marshal(claims)
	payload := base64.RawURLEncoding.EncodeToString(rawClaims)
	unsigned := header + "." + payload
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, m.key, crypto.SHA256, digest[:])
	if err != nil {
		panic(err)
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)
}

type fakeAgent struct {
	server     *http.Server
	mu         sync.Mutex
	actions    []string
	units      []map[string]any
	logs       []string
	systemInfo map[string]any
	failFor    string
}

func newFakeAgent(t *testing.T) (*fakeAgent, string) {
	t.Helper()
	dir := t.TempDir()
	sock := filepath.Join(dir, "agent.sock")
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("agent-token-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &fakeAgent{
		units: []map[string]any{{"unit": "forgejo.service", "load_state": "loaded", "active_state": "active", "sub_state": "running", "unit_file_state": "enabled", "main_pid": 123}},
		logs:  []string{"ligne de log 1", "ligne de log 2"},
		systemInfo: map[string]any{
			"hostname": "n100-demo", "timestamp": "2026-12-20T21:00:00Z", "uptime_seconds": 3600.0,
			"cpu": map[string]any{"percent": 12.5, "count": 4, "load1": 0.42, "load5": 0.35, "load15": 0.28},
			"memory": map[string]any{
				"total_bytes": 16 << 30, "used_bytes": 6 << 30, "available_bytes": 10 << 30, "percent": 37.5,
				"swap_total_bytes": 4 << 30, "swap_used_bytes": 1 << 30, "swap_percent": 25.0,
			},
			"disks": []map[string]any{{
				"label": "Racine /", "path": "/", "mount": "/", "filesystem": "btrfs",
				"total_bytes": 500 << 30, "used_bytes": 200 << 30, "free_bytes": 300 << 30, "percent": 40.0,
			}},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/system", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer agent-token-value" {
			http.Error(w, `{"error":{"code":"unauthorized","message":"bad token"}}`, http.StatusUnauthorized)
			return
		}
		mux := a.systemInfo
		_ = json.NewEncoder(w).Encode(mux)
	})
	mux.HandleFunc("/v1/units", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer agent-token-value" {
			http.Error(w, `{"error":{"code":"unauthorized","message":"bad token"}}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"units": a.units})
	})
	mux.HandleFunc("/v1/units/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer agent-token-value" {
			http.Error(w, `{"error":{"code":"unauthorized","message":"bad token"}}`, http.StatusUnauthorized)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/v1/units/")
		parts := strings.Split(rest, "/")
		unit := parts[0]
		if len(parts) == 2 && parts[1] == "logs" && r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"unit": unit, "lines": a.logs})
			return
		}
		if len(parts) == 2 && parts[1] == "action" && r.Method == http.MethodPost {
			var body struct {
				Action string `json:"action"`
				Force  bool   `json:"force"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			a.mu.Lock()
			a.actions = append(a.actions, unit+":"+body.Action+":"+strconv.FormatBool(body.Force))
			fail := a.failFor == unit
			a.mu.Unlock()
			if fail {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "unit_protected", "message": "unité protégée"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"unit": unit, "action": body.Action, "force": body.Force, "result": "done", "ok": true})
			return
		}
		http.NotFound(w, r)
	})
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	a.server = &http.Server{Handler: mux}
	go func() { _ = a.server.Serve(ln) }()
	t.Cleanup(func() { _ = a.server.Close(); _ = ln.Close() })
	return a, sock
}

type testPortal struct {
	srv    *Server
	ts     *httptest.Server
	oidc   *mockOIDC
	agent  *fakeAgent
	tmpDir string
}

func newTestPortal(t *testing.T, groups []string, username string) *testPortal {
	t.Helper()
	tmp := t.TempDir()
	oidc := newMockOIDC(t, groups, username, "Alice", username+"@example.test")
	agentFake, sock := newFakeAgent(t)
	agentTokenFile := filepath.Join(filepath.Dir(sock), "token")
	seed := `{"services":[{"id":"git","name":"Git & CI","description":"Forge Git","category":"Collaboration","url_public":"https://git.example.test","url_internal":"https://git.home.lab","health_url":"` + "http://127.0.0.1:1/health" + `","unit":"forgejo.service","tags":["code","ci"]}]}`
	seedPath := filepath.Join(tmp, "seed.json")
	if err := os.WriteFile(seedPath, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sessionKey := "session-secret-value-that-is-long-enough-1234"
	cfg := config.Config{
		ListenAddr: ":0", PublicURL: "http://placeholder", AllowedOrigins: []string{"http://placeholder"},
		OIDCIssuer: oidc.server.URL, OIDCClientID: oidc.clientID, OIDCClientSecret: oidc.clientSecret,
		OIDCClientSecretFile: "", SessionSecretFile: "", SessionSecret: sessionKey,
		CookieSecure: false, SessionTTL: time.Hour, SessionIdleTTL: 20 * time.Minute,
		AdminGroup: "admins", DataFile: filepath.Join(tmp, "data", "portal.json"), SeedFile: seedPath,
		StatusTimeout: 500 * time.Millisecond, StatusCacheTTL: 50 * time.Millisecond,
		AgentSocket: sock, AgentTokenFile: agentTokenFile,
	}
	var srv *Server
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.ServeHTTP(w, r)
	}))
	base := "http://" + ts.Listener.Addr().String()
	cfg.PublicURL = base
	cfg.AllowedOrigins = []string{base, "http://portal.internal"}
	// re-load config is not needed: build OIDC redirect URL with the final public URL.
	var err error
	srv, err = New(ctx, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts.Start()
	t.Cleanup(ts.Close)
	return &testPortal{srv: srv, ts: ts, oidc: oidc, agent: agentFake, tmpDir: tmp}
}

func (p *testPortal) client(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (p *testPortal) login(t *testing.T, c *http.Client) {
	t.Helper()
	res := mustDo(t, c, "GET", p.ts.URL+"/auth/login", nil, nil)
	if res.StatusCode != http.StatusFound {
		t.Fatalf("login status = %d body=%s", res.StatusCode, readAll(t, res))
	}
	loc := res.Header.Get("Location")
	if !strings.HasPrefix(loc, p.oidc.server.URL+"/authorize?") {
		t.Fatalf("unexpected authorize URL %q", loc)
	}
	_ = res.Body.Close()
	res = mustDo(t, c, "GET", loc, nil, nil)
	if res.StatusCode != http.StatusFound {
		t.Fatalf("authorize status = %d", res.StatusCode)
	}
	callback := res.Header.Get("Location")
	_ = res.Body.Close()
	res = mustDo(t, c, "GET", callback, nil, nil)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("callback status = %d body=%s", res.StatusCode, readAll(t, res))
	}
	_ = res.Body.Close()
}

func mustDo(t *testing.T, c *http.Client, method, target string, body io.Reader, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	return res
}

func readAll(t *testing.T, res *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestOIDCLoginDashboardStaticAndLogout(t *testing.T) {
	p := newTestPortal(t, []string{"admins", "users"}, "alice")
	c := p.client(t)

	res := mustDo(t, c, "GET", p.ts.URL+"/", nil, nil)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/auth/login" {
		t.Fatalf("unauthenticated / = %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	_ = res.Body.Close()
	res = mustDo(t, c, "GET", p.ts.URL+"/api/v1/me", nil, nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated API = %d", res.StatusCode)
	}
	_ = res.Body.Close()

	p.login(t, c)
	if !strings.Contains(p.oidc.lastAuthorize.Get("scope"), "groups") {
		t.Fatalf("scope should include groups: %q", p.oidc.lastAuthorize.Get("scope"))
	}
	if p.oidc.lastAuthorize.Get("code_challenge_method") != "S256" || p.oidc.lastAuthorize.Get("nonce") == "" {
		t.Fatalf("PKCE/nonce missing: %v", p.oidc.lastAuthorize)
	}
	res = mustDo(t, c, "GET", p.ts.URL+"/", nil, nil)
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Tableau de bord") || !strings.Contains(body, "Git &amp; CI") || !strings.Contains(body, "Alice") {
		t.Fatalf("dashboard status=%d body=%s", res.StatusCode, body[:min(len(body), 500)])
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatalf("CSP missing: %q", res.Header.Get("Content-Security-Policy"))
	}
	_ = res.Body.Close()

	res = mustDo(t, c, "GET", p.ts.URL+"/api/v1/me", nil, nil)
	meBody := readAll(t, res)
	var me struct {
		User      User   `json:"user"`
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal([]byte(meBody), &me); err != nil || res.StatusCode != http.StatusOK || !me.User.IsAdmin || me.CSRFToken == "" {
		t.Fatalf("me status=%d body=%s", res.StatusCode, meBody)
	}
	_ = res.Body.Close()

	res = mustDo(t, c, "GET", p.ts.URL+"/static/pico.min.css", nil, nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(readAll(t, res), "Pico CSS") {
		t.Fatalf("pico css not served")
	}
	_ = res.Body.Close()

	form := url.Values{"csrf": {me.CSRFToken}}
	res = mustDo(t, c, "POST", p.ts.URL+"/auth/logout", strings.NewReader(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout = %d", res.StatusCode)
	}
	_ = res.Body.Close()
	res = mustDo(t, c, "GET", p.ts.URL+"/api/v1/me", nil, nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("after logout status = %d", res.StatusCode)
	}
	_ = res.Body.Close()
}

func (p *testPortal) adminSession(t *testing.T) (*http.Client, string) {
	t.Helper()
	c := p.client(t)
	p.login(t, c)
	res := mustDo(t, c, "GET", p.ts.URL+"/api/v1/me", nil, nil)
	defer res.Body.Close()
	var me struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	return c, me.CSRFToken
}

func TestReadOnlyCatalogAndAPIProtection(t *testing.T) {
	p := newTestPortal(t, []string{"admins"}, "alice")
	admin, csrf := p.adminSession(t)

	// Unauthenticated API is rejected.
	res := mustDo(t, &http.Client{}, "GET", p.ts.URL+"/api/v1/services", nil, nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated services = %d", res.StatusCode)
	}
	_ = res.Body.Close()

	// Viewer can read but cannot mutate services or units.
	viewerSess, viewerToken, err := p.srv.sessions.create(User{Username: "bob", Groups: []string{"users"}})
	if err != nil {
		t.Fatal(err)
	}
	viewer := &http.Client{}
	req, _ := http.NewRequest("GET", p.ts.URL+"/api/v1/services", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: viewerToken})
	res = mustDoClient(t, viewer, req)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("viewer list = %d", res.StatusCode)
	}
	_ = res.Body.Close()
	req, _ = http.NewRequest("POST", p.ts.URL+"/api/v1/units/forgejo.service/action", strings.NewReader(`{"action":"restart"}`))
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: viewerToken})
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", viewerSess.CSRF)
	res = mustDoClient(t, viewer, req)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer action = %d", res.StatusCode)
	}
	_ = res.Body.Close()

	// Catalog is read-only over both UI and API.
	for _, tc := range []struct {
		method, path, body string
	}{
		{"POST", "/api/v1/services", `{"id":"files","name":"Fichiers"}`},
		{"PUT", "/api/v1/services/git", `{"id":"git","name":"Git"}`},
		{"PATCH", "/api/v1/services/git", `{"name":"Git"}`},
		{"DELETE", "/api/v1/services/git", ""},
	} {
		res = mustDo(t, admin, tc.method, p.ts.URL+tc.path, strings.NewReader(tc.body), map[string]string{
			"Content-Type": "application/json", "X-CSRF-Token": csrf,
		})
		if res.StatusCode != http.StatusMethodNotAllowed && res.StatusCode != http.StatusNotFound {
			t.Fatalf("%s %s = %d (attendu 405/404)", tc.method, tc.path, res.StatusCode)
		}
		_ = res.Body.Close()
	}
	res = mustDo(t, admin, "GET", p.ts.URL+"/services/new", nil, nil)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /services/new = %d (attendu 404)", res.StatusCode)
	}
	_ = res.Body.Close()
	res = mustDo(t, admin, "GET", p.ts.URL+"/services/git/edit", nil, nil)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /services/git/edit = %d (attendu 404)", res.StatusCode)
	}
	_ = res.Body.Close()

	res = mustDo(t, admin, "GET", p.ts.URL+"/api/v1/services/git", nil, nil)
	if res.StatusCode != http.StatusOK || res.Header.Get("ETag") != `"1"` {
		t.Fatalf("get service = %d etag=%s", res.StatusCode, res.Header.Get("ETag"))
	}
	_ = res.Body.Close()
	res = mustDo(t, admin, "GET", p.ts.URL+"/api/v1/services?q=git&category=Collaboration", nil, nil)
	listBody := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(listBody, `"total":1`) {
		t.Fatalf("filtered list = %d body=%s", res.StatusCode, listBody)
	}
	_ = res.Body.Close()

	// Missing/invalid CSRF, origin, content-type, JSON and oversized body on actions.
	actionURL := p.ts.URL + "/api/v1/units/forgejo.service/action"
	res = mustDo(t, admin, "POST", actionURL, strings.NewReader(`{"action":"restart"}`), map[string]string{"Content-Type": "application/json"})
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("action missing csrf = %d", res.StatusCode)
	}
	_ = res.Body.Close()
	res = mustDo(t, admin, "POST", actionURL, strings.NewReader(`{"action":"restart"}`), map[string]string{"Content-Type": "application/json", "X-CSRF-Token": csrf, "Origin": "https://evil.example"})
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("action bad origin = %d", res.StatusCode)
	}
	_ = res.Body.Close()
	res = mustDo(t, admin, "POST", actionURL, strings.NewReader(`{"action":"restart"}`), map[string]string{"Content-Type": "text/plain", "X-CSRF-Token": csrf})
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("action content-type = %d", res.StatusCode)
	}
	_ = res.Body.Close()
	res = mustDo(t, admin, "POST", actionURL, strings.NewReader(`{"action":"eviltest"}`), map[string]string{"Content-Type": "application/json", "X-CSRF-Token": csrf})
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("action invalid = %d", res.StatusCode)
	}
	_ = res.Body.Close()
	huge := `{"action":"restart","padding":"` + strings.Repeat("a", maxBodyBytes+100) + `"}`
	res = mustDo(t, admin, "POST", actionURL, strings.NewReader(huge), map[string]string{"Content-Type": "application/json", "X-CSRF-Token": csrf})
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("action oversized = %d", res.StatusCode)
	}
	_ = res.Body.Close()
}

func mustDoClient(t *testing.T, c *http.Client, req *http.Request) *http.Response {
	t.Helper()
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestStatusSystemOperationsAndSSRPages(t *testing.T) {
	p := newTestPortal(t, []string{"admins"}, "alice")
	admin, csrf := p.adminSession(t)

	res := mustDo(t, admin, "GET", p.ts.URL+"/api/v1/status", nil, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	_ = res.Body.Close()

	// System metrics API.
	res = mustDo(t, admin, "GET", p.ts.URL+"/api/v1/system", nil, nil)
	systemBody := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(systemBody, "n100-demo") || !strings.Contains(systemBody, `"percent":37.5`) || !strings.Contains(systemBody, "Racine /") {
		t.Fatalf("system status=%d body=%s", res.StatusCode, systemBody)
	}
	_ = res.Body.Close()

	// Units and normal/forced actions via API.
	res = mustDo(t, admin, "GET", p.ts.URL+"/api/v1/units", nil, nil)
	unitsBody := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(unitsBody, "forgejo.service") {
		t.Fatalf("units status=%d body=%s", res.StatusCode, unitsBody)
	}
	_ = res.Body.Close()
	actionURL := p.ts.URL + "/api/v1/units/forgejo.service/action"
	res = mustDo(t, admin, "POST", actionURL, strings.NewReader(`{"action":"restart"}`), map[string]string{"Content-Type": "application/json", "X-CSRF-Token": csrf})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("action = %d body=%s", res.StatusCode, readAll(t, res))
	}
	_ = res.Body.Close()
	res = mustDo(t, admin, "POST", actionURL, strings.NewReader(`{"action":"stop","force":true}`), map[string]string{"Content-Type": "application/json", "X-CSRF-Token": csrf})
	actionBody := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(actionBody, `"force":true`) {
		t.Fatalf("forced stop = %d body=%s", res.StatusCode, actionBody)
	}
	_ = res.Body.Close()
	p.agent.mu.Lock()
	actions := append([]string(nil), p.agent.actions...)
	p.agent.mu.Unlock()
	if len(actions) != 2 || actions[0] != "forgejo.service:restart:false" || actions[1] != "forgejo.service:stop:true" {
		t.Fatalf("actions = %v", actions)
	}
	p.agent.failFor = "forgejo.service"
	res = mustDo(t, admin, "POST", actionURL, strings.NewReader(`{"action":"stop"}`), map[string]string{"Content-Type": "application/json", "X-CSRF-Token": csrf})
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("protected action = %d", res.StatusCode)
	}
	_ = res.Body.Close()
	p.agent.failFor = ""

	// Logs API (admin) and detail page with logs/actions/force buttons.
	res = mustDo(t, admin, "GET", p.ts.URL+"/api/v1/units/forgejo.service/logs?lines=10", nil, nil)
	logsBody := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(logsBody, "ligne de log 1") {
		t.Fatalf("logs status=%d body=%s", res.StatusCode, logsBody)
	}
	_ = res.Body.Close()
	res = mustDo(t, admin, "GET", p.ts.URL+"/services/git", nil, nil)
	detail := readAll(t, res)
	for _, needle := range []string{"ligne de log 1", "Redémarrer", "Arrêter", "Forcer le redémarrage", "Forcer l'arrêt", "Actif"} {
		if !strings.Contains(detail, needle) {
			t.Fatalf("detail missing %q (status=%d)", needle, res.StatusCode)
		}
	}
	for _, absent := range []string{"Modifier", "Supprimer du catalogue"} {
		if strings.Contains(detail, absent) {
			t.Fatalf("detail should not contain %q", absent)
		}
	}
	_ = res.Body.Close()

	// SSR action form with force.
	form := url.Values{"csrf": {csrf}, "action": {"stop"}, "force": {"1"}}
	res = mustDo(t, admin, "POST", p.ts.URL+"/services/git/action", strings.NewReader(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/services/git?flash=action_ok" {
		t.Fatalf("action form = %d loc=%s", res.StatusCode, res.Header.Get("Location"))
	}
	_ = res.Body.Close()
	p.agent.mu.Lock()
	lastAction := p.agent.actions[len(p.agent.actions)-1]
	p.agent.mu.Unlock()
	if lastAction != "forgejo.service:stop:true" {
		t.Fatalf("last action = %q", lastAction)
	}

	// Dashboard SSR exposes system metrics and no catalog creation controls.
	res = mustDo(t, admin, "GET", p.ts.URL+"/", nil, nil)
	dashboard := readAll(t, res)
	for _, needle := range []string{"Informations système", "CPU", "RAM", "Racine /", "40.0", "Git &amp; CI", "Rafraîchir l'état"} {
		if !strings.Contains(dashboard, needle) {
			t.Fatalf("dashboard missing %q (status=%d)", needle, res.StatusCode)
		}
	}
	for _, absent := range []string{"Nouveau service", "Ajouter", "/services/new"} {
		if strings.Contains(dashboard, absent) {
			t.Fatalf("dashboard should not contain %q", absent)
		}
	}
	_ = res.Body.Close()

	// Viewer sees detail read-only (no logs/actions/force), and logs API is admin-only.
	_, viewerToken, _ := p.srv.sessions.create(User{Username: "bob", Groups: []string{"users"}})
	vreq, _ := http.NewRequest("GET", p.ts.URL+"/services/git", nil)
	vreq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: viewerToken})
	res = mustDoClient(t, &http.Client{}, vreq)
	viewerDetail := readAll(t, res)
	if res.StatusCode != http.StatusOK || strings.Contains(viewerDetail, "ligne de log 1") || strings.Contains(viewerDetail, "Forcer l'arrêt") || !strings.Contains(viewerDetail, "Git &amp; CI") {
		t.Fatalf("viewer detail bad (status=%d)", res.StatusCode)
	}
	_ = res.Body.Close()
	vreq, _ = http.NewRequest("GET", p.ts.URL+"/api/v1/units/forgejo.service/logs", nil)
	vreq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: viewerToken})
	res = mustDoClient(t, &http.Client{}, vreq)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer logs = %d", res.StatusCode)
	}
	_ = res.Body.Close()
}

func TestArchitecturePageInteractiveDiagram(t *testing.T) {
	p := newTestPortal(t, []string{"admins"}, "alice")
	c := p.client(t)
	res := mustDo(t, c, "GET", p.ts.URL+"/architecture", nil, nil)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/auth/login" {
		t.Fatalf("unauthenticated architecture = %d", res.StatusCode)
	}
	_ = res.Body.Close()
	p.login(t, c)
	res = mustDo(t, c, "GET", p.ts.URL+"/architecture", nil, nil)
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("architecture status=%d", res.StatusCode)
	}
	for _, needle := range []string{
		`data-architecture`, `id="architecture-svg"`, `id="arch-viewport"`, `data-arch-zoom="in"`,
		`data-node-id="caddy"`, `data-node-id="portal"`, `data-node-id="portal_agent"`, `data-node-id="storage"`,
		`data-node-id="quadletman"`, `data-edge-from="portal"`, `data-edge-to="portal_agent"`,
		`data-edge-from="users"`, `data-edge-to="caddy"`, `data-edge-from="portal"`, `data-edge-to="broker"`,
		`href="/architecture/archify"`, `Vue Archify`, `data-archify-view="context"`,
		`data-archify-view="logical"`, `data-archify-view="deployment"`, `data-archify-view="sso"`,
		"Contexte", "Blocs logiques", "Flux SSO",
		"Portail ARP Cloud", "Silo S3", "Caddy", "Authelia", "step-ca", "PostgreSQL 18", "systemd --user",
		`href="/architecture"`, `data-service-exists="true"`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("architecture missing %q", needle)
		}
	}
	if !strings.Contains(body, `src="/architecture/archify"`) {
		t.Fatal("architecture missing embedded Archify iframe")
	}
	if !strings.Contains(body, `data-node-id="git"`) || !strings.Contains(body, `data-unit-label="Actif"`) {
		t.Fatal("architecture should include git node unit status")
	}
	_ = res.Body.Close()

	// Standalone Archify view is authenticated and same-origin frameable.
	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res = mustDo(t, anon, "GET", p.ts.URL+"/architecture/archify", nil, nil)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/auth/login" {
		t.Fatalf("unauthenticated archify = %d loc=%s", res.StatusCode, res.Header.Get("Location"))
	}
	_ = res.Body.Close()
	res = mustDo(t, c, "GET", p.ts.URL+"/architecture/archify", nil, nil)
	archifyBody := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(archifyBody, "arp-homelab") || !strings.Contains(archifyBody, "Archify") {
		t.Fatalf("archify view status=%d", res.StatusCode)
	}
	if res.Header.Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("archify X-Frame-Options = %q", res.Header.Get("X-Frame-Options"))
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "'unsafe-inline'") {
		t.Fatalf("archify CSP missing inline allowance: %q", res.Header.Get("Content-Security-Policy"))
	}
	_ = res.Body.Close()

	for view, marker := range map[string]string{
		"context":    "contexte et blocs logiques",
		"logical":    "blocs logiques détaillés",
		"deployment": "architecture SSO, passkeys et proxys",
		"sso":        "parcours SSO passkey et proxys",
	} {
		res = mustDo(t, c, "GET", p.ts.URL+"/architecture/archify/"+view, nil, nil)
		viewBody := readAll(t, res)
		if res.StatusCode != http.StatusOK || !strings.Contains(viewBody, marker) {
			t.Fatalf("archify view %s status=%d", view, res.StatusCode)
		}
		_ = res.Body.Close()
	}
	res = mustDo(t, c, "GET", p.ts.URL+"/architecture/archify/unknown", nil, nil)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown archify view = %d", res.StatusCode)
	}
	_ = res.Body.Close()
}

func TestDashboardExposesPasskeyManagementLink(t *testing.T) {
	p := newTestPortal(t, []string{"admins"}, "alice")
	c := p.client(t)
	p.login(t, c)
	res := mustDo(t, c, "GET", p.ts.URL+"/", nil, nil)
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("dashboard = %d", res.StatusCode)
	}
	want := p.oidc.server.URL + "/settings/two-factor-authentication"
	if !strings.Contains(body, want) || !strings.Contains(body, "Passkeys") {
		t.Fatalf("dashboard missing passkey management link %q", want)
	}
	_ = res.Body.Close()
}

func TestOIDCBadStateAndNonceRejected(t *testing.T) {
	p := newTestPortal(t, []string{"admins"}, "alice")
	c := p.client(t)
	res := mustDo(t, c, "GET", p.ts.URL+"/auth/callback?state=forged&code=x", nil, nil)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("forged state = %d", res.StatusCode)
	}
	_ = res.Body.Close()

	// Nonce mismatch from provider must reject callback.
	p.oidc.nonce = "wrong-nonce"
	res = mustDo(t, c, "GET", p.ts.URL+"/auth/login", nil, nil)
	_ = res.Body.Close()
	// follow manually to get callback with code and valid state cookie
	// easier: start flow with fresh client
	c = p.client(t)
	res = mustDo(t, c, "GET", p.ts.URL+"/auth/login", nil, nil)
	loc := res.Header.Get("Location")
	_ = res.Body.Close()
	res = mustDo(t, c, "GET", loc, nil, nil)
	callback := res.Header.Get("Location")
	_ = res.Body.Close()
	res = mustDo(t, c, "GET", callback, nil, nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("nonce mismatch = %d body=%s", res.StatusCode, readAll(t, res))
	}
	_ = res.Body.Close()
}
