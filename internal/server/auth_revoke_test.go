package server

import (
	"net/http"
	"testing"
)

func TestAuthTokenRevokeInvalidatesBearer(t *testing.T) {
	e := newEnv(t)

	status, sp, _ := e.do("POST", "/api/v1/tenants/acme/servicePrincipals", e.ownerToken, map[string]string{"name": "ci-revoke"}, nil)
	if status != http.StatusCreated {
		t.Fatalf("sp create=%d %v", status, sp)
	}
	status, tok, _ := e.do("POST", "/api/v1/auth/token", "", map[string]string{"clientId": sp["clientId"].(string), "clientSecret": sp["clientSecret"].(string)}, nil)
	if status != http.StatusOK || tok["access_token"] == "" {
		t.Fatalf("token=%d %v", status, tok)
	}
	bearer := tok["access_token"].(string)

	// The freshly issued bearer authenticates before revocation.
	if status, _, _ := e.do("GET", "/api/v1/me", bearer, nil, nil); status != http.StatusOK {
		t.Fatalf("pre-revoke me=%d", status)
	}

	// Revoking the bearer invalidates it.
	if status, _, _ := e.do("POST", "/api/v1/auth/token/revoke", bearer, nil, nil); status != http.StatusNoContent {
		t.Fatalf("revoke=%d", status)
	}
	if status, _, _ := e.do("GET", "/api/v1/me", bearer, nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("post-revoke me=%d", status)
	}

	// Revoking an already-invalid token is idempotent and still returns 204.
	if status, _, _ := e.do("POST", "/api/v1/auth/token/revoke", bearer, nil, nil); status != http.StatusNoContent {
		t.Fatalf("re-revoke=%d", status)
	}
}
