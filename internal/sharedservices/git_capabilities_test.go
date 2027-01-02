package sharedservices

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGitAdapterCapabilities(t *testing.T) {
	var secretValue string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer bridge-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/actions":
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": false})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/runners":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 9, "uuid": "uuid-9", "token": "runner-value"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/runners/9":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/runners/10":
			http.NotFound(w, r)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/acme/app/releases/latest":
			if r.URL.Query().Get("asset") != "release.json" {
				http.Error(w, "bad asset", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tag": "v1.0.0", "contentBase64": base64.StdEncoding.EncodeToString([]byte(`{"tag":"v1.0.0"}`))})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/repos/acme/app/secrets/REGISTRY_TOKEN":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			secretValue = body["value"]
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/v1/actions-missing":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter, err := NewGitAdapter(GitConfig{HTTP: HTTPOptions{BaseURL: server.URL, BearerToken: "bridge-token", Client: server.Client()}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	enabled, err := adapter.ActionsEnabled(ctx)
	if err != nil || enabled {
		t.Fatalf("enabled=%v err=%v", enabled, err)
	}
	reg, err := adapter.RegisterRunner(ctx, "runner-1", "desc", false)
	if err != nil || reg.ID != 9 || reg.UUID != "uuid-9" || reg.Token != "runner-value" {
		t.Fatalf("reg=%+v err=%v", reg, err)
	}
	if err := adapter.DeleteRunner(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if err := adapter.DeleteRunner(ctx, 10); err != nil {
		t.Fatalf("delete 404 must be idempotent: %v", err)
	}
	tag, content, err := adapter.LatestReleaseAsset(ctx, "acme/app", "release.json")
	if err != nil || tag != "v1.0.0" || !strings.Contains(string(content), "v1.0.0") {
		t.Fatalf("tag=%q content=%q err=%v", tag, content, err)
	}
	if err := adapter.PutRepoSecret(ctx, "acme/app", "REGISTRY_TOKEN", "value-1"); err != nil || secretValue != "value-1" {
		t.Fatalf("put secret err=%v value=%q", err, secretValue)
	}
}

func TestGitAdapterCapabilityNotSupported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer server.Close()
	adapter, err := NewGitAdapter(GitConfig{HTTP: HTTPOptions{BaseURL: server.URL, Client: server.Client()}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.ActionsEnabled(context.Background()); !errors.Is(err, ErrCapabilityNotSupported) {
		t.Fatalf("err=%v want ErrCapabilityNotSupported", err)
	}
}
