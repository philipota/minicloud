package audit

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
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
