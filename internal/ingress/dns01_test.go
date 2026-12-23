package ingress

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mholt/acmez/v3/acme"
	"github.com/philipota/minicloud/internal/ddns"
)

func TestOVHDNS01SolverPresentWaitCleanup(t *testing.T) {
	var mu sync.Mutex
	txtRecords := map[int64]string{}
	nextID := int64(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		path := r.URL.Path
		switch {
		case r.Method == http.MethodGet && strings.Contains(path, "/record"):
			sub := r.URL.Query().Get("subDomain")
			list := []map[string]any{}
			if ftype := r.URL.Query().Get("fieldType"); ftype == "TXT" {
				for id, val := range txtRecords {
					list = append(list, map[string]any{"id": id, "target": val, "ttl": 60, "subDomain": sub, "fieldType": "TXT"})
				}
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/record"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := nextID
			nextID++
			txtRecords[id] = body["target"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id})
		case r.Method == http.MethodDelete && strings.Contains(path, "/record/"):
			var id int64
			_, _ = fmtSscanTest(strings.TrimPrefix(path[strings.LastIndex(path, "/")+1:], ""), &id)
			delete(txtRecords, id)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/refresh"):
			_, _ = w.Write([]byte("null"))
		default:
			t.Errorf("unexpected OVH request %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	api := &ddns.OVHAPI{Endpoint: srv.URL, ApplicationKey: "k", ApplicationSecret: "s", ConsumerKey: "c", Zone: "example.test"}
	solver := &DNS01Solver{Provider: api, PropagationWait: time.Second, PropagationPoll: 10 * time.Millisecond}
	challenge := acme.Challenge{
		Type: "dns-01", Identifier: acme.Identifier{Type: "dns", Value: "app.example.test"},
		Token: "tok", KeyAuthorization: "tok.thumbprint",
	}
	if err := solver.Present(context.Background(), challenge); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(txtRecords) != 1 {
		t.Fatalf("txt records=%v", txtRecords)
	}
	mu.Unlock()
	solver.LookupTXT = func(ctx context.Context, name string) ([]string, error) {
		if name != "_acme-challenge.app.example.test" {
			t.Fatalf("lookup name=%q", name)
		}
		return []string{challenge.DNS01KeyAuthorization()}, nil
	}
	if err := solver.Wait(context.Background(), challenge); err != nil {
		t.Fatal(err)
	}
	if err := solver.CleanUp(context.Background(), challenge); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(txtRecords) != 0 {
		t.Fatalf("txt records not cleaned: %v", txtRecords)
	}
}

func fmtSscanTest(s string, dst *int64) (int, error) {
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, nil
		}
		n = n*10 + int64(c-'0')
	}
	*dst = n
	return 1, nil
}
