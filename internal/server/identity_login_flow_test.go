package server

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/auth"
)

func TestSafePasskeyReturnTo(t *testing.T) {
	cases := map[string]string{
		"":  "/",
		"/": "/",
		"/identity/acme/v1/authorize?client_id=gotify":    "/identity/acme/v1/authorize?client_id=gotify",
		"https://evil.example/identity/acme/v1/authorize": "/",
		"//evil.example/":                    "/",
		"/other":                             "/",
		"/identity/acme/v1/authorize\\@evil": "/",
	}
	for raw, want := range cases {
		if got := safePasskeyReturnTo(raw); got != want {
			t.Fatalf("safePasskeyReturnTo(%q)=%q want %q", raw, got, want)
		}
	}
}

func TestIdentityLoginOffersPasskeyAndReusesExistingSessionWithPromptLogin(t *testing.T) {
	e := newEnv(t)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Passkey Flow", "email": "passkey.flow@local.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, created)
	}
	verifier, _ := auth.NewRandomToken(32)
	challenge := auth.PKCEChallenge(verifier)
	redirectURI := "http://127.0.0.1:19999/auth/callback"
	q := url.Values{
		"client_id": {"minicloud-portal"}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"openid profile email groups"}, "state": {"state-passkey"}, "nonce": {"nonce-passkey"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "prompt": {"login"},
	}

	res, err := http.Get(e.ts.URL + "/identity/acme/v1/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	html := string(page)
	if res.StatusCode != 200 || !strings.Contains(html, `id="passkey-login"`) ||
		!strings.Contains(html, `src="/identity/assets/identity-auth.js"`) {
		t.Fatalf("login page missing passkey entry: status=%d body=%s", res.StatusCode, html)
	}

	scriptRes, err := http.Get(e.ts.URL + "/identity/assets/identity-auth.js")
	if err != nil {
		t.Fatal(err)
	}
	script, _ := io.ReadAll(scriptRes.Body)
	_ = scriptRes.Body.Close()
	if scriptRes.StatusCode != 200 || !strings.HasPrefix(scriptRes.Header.Get("Content-Type"), "text/javascript") ||
		!strings.Contains(string(script), "/api/v1/auth/passkey/begin") ||
		!strings.Contains(string(script), "returnTo") {
		t.Fatalf("identity auth script=%d %q body=%s", scriptRes.StatusCode, scriptRes.Header.Get("Content-Type"), script)
	}

	// Complete the login form once, then check that a subsequent OIDC request
	// with prompt=login reuses the central MiniCloud session without a form.
	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar:           jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse },
	}
	hiddenRE := regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`)
	form := url.Values{}
	for _, match := range hiddenRE.FindAllStringSubmatch(html, -1) {
		form.Set(match[1], match[2])
	}
	form.Set("identifier", "passkey.flow@local.test")
	form.Set("password", "password123")
	loginRes, err := client.PostForm(res.Request.URL.String(), form)
	if err != nil {
		t.Fatal(err)
	}
	_ = loginRes.Body.Close()
	if loginRes.StatusCode != http.StatusFound || !strings.Contains(loginRes.Header.Get("Location"), "code=") {
		t.Fatalf("login submit=%d location=%s", loginRes.StatusCode, loginRes.Header.Get("Location"))
	}

	reuseRes, err := client.Get(e.ts.URL + "/identity/acme/v1/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	reuseBody, _ := io.ReadAll(reuseRes.Body)
	_ = reuseRes.Body.Close()
	loc := reuseRes.Header.Get("Location")
	if reuseRes.StatusCode != http.StatusFound || !strings.Contains(loc, "code=") || strings.Contains(string(reuseBody), "password") {
		t.Fatalf("prompt=login should reuse session: status=%d location=%s body=%s", reuseRes.StatusCode, loc, reuseBody)
	}
}
