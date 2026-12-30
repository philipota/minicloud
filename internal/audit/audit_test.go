package audit

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func TestAuditRedactionAndFilter(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open("file:" + filepath.Join(dir, "s.db"))
	defer st.Close()
	ctx := context.Background()
	_ = st.Migrate(ctx)
	l := NewLogger(st)
	e := domain.AuditEvent{TenantUID: "t1", Action: "resources.write", Result: "ok", Details: map[string]any{"password": "hunter2", "nested": map[string]any{"token": "abc", "ok": "yes"}}}
	if err := l.Record(ctx, e); err != nil {
		t.Fatal(err)
	}
	evs, err := l.List(ctx, "t1", "", 10)
	if err != nil || len(evs) != 1 {
		t.Fatalf("evs=%+v err=%v", evs, err)
	}
	raw, _ := json.Marshal(evs[0])
	if strings.Contains(string(raw), "hunter2") || strings.Contains(string(raw), "abc") {
		t.Fatalf("secret leaked: %s", raw)
	}
	if evs[0].UID == "" || evs[0].CreatedAt.IsZero() {
		t.Fatalf("missing metadata: %+v", evs[0])
	}
}

func TestAuditRedactionCoversExtendedSecretKeys(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open("file:" + filepath.Join(dir, "s.db"))
	defer st.Close()
	ctx := context.Background()
	_ = st.Migrate(ctx)
	l := NewLogger(st)

	secret := "sentinel-secret-value"
	details := map[string]any{
		"jwt":           secret,
		"pass":          secret,
		"authorization": secret,
		"cookie":        secret,
		"apiKey":        secret,
		"encryptionKey": secret,
		"privateKey":    secret,
		"secretRef":     secret,
		"nested":        map[string]any{"authorization": secret, "ok": "kept"},
		"kept":          "visible-value",
	}
	e := domain.AuditEvent{TenantUID: "t1", Action: "resources.write", Result: "ok", Details: details}
	if err := l.Record(ctx, e); err != nil {
		t.Fatal(err)
	}
	evs, err := l.List(ctx, "t1", "", 10)
	if err != nil || len(evs) != 1 {
		t.Fatalf("evs=%+v err=%v", evs, err)
	}
	raw, _ := json.Marshal(evs[0])
	if strings.Contains(string(raw), secret) {
		t.Fatalf("extended secret key leaked: %s", raw)
	}
	if !strings.Contains(string(raw), "visible-value") || !strings.Contains(string(raw), "kept") {
		t.Fatalf("non-secret value was redacted: %s", raw)
	}
	got := evs[0].Details
	for _, key := range []string{"jwt", "pass", "authorization", "cookie", "apiKey", "encryptionKey", "privateKey", "secretRef"} {
		if got[key] != "[redacted]" {
			t.Fatalf("key %q not redacted: %v", key, got[key])
		}
	}
	if nested, ok := got["nested"].(map[string]any); !ok || nested["authorization"] != "[redacted]" || nested["ok"] != "kept" {
		t.Fatalf("nested redaction failed: %v", got["nested"])
	}
}

func TestAuditRedactionPreservesTokenMetadataKeys(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open("file:" + filepath.Join(dir, "s.db"))
	defer st.Close()
	ctx := context.Background()
	_ = st.Migrate(ctx)
	l := NewLogger(st)

	secret := "secret-token-value"
	e := domain.AuditEvent{TenantUID: "t1", Action: "identity.token", Result: "Succeeded", Details: map[string]any{
		"tokenUid":    "token-uid-123",
		"tokenType":   "access_token",
		"token":       secret,
		"accessToken": secret,
	}}
	if err := l.Record(ctx, e); err != nil {
		t.Fatal(err)
	}
	evs, err := l.List(ctx, "t1", "", 10)
	if err != nil || len(evs) != 1 {
		t.Fatalf("evs=%+v err=%v", evs, err)
	}
	got := evs[0].Details
	if got["tokenUid"] != "token-uid-123" {
		t.Fatalf("tokenUid metadata was redacted: %v", got["tokenUid"])
	}
	if got["tokenType"] != "access_token" {
		t.Fatalf("tokenType metadata was redacted: %v", got["tokenType"])
	}
	if got["token"] != "[redacted]" || got["accessToken"] != "[redacted]" {
		t.Fatalf("token value was not redacted: %v", got)
	}
	raw, _ := json.Marshal(evs[0])
	if strings.Contains(string(raw), secret) {
		t.Fatalf("token value leaked: %s", raw)
	}
}
