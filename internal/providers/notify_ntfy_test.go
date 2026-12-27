package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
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
