package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProviderGenericResourceSpecObjectValidation(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_resource"]
	if res == nil {
		t.Fatal("missing minicloud_resource")
	}
	validate := res.Schema["spec"].ValidateFunc
	if validate == nil {
		t.Fatal("minicloud_resource.spec missing ValidateFunc")
	}
	if _, errs := validate(`{"storageGb":10,"files":{"index.html":"ok"}}`, "spec"); len(errs) != 0 {
		t.Fatalf("valid object spec rejected: %v", errs)
	}
	for _, invalid := range []string{`[1,2]`, `"string"`, `null`, `not-json`} {
		if _, errs := validate(invalid, "spec"); len(errs) == 0 {
			t.Fatalf("non-object or invalid spec accepted: %s", invalid)
		}
	}
}

func TestProviderSchemaAndClientLifecycle(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"minicloud_project", "minicloud_resource_group", "minicloud_resource", "minicloud_role_assignment", "minicloud_service_principal", "minicloud_group", "minicloud_role"} {
		if p.ResourcesMap[name] == nil {
			t.Fatalf("missing resource %s", name)
		}
	}
	var tokenCalls int32
	var lastAuth string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/auth/token", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&tokenCalls, 1)
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["clientId"] != "sp_1" || body["clientSecret"] != "secret" {
			http.Error(w, `{"error":{"code":"invalid_client","message":"bad"}}`, 401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-1", "expires_in": 3600})
	})
	mux.HandleFunc("/api/v1/tenants/acme/projects", func(w http.ResponseWriter, r *http.Request) {
		lastAuth = r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]string{"uid": "prj-1", "name": "prod"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]string{{"uid": "prj-1", "name": "prod"}}})
	})
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			_ = json.NewEncoder(w).Encode(map[string]any{"resource": map[string]any{"uid": "res-1", "name": "orders", "etag": "2"}, "operation": map[string]any{"uid": "op-1", "status": "Pending"}})
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "res-1", "name": "orders", "etag": "2", "status": map[string]any{"provisioningState": "Succeeded"}, "outputs": map[string]any{"port": 5432}, "secretRefs": map[string]any{"password": "secret://x"}})
		case http.MethodDelete:
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op-2", "status": "Pending"})
		}
	})
	mux.HandleFunc("/api/v1/operations/op-1/run", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op-1", "status": "Succeeded"})
	})
	mux.HandleFunc("/api/v1/operations/op-2/run", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op-2", "status": "Succeeded"})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	c, err := NewClient(ts.URL, "", "sp_1", "secret")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	prj, err := c.CreateProject(ctx, "acme", "prod")
	if err != nil || prj.UID != "prj-1" {
		t.Fatalf("project=%+v err=%v", prj, err)
	}
	_, _, err = c.PutResource(ctx, "acme", "prod", "data", "db", "postgresql", "orders", map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.GetResource(ctx, "acme", "prod", "data", "db", "postgresql", "orders")
	if err != nil || got.ETag != "2" || got.Status.ProvisioningState != "Succeeded" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	op, err := c.DeleteResource(ctx, "acme", "prod", "data", "db", "postgresql", "orders", got.ETag)
	if err != nil || op.UID != "op-2" {
		t.Fatalf("op=%+v err=%v", op, err)
	}
	if lastAuth != "Bearer tok-1" {
		t.Fatalf("auth=%q", lastAuth)
	}
	if atomic.LoadInt32(&tokenCalls) != 1 {
		t.Fatalf("token calls=%d", tokenCalls)
	}
	// static token bypass
	c2, _ := NewClient(ts.URL+"/", "static-token", "", "")
	if tok, err := c2.accessToken(ctx); err != nil || !strings.HasPrefix(tok, "static") {
		t.Fatalf("tok=%q err=%v", tok, err)
	}
}
