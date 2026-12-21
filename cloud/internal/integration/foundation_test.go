package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/bootstrap"
)

func post(t *testing.T, url string, body any, token string) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", url, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return res.StatusCode, out
}

func TestFoundationEndToEnd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	res, err := bootstrap.Bootstrap(context.Background(), bootstrap.Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := bootstrap.OpenServer(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	status, setup := post(t, ts.URL+"/api/v1/setup", map[string]any{"token": res.SetupToken, "tenant": "acme", "adminSubject": "alice", "adminEmail": "alice@example.test"}, "")
	if status != 201 {
		t.Fatalf("setup=%d %v", status, setup)
	}
	sp := setup["servicePrincipal"].(map[string]any)
	status, tok := post(t, ts.URL+"/api/v1/auth/token", map[string]string{"clientId": sp["clientId"].(string), "clientSecret": sp["clientSecret"].(string)}, "")
	if status != 200 || tok["access_token"] == "" {
		t.Fatalf("token=%d %v", status, tok)
	}
	access := tok["access_token"].(string)
	status, proj := post(t, ts.URL+"/api/v1/tenants/acme/projects", map[string]string{"name": "prod"}, access)
	if status != 201 {
		t.Fatalf("project=%d %v", status, proj)
	}
	status, openapi := func() (int, map[string]any) {
		res, err := http.Get(ts.URL + "/api/v1/openapi.json")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}()
	if status != 200 || openapi["openapi"] == nil {
		t.Fatalf("openapi=%d %v", status, openapi)
	}
}
