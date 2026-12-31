package server

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

func TestSecretURLsNtfySSOUsesSingleUseTicket(t *testing.T) {
	e := newEnv(t)
	_, ntfy := attachFakeNotifyRuntime(t, e)
	aliceUID, aliceToken := createNotifyTestUser(t, e, "Alice Ticket", "alice.ticket@example.test")

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	fetchSSO := func() (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/v1/tenants/acme/shared-services/ntfy/sso", nil)
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res, res.Header.Get("Location")
	}

	res, location := fetchSSO()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("ntfy sso status=%d location=%q", res.StatusCode, location)
	}
	parsed, err := url.Parse(location)
	if err != nil {
		t.Fatalf("ntfy sso location=%q err=%v", location, err)
	}
	fragment, err := url.ParseQuery(parsed.Fragment)
	if err != nil {
		t.Fatalf("ntfy sso fragment=%q err=%v", parsed.Fragment, err)
	}
	wantTopic := sharedservices.NtfyPersonalTopic(e.ten.UID, aliceUID)
	ticket := fragment.Get("ticket")
	if ticket == "" || fragment.Get("user") != aliceUID || fragment.Get("topic") != wantTopic {
		t.Fatalf("ntfy sso fragment missing ticket/user/topic: %v", fragment)
	}
	if fragment.Get("token") != "" {
		t.Fatalf("ntfy sso fragment still carries a long-lived token: %v", fragment)
	}
	if strings.Contains(parsed.Fragment, "secret-ntfy-") {
		t.Fatalf("ntfy sso fragment leaked the web token: %q", parsed.Fragment)
	}
	if ntfy.tokenCount(aliceUID) != 1 {
		t.Fatalf("hidden web token count=%d want 1", ntfy.tokenCount(aliceUID))
	}

	// Redeeming the ticket returns the hidden token exactly once.
	st, body, headers := e.do("POST", "/api/v1/tenants/acme/shared-services/ntfy/sso/ticket", "", map[string]any{"ticket": ticket}, nil)
	if st != http.StatusOK {
		t.Fatalf("redeem ticket=%d %v", st, body)
	}
	if headers.Get("Cache-Control") != "no-store" || headers.Get("Pragma") != "no-cache" {
		t.Fatalf("redeem headers cache=%q pragma=%q", headers.Get("Cache-Control"), headers.Get("Pragma"))
	}
	if headers.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("redeem Access-Control-Allow-Origin=%q", headers.Get("Access-Control-Allow-Origin"))
	}
	preflight, _, preflightHeaders := e.do("OPTIONS", "/api/v1/tenants/acme/shared-services/ntfy/sso/ticket", "", nil, map[string]string{
		"Origin":                        "https://ntfy.minicloud.example.test",
		"Access-Control-Request-Method": "POST",
	})
	if preflight != http.StatusNoContent || preflightHeaders.Get("Access-Control-Allow-Origin") != "*" ||
		!strings.Contains(preflightHeaders.Get("Access-Control-Allow-Headers"), "Content-Type") {
		t.Fatalf("preflight=%d headers=%v", preflight, preflightHeaders)
	}
	webToken, _ := body["token"].(string)
	if !strings.HasPrefix(webToken, "secret-ntfy-") || body["user"] != aliceUID || body["topic"] != wantTopic {
		t.Fatalf("redeem response=%v", body)
	}
	if webToken == ticket {
		t.Fatalf("ticket and token must differ: %q", webToken)
	}

	// A second use of the same ticket fails.
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/ntfy/sso/ticket", "", map[string]any{"ticket": ticket}, nil); st != http.StatusNotFound {
		t.Fatalf("second redeem=%d %v", st, body)
	}

	// A fresh SSO mints a fresh ticket and replaces the web token.
	res2, location2 := fetchSSO()
	if res2.StatusCode != http.StatusFound || location2 == location {
		t.Fatalf("second sso status=%d location=%q first=%q", res2.StatusCode, location2, location)
	}
	if ntfy.tokenCount(aliceUID) != 1 {
		t.Fatalf("web token duplicated after second sso: %d", ntfy.tokenCount(aliceUID))
	}

	rawAudit := auditRaw(t, e)
	if strings.Contains(rawAudit, "secret-ntfy-") {
		t.Fatal("audit leaked the ntfy web token")
	}
	if !strings.Contains(rawAudit, "shared.notify.ntfy.sso") {
		t.Fatalf("ntfy sso audit event missing: %s", rawAudit)
	}
}

func TestSecretURLsMeetModeratorURLUsesFragment(t *testing.T) {
	e := newEnv(t)
	_, backendSrv := newTestMeetService(t)
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)

	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, body, _ := e.do("POST", path, e.ownerToken, map[string]any{
		"title": "Fragment moderator", "password": "room-password-secret", "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create meeting=%d %v", st, body)
	}
	moderatorURL, _ := body["moderatorUrl"].(string)
	if moderatorURL == "" || !strings.Contains(moderatorURL, "#jwt=") {
		t.Fatalf("moderator URL must use fragment #jwt=: %q", moderatorURL)
	}
	if strings.Contains(moderatorURL, "?jwt=") {
		t.Fatalf("moderator URL must not use query ?jwt=: %q", moderatorURL)
	}
	// The guest link must never carry the JWT.
	joinURL, _ := body["joinUrl"].(string)
	if strings.Contains(joinURL, "jwt=") {
		t.Fatalf("guest join link leaked the JWT: %q", joinURL)
	}
}

func TestSecretURLsMeetRevokeDeletesPasswordAndMetadata(t *testing.T) {
	e := newEnv(t)
	_, backendSrv := newTestMeetService(t)
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)
	e.srv.RegisterSharedMeetRoutes()

	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, created, _ := e.do("POST", path, e.ownerToken, map[string]any{
		"title": "Revoked room", "password": "room-password-secret", "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create meeting=%d %v", st, created)
	}
	uid := created["uid"].(string)

	passwordRef := sharedMeetingPasswordRef(uid)
	metadataRef := sharedMeetingMetadataRef(uid)
	if _, err := e.st.GetSecretForTenant(t.Context(), e.ten.UID, passwordRef); err != nil {
		t.Fatalf("password secret missing before revoke: %v", err)
	}
	if _, err := e.st.GetSecretForTenant(t.Context(), e.ten.UID, metadataRef); err != nil {
		t.Fatalf("metadata secret missing before revoke: %v", err)
	}

	if st, _, _ := e.do("DELETE", path+"/"+uid, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("revoke meeting=%d", st)
	}

	if _, err := e.st.GetSecretForTenant(t.Context(), e.ten.UID, passwordRef); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("password secret not deleted after revoke: %v", err)
	}
	if _, err := e.st.GetSecretForTenant(t.Context(), e.ten.UID, metadataRef); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("metadata secret not deleted after revoke: %v", err)
	}
	if _, err := e.st.GetSecretForTenant(t.Context(), e.ten.UID, sharedMeetingRevokedRef(uid)); err != nil {
		t.Fatalf("revocation tombstone missing after revoke: %v", err)
	}
}
