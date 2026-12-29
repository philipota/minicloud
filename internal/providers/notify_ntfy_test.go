package providers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func TestNotifyNtfyDeliveryAndFailure(t *testing.T) {
	var gotPath, gotTitle, gotAuth, gotBody string
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotPath, gotTitle, gotAuth, gotBody = r.URL.Path, r.Header.Get("Title"), r.Header.Get("Authorization"), string(raw)
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	p := &notifyProvider{client: srv.Client()}
	ctx := context.Background()
	r := domain.Resource{UID: "notify-1", TenantUID: "t1", Name: "alerts"}
	_, out, _, err := p.ActionWithParams(ctx, domain.Operation{}, r, "put-channel", map[string]any{
		"name": "mobile", "type": "ntfy", "target": srv.URL + "/homelab",
	})
	if err != nil {
		t.Fatal(err)
	}
	r.Outputs = out
	_, out, _, err = p.ActionWithParams(ctx, domain.Operation{}, r, "publish", map[string]any{
		"channel": "mobile", "title": "Alerte", "message": "hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/homelab" || gotTitle != "Alerte" || gotBody != "hello" || gotAuth != "" {
		t.Fatalf("ntfy request path=%q title=%q body=%q auth=%q", gotPath, gotTitle, gotBody, gotAuth)
	}
	if len(out["messages"].([]any)) != 1 {
		t.Fatalf("message not stored: %+v", out)
	}
	r.Outputs = out
	fail = true
	if _, _, _, err := p.ActionWithParams(ctx, domain.Operation{}, r, "publish", map[string]any{
		"channel": "mobile", "message": "will fail",
	}); err == nil {
		t.Fatal("expected delivery failure")
	}
	if _, _, _, err := p.ActionWithParams(ctx, domain.Operation{}, r, "put-channel", map[string]any{
		"name": "bad", "type": "ntfy", "target": "not-a-url",
	}); err == nil {
		t.Fatal("invalid target accepted")
	}
}

func TestNotifyNtfyTokenSecretFromKeyVault(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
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
	for _, step := range []func() error{
		func() error { return st.CreateTenant(ctx, domain.Tenant{UID: tenUID, Name: "acme"}) },
		func() error {
			return st.CreateProject(ctx, domain.Project{UID: projUID, TenantUID: tenUID, Name: "prod"})
		},
		func() error {
			return st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projUID, Name: "data"})
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	ref := "secret://" + vaultUID + "/ntfy-token"
	if _, err := sec.Put(ctx, tenUID, vaultUID, ref, []byte("tk_test_secret")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: "acme/prod/data/security/keyvault/secrets", Name: "secrets",
		Provider: "security", Type: "keyvault", APIVersion: "v1", Tenant: "acme", TenantUID: tenUID,
		Project: "prod", ProjectUID: projUID, ResourceGroup: "data", GroupUID: groupUID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{}`),
		SecretRefs: map[string]string{"ntfy-token": ref},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	r := domain.Resource{
		UID: "notify-1", TenantUID: tenUID, ProjectUID: projUID, Name: "alerts",
		Outputs: map[string]any{"channels": map[string]any{
			"mobile": map[string]any{"name": "mobile", "type": "ntfy", "target": srv.URL + "/homelab", "tokenSecret": "ntfy-token"},
		}},
	}
	p := &notifyProvider{sec: sec, st: st, client: srv.Client()}
	if _, _, _, err := p.ActionWithParams(ctx, domain.Operation{}, r, "publish", map[string]any{
		"channel": "mobile", "message": "hello",
	}); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer tk_test_secret" {
		t.Fatalf("ntfy auth header=%q", gotAuth)
	}
}

func TestNotifyChannelIdentityFieldsPropagateToMessages(t *testing.T) {
	p := &notifyProvider{}
	ctx := context.Background()
	r := domain.Resource{UID: "notify-identity", TenantUID: "t1"}
	_, out, _, err := p.ActionWithParams(ctx, domain.Operation{}, r, "put-channel", map[string]any{
		"name": "alice-inbox", "type": "inbox", "target": "alice",
		"recipientUid": "user-alice", "audience": []any{"group:users", "user:user-alice"},
	})
	if err != nil {
		t.Fatal(err)
	}
	r.Outputs = out
	channel := out["channels"].(map[string]any)["alice-inbox"].(map[string]any)
	if channel["recipientUid"] != "user-alice" || channel["audience"] != "group:users,user:user-alice" {
		t.Fatalf("channel identity=%v", channel)
	}
	_, out, _, err = p.ActionWithParams(ctx, domain.Operation{}, r, "publish", map[string]any{
		"channel": "alice-inbox", "title": "hi", "message": "hello alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	messages := out["messages"].([]any)
	entry := messages[len(messages)-1].(map[string]any)
	if entry["recipientUid"] != "user-alice" || entry["audience"] != "group:users,user:user-alice" {
		t.Fatalf("message identity=%v", entry)
	}
	// Publication parameters can override channel targeting.
	r.Outputs = out
	_, out, _, err = p.ActionWithParams(ctx, domain.Operation{}, r, "publish", map[string]any{
		"channel": "alice-inbox", "message": "override", "recipientUid": "user-bob", "audience": "all",
	})
	if err != nil {
		t.Fatal(err)
	}
	messages = out["messages"].([]any)
	entry = messages[len(messages)-1].(map[string]any)
	if entry["recipientUid"] != "user-bob" || entry["audience"] != "all" {
		t.Fatalf("message override identity=%v", entry)
	}
	if _, _, _, err := p.ActionWithParams(ctx, domain.Operation{}, r, "publish", map[string]any{
		"message": "bad", "recipientUid": "bad\nvalue",
	}); err == nil {
		t.Fatal("control characters accepted in recipientUid")
	}
}
