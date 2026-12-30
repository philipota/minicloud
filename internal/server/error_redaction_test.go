package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/sharedservices"
)

func TestSanitizePublicErrorHidesSecret(t *testing.T) {
	sentinel := "super-secret-value-xyz"
	err := errors.New("failed to apply secret: " + sentinel)
	got := sanitizePublicError(err)
	if got == "" {
		t.Fatal("sanitizePublicError returned empty for non-nil error")
	}
	if strings.Contains(got, sentinel) {
		t.Fatalf("sanitizePublicError leaked the sentinel secret: %q", got)
	}
	if sanitizePublicError(nil) != "" {
		t.Fatal("sanitizePublicError(nil) must be empty")
	}
}

func TestActionBodyOverLimitReturns413(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	path := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	if st, body, _ := e.do("PUT", path, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 2}}, nil); st != 202 {
		t.Fatalf("resource put=%d %v", st, body)
	}
	big := map[string]any{"payload": strings.Repeat("x", 70<<10)}
	st, body, _ := e.do("POST", path+"/actions/backup", e.ownerToken, big, nil)
	if st != http.StatusRequestEntityTooLarge {
		t.Fatalf("action body over limit status=%d body=%v", st, body)
	}
}

func TestVPNConfigResponsePrivateKeyAliasMatchesConfig(t *testing.T) {
	env := newVPNTestEnv(t)
	peersPath := env.readerPath
	st, created, _ := env.do("POST", peersPath, env.ownerToken, map[string]any{"name": "canonical"}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, created)
	}
	config, _ := created["config"].(string)
	if !strings.Contains(config, "PrivateKey = ") {
		t.Fatalf("canonical config missing private key: %q", config)
	}
	// The deprecated privateKey alias is served for OpenTofu/CLI compatibility
	// and must match the private key embedded in the canonical config (single
	// source of truth, never a divergent duplicate).
	alias, _ := created["privateKey"].(string)
	if alias != wireGuardPrivateKeyFromConfig(t, config) {
		t.Fatalf("create privateKey alias %q diverges from config", alias)
	}
	peerID := created["id"].(string)
	st, refetched, _ := env.do("GET", peersPath+"/"+peerID+"/config", env.ownerToken, nil, nil)
	if st != 200 || refetched["config"] != config {
		t.Fatalf("refetch=%d %v", st, refetched)
	}
	if refetched["privateKey"] != alias {
		t.Fatalf("refetch privateKey alias %v diverges from create alias %q", refetched["privateKey"], alias)
	}
}

func TestVPNConfigRefetchRequiresPolicy(t *testing.T) {
	env := newVPNTestEnv(t)
	peersPath := env.readerPath
	st, created, _ := env.do("POST", peersPath, env.ownerToken, map[string]any{"name": "policy"}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, created)
	}
	peerID := created["id"].(string)
	// Default policy (none) allows the owner to re-fetch.
	if st, _, _ := env.do("GET", peersPath+"/"+peerID+"/config", env.ownerToken, nil, nil); st != 200 {
		t.Fatalf("refetch before policy=%d", st)
	}
	// A policy hook that denies re-fetch blocks it.
	env.srv.SetSharedVPNConfigPolicy(func(*http.Request, sharedservices.VPNOwner, string) error {
		return errors.New("step-up required")
	})
	if st, body, _ := env.do("GET", peersPath+"/"+peerID+"/config", env.ownerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("refetch with denying policy=%d %v", st, body)
	}
}

func TestOIDCTokenExchangeWritesAuditWithoutTokenValue(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	st, sp, _ := e.do("POST", "/api/v1/tenants/acme/servicePrincipals", e.ownerToken, map[string]string{"name": "audit-client"}, nil)
	if st != 201 {
		t.Fatalf("sp=%d %v", st, sp)
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {sp["clientId"].(string)}, "client_secret": {sp["clientSecret"].(string)}}
	st, tok := postTokenForm(t, e.ts.URL+"/identity/acme/v1/token", form)
	if st != 200 || tok["access_token"] == nil {
		t.Fatalf("client_credentials=%d %v", st, tok)
	}
	accessToken := tok["access_token"].(string)
	rawAudit := auditRaw(t, e)
	if !strings.Contains(rawAudit, "identity.token") {
		t.Fatalf("token issuance audit event missing: %s", rawAudit)
	}
	if strings.Contains(rawAudit, accessToken) {
		t.Fatalf("audit leaked the issued access token: %s", rawAudit)
	}
	// The token UID metadata must survive redaction (it is an identifier, not a
	// secret), while the access token value must never appear.
	events, err := e.srv.deps.Audit.List(context.Background(), e.ten.UID, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		if ev.Action != "identity.token" {
			continue
		}
		found = true
		if uid, ok := ev.Details["tokenUid"].(string); !ok || uid == "" || uid == "[redacted]" {
			t.Fatalf("identity.token event tokenUid not preserved: %v", ev.Details)
		}
	}
	if !found {
		t.Fatalf("identity.token audit event not found in %d events", len(events))
	}
}
