package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func TestNotifyGotifyBootstrapDeliveryAndTokenRecovery(t *testing.T) {
	var mu sync.Mutex
	apps := map[uint]string{}
	currentToken := ""
	getApps := 0
	createApps := 0
	regen := 0
	gotKey, gotTitle, gotMessage := "", "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/application") {
			user, pass, ok := r.BasicAuth()
			if !ok || user != "admin" || pass != "admin-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/application":
			getApps++
			list := []map[string]any{}
			for id, name := range apps {
				list = append(list, map[string]any{"id": id, "name": name})
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodPost && r.URL.Path == "/application":
			createApps++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			currentToken = "gotify-token-1"
			apps[1] = body["name"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": apps[1], "token": currentToken})
		case r.Method == http.MethodPut && r.URL.Path == "/application/1/security":
			regen++
			currentToken = "gotify-token-2"
			_ = json.NewEncoder(w).Encode(map[string]any{"regenerateToken": map[string]any{"token": currentToken}})
		case r.Method == http.MethodPost && r.URL.Path == "/message":
			if r.Header.Get("X-Gotify-Key") != currentToken || currentToken == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotKey = r.Header.Get("X-Gotify-Key")
			gotTitle, _ = body["title"].(string)
			gotMessage, _ = body["message"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	sec, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	tenUID, _ := domain.NewUID()
	projUID, _ := domain.NewUID()
	groupUID, _ := domain.NewUID()
	vaultUID, _ := domain.NewUID()
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tenUID, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: projUID, TenantUID: tenUID, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projUID, Name: "data"})
	ref := "secret://" + vaultUID + "/gotify-admin-password"
	if _, err := sec.Put(ctx, tenUID, vaultUID, ref, []byte("admin-secret")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: "acme/prod/data/security/keyvault/secrets", Name: "secrets",
		Provider: "security", Type: "keyvault", APIVersion: "v1", Tenant: "acme", TenantUID: tenUID,
		Project: "prod", ProjectUID: projUID, ResourceGroup: "data", GroupUID: groupUID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{}`),
		SecretRefs: map[string]string{"gotify-admin-password": ref},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	r := domain.Resource{
		UID: "notify-gotify", TenantUID: tenUID, ProjectUID: projUID, Name: "alerts",
		Outputs: map[string]any{"channels": map[string]any{
			"gotify": map[string]any{
				"name": "gotify", "type": "gotify", "target": srv.URL,
				"tokenSecret": "gotify-token", "adminUser": "admin",
				"adminSecret": "gotify-admin-password", "appName": "minicloud",
			},
		}},
	}
	p := &notifyProvider{sec: sec, st: st, client: srv.Client()}
	_, out, refs, err := p.ActionWithParams(ctx, domain.Operation{}, r, "publish", map[string]any{
		"channel": "gotify", "title": "Alerte", "message": "hello gotify",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "gotify-token-1" || gotTitle != "Alerte" || gotMessage != "hello gotify" {
		t.Fatalf("gotify delivery key=%q title=%q message=%q", gotKey, gotTitle, gotMessage)
	}
	if createApps != 1 || getApps != 1 || regen != 0 {
		t.Fatalf("bootstrap calls get=%d create=%d regen=%d", getApps, createApps, regen)
	}
	if refs["gotify-token"] == "" {
		t.Fatalf("gotify token secret ref missing: %+v", refs)
	}
	r.Outputs = out
	r.SecretRefs = refs

	// A second publish resolves the stored resource secret without bootstrapping.
	if _, out, refs, err = p.ActionWithParams(ctx, domain.Operation{}, r, "publish", map[string]any{
		"channel": "gotify", "message": "second",
	}); err != nil {
		t.Fatal(err)
	}
	if createApps != 1 || getApps != 1 || regen != 0 || gotKey != "gotify-token-1" {
		t.Fatalf("unexpected rebootstrap get=%d create=%d regen=%d key=%q", getApps, createApps, regen, gotKey)
	}
	r.Outputs = out
	r.SecretRefs = refs

	// Invalid/rotated server token triggers one admin regeneration and retry.
	mu.Lock()
	currentToken = "server-only-token"
	mu.Unlock()
	if _, out, refs, err = p.ActionWithParams(ctx, domain.Operation{}, r, "publish", map[string]any{
		"channel": "gotify", "message": "recover",
	}); err != nil {
		t.Fatal(err)
	}
	if getApps != 2 || regen != 1 || gotKey != "gotify-token-2" {
		t.Fatalf("token recovery get=%d regen=%d key=%q", getApps, regen, gotKey)
	}
	r.Outputs = out
	r.SecretRefs = refs
	if plain, err := sec.Reveal(ctx, tenUID, refs["gotify-token"]); err != nil || string(plain) != "gotify-token-2" {
		t.Fatalf("rotated secret=%q err=%v", string(plain), err)
	}
}

func TestNotifyGotifyPutChannelValidation(t *testing.T) {
	p := &notifyProvider{}
	r := domain.Resource{UID: "notify-1", TenantUID: "t1"}
	if _, _, _, err := p.ActionWithParams(context.Background(), domain.Operation{}, r, "put-channel", map[string]any{
		"name": "gotify", "type": "gotify", "target": "https://push.example.test",
	}); err == nil {
		t.Fatal("gotify channel without tokenSecret accepted")
	}
	if _, _, _, err := p.ActionWithParams(context.Background(), domain.Operation{}, r, "put-channel", map[string]any{
		"name": "gotify", "type": "gotify", "target": "https://push.example.test", "tokenSecret": "gotify-token",
		"adminUser": "admin", "adminSecret": "gotify-admin-password", "appName": "minicloud",
	}); err != nil {
		t.Fatal(err)
	}
}
