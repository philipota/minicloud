package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/sharedservices"
)

type countingSharedAdapter struct {
	serviceID string
	mu        sync.Mutex
	ensured   int
	reconcile int
}

func (a *countingSharedAdapter) ServiceID() string { return a.serviceID }
func (a *countingSharedAdapter) Ensure(context.Context, sharedservices.Account) error {
	a.mu.Lock()
	a.ensured++
	a.mu.Unlock()
	return nil
}
func (a *countingSharedAdapter) Update(ctx context.Context, account sharedservices.Account) error {
	return a.Ensure(ctx, account)
}
func (a *countingSharedAdapter) Disable(ctx context.Context, account sharedservices.Account) error {
	return a.Ensure(ctx, account)
}
func (a *countingSharedAdapter) Delete(ctx context.Context, account sharedservices.Account) error {
	return a.Ensure(ctx, account)
}
func (a *countingSharedAdapter) Reconcile(context.Context) error {
	a.mu.Lock()
	a.reconcile++
	a.mu.Unlock()
	return nil
}

func TestSharedServicesAdminConfigPersistenceRBACAndResync(t *testing.T) {
	e := newEnv(t)
	e.srv.RegisterSharedServicesAdminRoutes()

	basePath := "/api/v1/tenants/acme/shared-services"
	globalPath := basePath + "/config"
	meetPath := basePath + "/meet/config"

	// Reader can read (settings/read) but cannot change configuration or resync.
	if st, body, _ := e.do("GET", meetPath, e.readerToken, nil, nil); st != 200 || body["enabled"] != true || body["autoProvision"] != true {
		t.Fatalf("reader default config=%d %v", st, body)
	}
	if st, _, _ := e.do("PUT", meetPath, e.readerToken, map[string]any{"enabled": false}, nil); st != 403 {
		t.Fatalf("reader config update=%d", st)
	}
	if st, _, _ := e.do("POST", basePath+"/chat/accounts/resync", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader resync=%d", st)
	}

	// Owner updates one service config; fields round-trip and persist.
	st, updated, _ := e.do("PUT", meetPath, e.ownerToken, map[string]any{
		"enabled": false, "autoProvision": false, "maxParticipants": 15,
		"endpoint": "https://meet.example.test",
	}, nil)
	if st != 200 || updated["enabled"] != false || updated["autoProvision"] != false || updated["maxParticipants"].(float64) != 15 {
		t.Fatalf("owner config update=%d %v", st, updated)
	}
	st, got, _ := e.do("GET", meetPath, e.ownerToken, nil, nil)
	if st != 200 || got["enabled"] != false || got["config"].(map[string]any)["endpoint"] != "https://meet.example.test" {
		t.Fatalf("config get=%d %v", st, got)
	}
	// Global read exposes all configured services.
	st, global, _ := e.do("GET", globalPath, e.ownerToken, nil, nil)
	if st != 200 || global["services"].(map[string]any)["meet"] == nil || global["services"].(map[string]any)["chat"] == nil {
		t.Fatalf("global config=%d %v", st, global)
	}
	// Global update is supported too.
	st, globalUpdated, _ := e.do("PUT", globalPath, e.ownerToken, map[string]any{
		"services": map[string]any{"chat": map[string]any{"defaultQuota": 1024}},
	}, nil)
	if st != 200 || globalUpdated["services"].(map[string]any)["chat"].(map[string]any)["defaultQuota"].(float64) != 1024 {
		t.Fatalf("global config update=%d %v", st, globalUpdated)
	}

	// Secret material is rejected and never echoed into responses or audit.
	secretValue := "must-never-be-stored-or-audited"
	if st, body, _ := e.do("PUT", meetPath, e.ownerToken, map[string]any{"jwtSecret": secretValue}, nil); st != 422 {
		t.Fatalf("secret config update=%d %v", st, body)
	} else if strings.Contains(mustJSON(body), secretValue) {
		t.Fatalf("validation error leaked secret: %v", body)
	}
	if st, body, _ := e.do("PUT", globalPath, e.ownerToken, map[string]any{
		"services": map[string]any{"meet": map[string]any{"password": secretValue}},
	}, nil); st != 422 || strings.Contains(mustJSON(body), secretValue) {
		t.Fatalf("global secret config update=%d %v", st, body)
	}

	// Platform service aliases expose the same persisted configuration.
	st, platformBody, _ := e.do("GET", "/api/v1/platform/services/meet", e.ownerToken, nil, nil)
	if st != 200 || platformBody["id"] != "meet" || platformBody["enabled"] != false || platformBody["name"] != "MiniCloud Meet" {
		t.Fatalf("platform service get=%d %v", st, platformBody)
	}
	if st, body, _ := e.do("PUT", "/api/v1/platform/services/meet", e.ownerToken, map[string]any{"maxParticipants": 16}, nil); st != 200 || body["maxParticipants"].(float64) != 16 {
		t.Fatalf("platform service put=%d %v", st, body)
	}

	// Configuration survives server recreation with the same store.
	srv2, err := New(Config{StateDir: t.TempDir()}, e.srv.deps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv2.Close)
	srv2.RegisterSharedServicesAdminRoutes()
	ts2 := httptest.NewServer(srv2.Handler())
	t.Cleanup(ts2.Close)
	req, _ := http.NewRequest(http.MethodGet, ts2.URL+meetPath, nil)
	req.Header.Set("Authorization", "Bearer "+e.ownerToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("config after restart=%d", res.StatusCode)
	}
	var persisted map[string]any
	if err := json.NewDecoder(res.Body).Decode(&persisted); err != nil {
		t.Fatal(err)
	}
	if persisted["enabled"] != false || persisted["maxParticipants"].(float64) != 16 {
		t.Fatalf("config after restart=%v", persisted)
	}

	// Resynchronisation applies the account lifecycle through configured
	// adapters, is admin-only and audited without secrets.
	adapter := &countingSharedAdapter{serviceID: sharedservices.ServiceChat}
	rt, err := sharedservices.NewRuntime(sharedservices.RuntimeConfig{
		Adapters: map[string]sharedservices.Adapter{sharedservices.ServiceChat: adapter},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.AttachSharedServicesRuntime(rt)
	st, resync, _ := e.do("POST", basePath+"/chat/accounts/resync", e.ownerToken, nil, nil)
	if st != 200 || resync["status"] != "Succeeded" || resync["synced"].(float64) == 0 {
		t.Fatalf("resync=%d %v", st, resync)
	}
	adapter.mu.Lock()
	ensured, reconciled := adapter.ensured, adapter.reconcile
	adapter.mu.Unlock()
	if ensured == 0 || reconciled == 0 {
		t.Fatalf("adapter not called: ensured=%d reconciled=%d", ensured, reconciled)
	}
	// Platform alias triggers the same resync contract.
	st, platformResync, _ := e.do("POST", "/api/v1/platform/services/chat/resync", e.ownerToken, nil, nil)
	if st != 200 || platformResync["status"] != "Succeeded" {
		t.Fatalf("platform resync=%d %v", st, platformResync)
	}
	// Unknown service is rejected cleanly.
	if st, _, _ := e.do("GET", basePath+"/unknown/config", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("unknown service config=%d", st)
	}

	rawAudit := auditRaw(t, e)
	if !strings.Contains(rawAudit, "shared.services.config.update") || !strings.Contains(rawAudit, "shared.services.resync") {
		t.Fatalf("shared services audit events missing: %s", rawAudit)
	}
	if strings.Contains(rawAudit, secretValue) {
		t.Fatalf("audit leaked rejected secret: %s", rawAudit)
	}
}

func TestSharedServicesConfigDeleteAndResyncAliases(t *testing.T) {
	e := newEnv(t)
	e.srv.RegisterSharedServicesAdminRoutes()
	basePath := "/api/v1/tenants/acme/shared-services"

	st, _, _ := e.do("PUT", basePath+"/meet/config", e.ownerToken, map[string]any{
		"enabled": false, "autoProvision": false, "maxParticipants": 15,
	}, nil)
	if st != 200 {
		t.Fatalf("meet config put=%d", st)
	}
	st, _, _ = e.do("PUT", basePath+"/chat/config", e.ownerToken, map[string]any{"defaultQuota": 1024}, nil)
	if st != 200 {
		t.Fatalf("chat config put=%d", st)
	}

	if st, _, _ := e.do("DELETE", basePath+"/meet/config", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader delete config=%d", st)
	}
	if st, _, _ := e.do("DELETE", basePath+"/config", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader delete all config=%d", st)
	}
	if st, _, _ := e.do("DELETE", basePath+"/unknown/config", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("unknown delete config=%d", st)
	}

	st, reset, hdr := e.do("DELETE", basePath+"/meet/config", e.ownerToken, nil, nil)
	if st != 200 || reset["enabled"] != true || reset["autoProvision"] != true || reset["service"] != "meet" {
		t.Fatalf("delete meet config=%d %v", st, reset)
	}
	if ifMatch := hdr.Get("ETag"); ifMatch == "" {
		t.Fatalf("delete meet config missing ETag: %v", hdr)
	}
	if _, present := reset["maxParticipants"]; present {
		t.Fatalf("meet config was not reset to defaults: %v", reset)
	}
	st, chat, _ := e.do("GET", basePath+"/chat/config", e.ownerToken, nil, nil)
	if st != 200 || chat["defaultQuota"].(float64) != 1024 {
		t.Fatalf("delete meet config altered chat=%d %v", st, chat)
	}

	// Global DELETE resets every service while preserving ownership checks.
	st, all, _ := e.do("DELETE", basePath+"/config", e.ownerToken, nil, nil)
	if st != 200 || all["services"].(map[string]any)["meet"] == nil || all["services"].(map[string]any)["chat"] == nil {
		t.Fatalf("delete all config=%d %v", st, all)
	}
	st, chat, _ = e.do("GET", basePath+"/chat/config", e.ownerToken, nil, nil)
	if st != 200 || chat["enabled"] != true || chat["defaultQuota"] != nil {
		t.Fatalf("global delete did not reset chat=%d %v", st, chat)
	}

	// All registered resync/reconcile aliases share the same admin contract.
	adapter := &countingSharedAdapter{serviceID: sharedservices.ServiceChat}
	rt, err := sharedservices.NewRuntime(sharedservices.RuntimeConfig{
		Adapters: map[string]sharedservices.Adapter{sharedservices.ServiceChat: adapter},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.AttachSharedServicesRuntime(rt)
	for _, suffix := range []string{
		"/chat/accounts/resync",
		"/chat/accounts/reconcile",
		"/chat/resync",
		"/chat/reconcile",
	} {
		st, body, _ := e.do("POST", basePath+suffix, e.ownerToken, nil, nil)
		if st != 200 || body["status"] != "Succeeded" || body["service"] != "chat" {
			t.Fatalf("resync alias %s=%d %v", suffix, st, body)
		}
	}
	st, globalResync, _ := e.do("POST", basePath+"/resync", e.ownerToken, nil, nil)
	if st != 200 || globalResync["status"] != "Succeeded" {
		t.Fatalf("global resync=%d %v", st, globalResync)
	}

	rawAudit := auditRaw(t, e)
	if !strings.Contains(rawAudit, "shared.services.config.delete") || !strings.Contains(rawAudit, "shared.services.resync") {
		t.Fatalf("shared config/delete audit events missing: %s", rawAudit)
	}
}
