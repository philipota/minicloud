package pipelines

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMatchProtectionPattern(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		name    string
		want    bool
	}{
		{"v*", "v1.2.3", true},
		{"v*", "main", false},
		{"release/*", "release/1.0", true},
		{"^v[0-9]+\\.[0-9]+$", "v12.3", true},
		{"^v[0-9]+$", "v12.x", false},
		{"", "main", false},
	} {
		if got := matchProtectionPattern(tc.pattern, tc.name); got != tc.want {
			t.Fatalf("pattern %q ref %q = %v want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
}

func TestForgejoRepoReaderIsRefProtected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "root" || pass != "pw" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/repos/acme/app/tag_protections":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"name_pattern": "v*"}})
		case "/api/v1/repos/acme/app/branch_protections":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"rule_name": "main"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	reader := &ForgejoRepoReader{BaseURL: server.URL, Username: "root", Password: "pw", HTTPClient: server.Client()}
	for ref, want := range map[string]bool{
		"refs/tags/v1.2.0": true,
		"refs/tags/other":  false,
		"refs/heads/main":  true,
		"refs/heads/dev":   false,
	} {
		got, err := reader.IsRefProtected(context.Background(), "acme/app", ref)
		if err != nil || got != want {
			t.Fatalf("ref %s protected=%v want %v err=%v", ref, got, want, err)
		}
	}
}
