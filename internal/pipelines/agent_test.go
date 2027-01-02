package pipelines

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestForgejoAdminClientRegisterAndDeleteRunner(t *testing.T) {
	var deleted string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "admin" || pass != "pw" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/actions/runners":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if payload["name"] != "runner-1" {
				http.Error(w, "bad name", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "uuid": "uuid-7", "token": "runner-token"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/admin/actions/runners/7":
			deleted = "7"
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &ForgejoAdminClient{BaseURL: server.URL, Username: "admin", Password: "pw", HTTPClient: server.Client()}
	reg, err := client.RegisterRunner(context.Background(), "runner-1", "test", false)
	if err != nil || reg.ID != 7 || reg.UUID != "uuid-7" || reg.Token != "runner-token" {
		t.Fatalf("reg=%+v err=%v", reg, err)
	}
	if err := client.DeleteRunner(context.Background(), 7); err != nil || deleted != "7" {
		t.Fatalf("delete err=%v deleted=%q", err, deleted)
	}
	// 404 is idempotent on delete.
	_ = client.DeleteRunner(context.Background(), 999)
}

func TestAgentConfigRenderYAML(t *testing.T) {
	testAgentValue := strings.Repeat("a", 20)
	cfg := AgentConfig{
		InstanceURL: "https://git.home.lab", UUID: "uuid-1", Token: testAgentValue, Name: "runner",
		Labels: []string{"linux", "podman", "paas"}, Capacity: 2, DockerHost: "unix:///run/podman/podman.sock",
	}
	raw, err := cfg.RenderYAML()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"capacity: 2", "- linux", "- podman", "- paas", "url: https://git.home.lab",
		"uuid: uuid-1", "token: " + testAgentValue, "docker_host: unix:///run/podman/podman.sock",
		"privileged: false", "valid_volumes: []", "force_pull: false",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("config missing %q:\n%s", want, raw)
		}
	}
	for _, bad := range []AgentConfig{
		{},
		{InstanceURL: "https://x", UUID: "u", Token: "t", Labels: []string{"bad\nlabel"}},
	} {
		if _, err := bad.RenderYAML(); err == nil {
			t.Fatalf("invalid config accepted: %+v", bad)
		}
	}
}
