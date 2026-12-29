package server

import (
	"context"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
)

func TestFormClientCredentialsDecodesURLEncodedBasicAuth(t *testing.T) {
	req := httptest.NewRequest("POST", "/identity/acme/v1/token", nil)
	req.SetBasicAuth(url.QueryEscape("client-id"), url.QueryEscape("secret+value/@"))
	clientID, clientSecret := formClientCredentials(req)
	if clientID != "client-id" || clientSecret != "secret+value/@" {
		t.Fatalf("decoded clientID=%q secret=%q", clientID, clientSecret)
	}
}

func TestAccountPasswordChangeAndPasskeyEndpoints(t *testing.T) {
	e := newEnv(t)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Account User", "email": "account.user@local.test", "password": "initialpass123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, created)
	}
	uid := created["uid"].(string)
	token, _, _ := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)

	st, security, _ := e.do("GET", "/api/v1/me/security", token, nil, nil)
	if st != 200 || security["hasPassword"] != true || security["passkeys"].(float64) != 0 {
		t.Fatalf("security=%d %v", st, security)
	}
	st, body, _ := e.do("POST", "/api/v1/me/password", token, map[string]any{
		"currentPassword": "wrong-password", "newPassword": "newpassword123",
	}, nil)
	if st != 403 {
		t.Fatalf("wrong current password=%d %v", st, body)
	}
	st, body, _ = e.do("POST", "/api/v1/me/password", token, map[string]any{
		"currentPassword": "short", "newPassword": "123",
	}, nil)
	if st != 422 {
		t.Fatalf("short password accepted=%d %v", st, body)
	}
	st, body, _ = e.do("POST", "/api/v1/me/password", token, map[string]any{
		"currentPassword": "initialpass123", "newPassword": "newpassword123",
	}, nil)
	if st != 200 || body["updated"] != true || body["reloginRequired"] != true {
		t.Fatalf("password change=%d %v", st, body)
	}
	user, err := e.st.GetPrincipal(context.Background(), uid)
	if err != nil || !auth.VerifySecret(user.SecretHash, "newpassword123") || auth.VerifySecret(user.SecretHash, "initialpass123") {
		t.Fatalf("password hash not updated: %v", err)
	}

	st, list, _ := e.do("GET", "/api/v1/me/passkeys", token, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 0 {
		t.Fatalf("passkey list=%d %v", st, list)
	}
	st, begin, _ := e.do("POST", "/api/v1/me/passkeys/register/begin", token, map[string]any{"name": "Bitwarden"}, nil)
	if st != 200 || begin["flowToken"] == "" || begin["publicKey"] == nil {
		t.Fatalf("passkey register begin=%d %v", st, begin)
	}
	st, loginBegin, _ := e.do("POST", "/api/v1/auth/passkey/begin", "", map[string]any{}, nil)
	if st != 200 || loginBegin["flowToken"] == "" || loginBegin["publicKey"] == nil {
		t.Fatalf("passkey login begin=%d %v", st, loginBegin)
	}
	st, body, _ = e.do("DELETE", "/api/v1/me/passkeys/unknown", token, nil, nil)
	if st != 404 {
		t.Fatalf("delete unknown passkey=%d %v", st, body)
	}
}
