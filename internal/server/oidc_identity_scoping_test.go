package server

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"testing"
)

func oidcPortalLoginForTenant(t *testing.T, baseURL, tenant string) int {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	target := baseURL + "/auth/login"
	if tenant != "" {
		target += "?tenant=" + url.QueryEscape(tenant)
	}
	res, err := client.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res.StatusCode
}

func TestExternalOIDCScopesIdentityByTenantAndRequiresTenantIfAmbiguous(t *testing.T) {
	e := newEnv(t)
	fake := newFakeOIDC(t)
	if st, body, _ := e.do("PUT", "/api/v1/settings/identity", e.ownerToken, map[string]string{
		"issuer": fake.server.URL, "clientId": "portal", "clientSecret": "top-secret",
	}, nil); st != 200 {
		t.Fatalf("settings identity=%d %v", st, body)
	}
	tenB, _ := createSecondTenantOwner(t, e, "globex")
	fake.set("shared-sub", "shared@example.test", "Shared User")

	if st := oidcPortalLoginForTenant(t, e.ts.URL, "acme"); st != 200 {
		t.Fatalf("login tenant acme=%d", st)
	}
	if st := oidcPortalLoginForTenant(t, e.ts.URL, "globex"); st != 200 {
		t.Fatalf("login tenant globex=%d", st)
	}
	if st := oidcPortalLoginForTenant(t, e.ts.URL, ""); st != http.StatusBadRequest {
		t.Fatalf("ambiguous tenant login=%d, want 400", st)
	}
	ctx := context.Background()
	userA, err := e.st.FindUserByExternalIdentity(ctx, e.ten.UID, fake.server.URL, "shared-sub")
	if err != nil {
		t.Fatal(err)
	}
	userB, err := e.st.FindUserByExternalIdentity(ctx, tenB.UID, fake.server.URL, "shared-sub")
	if err != nil {
		t.Fatal(err)
	}
	if userA.UID == userB.UID || userA.TenantUID != e.ten.UID || userB.TenantUID != tenB.UID {
		t.Fatalf("external identity collided across tenants: A=%+v B=%+v", userA, userB)
	}
}

func TestExternalOIDCEmailLinkDoesNotRebindLinkedIdentity(t *testing.T) {
	e := newEnv(t)
	fake := newFakeOIDC(t)
	if st, body, _ := e.do("PUT", "/api/v1/settings/identity", e.ownerToken, map[string]string{
		"issuer": fake.server.URL, "clientId": "portal", "clientSecret": "top-secret",
	}, nil); st != 200 {
		t.Fatalf("settings identity=%d %v", st, body)
	}
	fake.set("sub-a", "shared@example.test", "User A")
	if st := oidcPortalLoginForTenant(t, e.ts.URL, ""); st != 200 {
		t.Fatalf("first federated login=%d", st)
	}
	ctx := context.Background()
	userA, err := e.st.FindUserByExternalIdentity(ctx, e.ten.UID, fake.server.URL, "sub-a")
	if err != nil {
		t.Fatal(err)
	}
	fake.set("sub-b", "shared@example.test", "User B")
	if st := oidcPortalLoginForTenant(t, e.ts.URL, ""); st != http.StatusConflict {
		t.Fatalf("second federated login with same email=%d, want 409", st)
	}
	if _, err := e.st.FindUserByExternalIdentity(ctx, e.ten.UID, fake.server.URL, "sub-b"); err == nil {
		t.Fatal("second external subject was linked to existing account")
	}
	got, err := e.st.GetPrincipal(ctx, userA.UID)
	if err != nil || got.ExternalIssuer != fake.server.URL || got.ExternalSubject != "sub-a" {
		t.Fatalf("existing external binding overwritten: %+v err=%v", got, err)
	}
}
