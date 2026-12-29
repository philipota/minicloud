package ingress

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/store"
)

func TestStaticRouteConfigsPreserveStreamingProfileForChat(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	chatWeb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "chat:%s:%s", r.URL.Path, r.Host)
	}))
	defer chatWeb.Close()
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("portal"))
	}))
	defer portal.Close()
	s := New()
	if err := s.SetStaticRouteConfigs(map[string]RouteConfig{
		"minicloud.example.test":      {Target: strings.TrimPrefix(portal.URL, "http://"), Profile: "browser"},
		"chat.minicloud.example.test": {Target: strings.TrimPrefix(chatWeb.URL, "http://"), Profile: "streaming"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := SyncOnce(ctx, st, s); err != nil {
		t.Fatal(err)
	}
	s.mu.RLock()
	chatRoute := s.routes["chat.minicloud.example.test"]
	portalRoute := s.routes["minicloud.example.test"]
	s.mu.RUnlock()
	if chatRoute == nil || chatRoute.profile != "streaming" {
		t.Fatalf("chat static route profile=%+v", chatRoute)
	}
	if portalRoute == nil || portalRoute.profile != "browser" {
		t.Fatalf("portal static route profile=%+v", portalRoute)
	}
	req := httptest.NewRequest(http.MethodPost, "http://chat.minicloud.example.test/http-bind", nil)
	req.Host = "chat.minicloud.example.test"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "chat:/http-bind:chat.minicloud.example.test" {
		t.Fatalf("chat handler=%d %q", rec.Code, rec.Body.String())
	}
}
