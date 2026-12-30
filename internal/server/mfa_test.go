package server

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
)

func TestMFATOTPEnrollmentLoginReplayPasswordInvalidationAndReset(t *testing.T) {
	e := newEnv(t)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Alice MFA", "email": "alice.mfa@local.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, created)
	}
	uid := created["uid"].(string)
	userToken, _, _ := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)

	st, status, _ := e.do("GET", "/api/v1/me/mfa", userToken, nil, nil)
	if st != 200 || status["enabled"] != false {
		t.Fatalf("initial mfa status=%d %v", st, status)
	}
	st, setup, _ := e.do("POST", "/api/v1/me/mfa/totp/setup", userToken, nil, nil)
	if st != 200 || setup["secret"] == "" || !strings.Contains(setup["otpauthUri"].(string), "otpauth://totp/") {
		t.Fatalf("setup=%d %v", st, setup)
	}
	if _, hasExpiry := setup["expiresAt"]; hasExpiry {
		t.Fatalf("totp secret must not have an expiry: %v", setup)
	}
	secret := setup["secret"].(string)
	now := time.Now().UTC()
	code, _, _ := auth.TOTPCodeAt(secret, now, 6, 30, 1)
	st, confirm, _ := e.do("POST", "/api/v1/me/mfa/totp/confirm", userToken, map[string]any{"code": code}, nil)
	codes, _ := confirm["recoveryCodes"].([]any)
	if st != 200 || len(codes) != 10 {
		t.Fatalf("confirm=%d %v", st, confirm)
	}
	st, status, _ = e.do("GET", "/api/v1/me/mfa", userToken, nil, nil)
	if st != 200 || status["enabled"] != true || status["recoveryCodesRemaining"].(float64) != 10 {
		t.Fatalf("status after confirm=%d %v", st, status)
	}
	st, users, _ := e.do("GET", "/api/v1/tenants/acme/directory/users", e.ownerToken, nil, nil)
	foundEnabled := false
	for _, raw := range users["items"].([]any) {
		item := raw.(map[string]any)
		if item["uid"] == uid {
			foundEnabled = item["mfaEnabled"] == true
		}
	}
	if st != 200 || !foundEnabled {
		t.Fatalf("directory user mfaEnabled missing: %v", users)
	}

	// OIDC authorize login now requires the second factor.
	verifier, _ := auth.NewRandomToken(32)
	redirectURI := "http://127.0.0.1:19999/auth/callback"
	q := url.Values{
		"client_id": {"minicloud-portal"}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"openid profile email groups"}, "state": {"mfa-state"}, "nonce": {"mfa-nonce"},
		"code_challenge": {auth.PKCEChallenge(verifier)}, "code_challenge_method": {"S256"},
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(e.ts.URL + "/identity/acme/v1/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	loginPage, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(loginPage), "MiniCloud Identity") {
		t.Fatalf("login page=%d %s", res.StatusCode, loginPage)
	}
	hiddenRE := regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`)
	form := url.Values{}
	for k, vs := range q {
		form[k] = append([]string{}, vs...)
	}
	form.Set("identifier", "alice.mfa@local.test")
	form.Set("password", "password123")
	res, err = client.PostForm(e.ts.URL+"/identity/acme/v1/authorize", form)
	if err != nil {
		t.Fatal(err)
	}
	secondPage, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(secondPage), `name="mfa_challenge"`) {
		t.Fatalf("expected TOTP step, got %d %s", res.StatusCode, secondPage)
	}
	secondForm := url.Values{}
	for _, match := range hiddenRE.FindAllStringSubmatch(string(secondPage), -1) {
		secondForm.Set(match[1], match[2])
	}
	// Use the next TOTP step so the confirmation step cannot be replayed.
	nextCode, _, _ := auth.TOTPCodeAt(secret, time.Now().UTC().Add(30*time.Second), 6, 30, 1)
	secondForm.Set("totp", nextCode)
	res, err = client.PostForm(e.ts.URL+"/identity/acme/v1/authorize", secondForm)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound || !strings.Contains(res.Header.Get("Location"), "code=") {
		t.Fatalf("MFA authorize=%d loc=%s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = client.Get(e.ts.URL + "/api/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("session after MFA login=%d", res.StatusCode)
	}
	// Replaying the consumed MFA challenge is rejected.
	res, err = client.PostForm(e.ts.URL+"/identity/acme/v1/authorize", secondForm)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode == http.StatusFound {
		t.Fatalf("MFA challenge replay accepted: %s", res.Header.Get("Location"))
	}

	// Password change invalidates the existing web session through the security stamp.
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/directory/users/"+uid+"/password", e.ownerToken, map[string]any{"password": "newpassword123"}, nil); st != 200 {
		t.Fatalf("password change=%d", st)
	}
	res, err = client.Get(e.ts.URL + "/api/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old session after password change=%d, want 401", res.StatusCode)
	}
	// Admin MFA reset removes MFA and rotates the stamp.
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/directory/users/"+uid+"/mfa/reset", e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("mfa reset=%d", st)
	}
	freshToken, _, _ := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)
	st, status, _ = e.do("GET", "/api/v1/me/mfa", freshToken, nil, nil)
	if st != 200 || status["enabled"] != false {
		t.Fatalf("status after reset=%d %v", st, status)
	}
}

func TestMFADisableWithCode(t *testing.T) {
	e := newEnv(t)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Bob MFA", "email": "bob.mfa@local.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, created)
	}
	uid := created["uid"].(string)
	userToken, _, _ := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)

	st, setup, _ := e.do("POST", "/api/v1/me/mfa/totp/setup", userToken, nil, nil)
	if st != 200 {
		t.Fatalf("setup=%d %v", st, setup)
	}
	secret := setup["secret"].(string)
	now := time.Now().UTC()
	code, _, _ := auth.TOTPCodeAt(secret, now, 6, 30, 1)
	st, confirm, _ := e.do("POST", "/api/v1/me/mfa/totp/confirm", userToken, map[string]any{"code": code}, nil)
	if st != 200 {
		t.Fatalf("confirm=%d %v", st, confirm)
	}
	// Disable with a TOTP code (not the password): the next time-step works.
	code3, _, _ := auth.TOTPCodeAt(secret, now.Add(30*time.Second), 6, 30, 1)
	st, disable, _ := e.do("POST", "/api/v1/me/mfa/totp/disable", userToken, map[string]any{"code": code3}, nil)
	if st != 200 || disable["enabled"] != false {
		t.Fatalf("disable with code=%d %v", st, disable)
	}
}

func TestMFARecoveryRegenRecordsAuditWithoutLeakingCodes(t *testing.T) {
	e := newEnv(t)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Carol MFA", "email": "carol.mfa@local.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, created)
	}
	uid := created["uid"].(string)
	userToken, _, _ := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)

	st, setup, _ := e.do("POST", "/api/v1/me/mfa/totp/setup", userToken, nil, nil)
	if st != 200 {
		t.Fatalf("setup=%d %v", st, setup)
	}
	secret := setup["secret"].(string)
	now := time.Now().UTC()
	code, _, _ := auth.TOTPCodeAt(secret, now, 6, 30, 1)
	st, confirm, _ := e.do("POST", "/api/v1/me/mfa/totp/confirm", userToken, map[string]any{"code": code}, nil)
	if st != 200 {
		t.Fatalf("confirm=%d %v", st, confirm)
	}
	code2, _, _ := auth.TOTPCodeAt(secret, now.Add(30*time.Second), 6, 30, 1)
	st, regen, _ := e.do("POST", "/api/v1/me/mfa/recovery-codes/regenerate", userToken, map[string]any{"code": code2}, nil)
	if st != 200 || len(regen["recoveryCodes"].([]any)) != 10 {
		t.Fatalf("regen=%d %v", st, regen)
	}
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		if ev.Action == "mfa.recovery_codes.regenerate" && ev.TargetUID == uid {
			found = true
			if strings.Contains(mustJSON(ev.Details), code2) {
				t.Fatalf("audit leaked recovery codes: %+v", ev)
			}
		}
	}
	if !found {
		t.Fatalf("missing mfa.recovery_codes.regenerate audit: %+v", events)
	}
}

func TestLoginRateLimitAndSuccessReset(t *testing.T) {
	e := newEnv(t)
	for _, email := range []string{"alice.rate@local.test", "bob.rate@local.test"} {
		st, body, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
			"name": email, "email": email, "password": "password123",
		}, nil)
		if st != 201 {
			t.Fatalf("create user %s=%d %v", email, st, body)
		}
	}
	verifier, _ := auth.NewRandomToken(32)
	q := url.Values{
		"client_id": {"minicloud-portal"}, "redirect_uri": {"http://127.0.0.1:19999/auth/callback"},
		"response_type": {"code"}, "scope": {"openid profile email groups"},
		"state": {"rate-state"}, "nonce": {"rate-nonce"},
		"code_challenge": {auth.PKCEChallenge(verifier)}, "code_challenge_method": {"S256"},
	}
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	post := func(email, password string) int {
		form := url.Values{}
		for k, vs := range q {
			form[k] = append([]string{}, vs...)
		}
		form.Set("identifier", email)
		form.Set("password", password)
		res, err := client.PostForm(e.ts.URL+"/identity/acme/v1/authorize", form)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	// A few failures followed by a success must reset the counter.
	for i := 0; i < 3; i++ {
		if code := post("alice.rate@local.test", "wrong"); code != 401 {
			t.Fatalf("bad attempt %d code=%d", i, code)
		}
	}
	if code := post("alice.rate@local.test", "password123"); code != http.StatusFound {
		t.Fatalf("valid attempt after 3 failures code=%d", code)
	}
	for i := 0; i < 5; i++ {
		if code := post("alice.rate@local.test", "wrong"); code != 401 {
			t.Fatalf("lockout attempt %d code=%d", i, code)
		}
	}
	if code := post("alice.rate@local.test", "password123"); code != 429 {
		t.Fatalf("valid attempt after lockout code=%d, want 429", code)
	}
	// Rate limiting is scoped per identifier and must not block another user.
	if code := post("bob.rate@local.test", "password123"); code != http.StatusFound {
		t.Fatalf("other user after lockout code=%d", code)
	}
}
