package server

import (
	"context"
	"encoding/json"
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

func TestMeetOIDCAdapterMintsOnlyExistingMeetingAndPreservesGuestLinks(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	_, backendSrv := newTestMeetService(t)
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)

	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Meet User", "email": "meet.user@local.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, created)
	}
	uid := created["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": uid, "role": "owner", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign owner=%d %v", st, body)
	}
	userToken, _, err := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, meeting, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/meet/meetings", userToken, map[string]any{
		"title": "OIDC Room", "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create meeting=%d %v", st, meeting)
	}
	room := meeting["room"].(string)

	// Log in once to establish the central MiniCloud Identity session.
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	verifier, _ := auth.NewRandomToken(32)
	challenge := auth.PKCEChallenge(verifier)
	loginQuery := url.Values{
		"client_id": {"minicloud-portal"}, "redirect_uri": {e.ts.URL + "/auth/callback"},
		"response_type": {"code"}, "scope": {"openid profile email"}, "state": {"login-state"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	res, err := browser.Get(e.ts.URL + "/identity/acme/v1/authorize?" + loginQuery.Encode())
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	hiddenRE := regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`)
	form := url.Values{}
	for _, match := range hiddenRE.FindAllStringSubmatch(string(page), -1) {
		form.Set(match[1], match[2])
	}
	form.Set("identifier", "meet.user@local.test")
	form.Set("password", "password123")
	res, err = browser.PostForm(e.ts.URL+"/identity/acme/v1/authorize", form)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("identity login=%d", res.StatusCode)
	}

	meetState := func(roomName string) string {
		raw, _ := json.Marshal(map[string]any{"room": roomName, "roomSafe": roomName})
		return string(raw)
	}
	startMeet := func(roomName string) *url.URL {
		t.Helper()
		res, err := browser.Get(e.ts.URL + "/auth/meet?state=" + url.QueryEscape(meetState(roomName)))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusFound {
			t.Fatalf("auth/meet=%d", res.StatusCode)
		}
		loc, err := url.Parse(res.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(loc.Path, "/authorize") || loc.Query().Get("client_id") != "minicloud-meet" ||
			loc.Query().Get("prompt") != "none" || loc.Query().Get("code_challenge_method") != "S256" {
			t.Fatalf("authorize location=%s", loc)
		}
		return loc
	}
	followAuthorizeAndCallback := func(authorizeURL *url.URL) *url.URL {
		t.Helper()
		res, err := browser.Get(authorizeURL.String())
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusFound {
			t.Fatalf("authorize with session=%d body=%s", res.StatusCode, body)
		}
		callback, err := url.Parse(res.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		res, err = browser.Get(callback.String())
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusFound {
			t.Fatalf("callback=%d location=%s", res.StatusCode, res.Header.Get("Location"))
		}
		if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("callback headers cache=%q referrer=%q", res.Header.Get("Cache-Control"), res.Header.Get("Referrer-Policy"))
		}
		final, err := url.Parse(res.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return final
	}

	final := followAuthorizeAndCallback(startMeet(room))
	if !strings.HasPrefix(final.String(), "https://meet.example.test/"+room+"#") ||
		!strings.Contains(final.Fragment, "adapter=true") || !strings.Contains(final.Fragment, "jwt=") ||
		strings.Contains(final.String(), "%2522") || !strings.Contains(final.String(), "jwt=%22") {
		t.Fatalf("meeting redirect=%s", final.String())
	}
	fragmentValues, _ := url.ParseQuery(final.Fragment)
	rawJWT := strings.Trim(fragmentValues.Get("jwt"), `"`)
	claims, err := adapter.VerifyMeetingJWT(rawJWT)
	if err != nil || claims.Room != room || claims.Context.User == nil || claims.Context.User.ID != uid || !claims.Context.User.Moderator {
		t.Fatalf("meet JWT claims=%+v err=%v", claims, err)
	}

	anonymous := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}

	// An unknown room cannot start an OIDC flow, authenticated or not, and
	// must never receive a guest redirect or JWT.
	res, err = anonymous.Get(e.ts.URL + "/auth/meet?state=" + url.QueryEscape(meetState("room-never-created")))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound || res.Header.Get("Location") != "" {
		t.Fatalf("unknown room auth/meet=%d location=%q", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = browser.Get(e.ts.URL + "/auth/meet?state=" + url.QueryEscape(meetState("room-never-created")))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound || res.Header.Get("Location") != "" {
		t.Fatalf("authenticated unknown room auth/meet=%d location=%q", res.StatusCode, res.Header.Get("Location"))
	}

	// Without a MiniCloud session, prompt=none returns login_required; the
	// room exists so the adapter issues a non-moderator guest JWT instead of
	// falling back to an anonymous Jitsi guest domain.
	res, err = anonymous.Get(e.ts.URL + "/auth/meet?state=" + url.QueryEscape(meetState(room)))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("anonymous auth/meet=%d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	res, err = anonymous.Get(loc.String())
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	callback, _ := url.Parse(res.Header.Get("Location"))
	if callback.Query().Get("error") != "login_required" {
		t.Fatalf("anonymous authorize=%d location=%s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = anonymous.Get(callback.String())
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	guestLoc := res.Header.Get("Location")
	if res.StatusCode != http.StatusFound || !strings.HasPrefix(guestLoc, "https://meet.example.test/"+room+"#") || !strings.Contains(guestLoc, "jwt=") {
		t.Fatalf("anonymous guest redirect=%d %q", res.StatusCode, guestLoc)
	}
	guestFragment, _ := url.Parse(guestLoc)
	guestValues, _ := url.ParseQuery(guestFragment.Fragment)
	guestClaims, err := adapter.VerifyMeetingJWT(strings.Trim(guestValues.Get("jwt"), `"`))
	if err != nil || guestClaims.Room != room || guestClaims.Context.User == nil || guestClaims.Context.User.Moderator || !strings.HasPrefix(guestClaims.Context.User.ID, "guest-") {
		t.Fatalf("guest JWT claims=%+v err=%v", guestClaims, err)
	}
}
