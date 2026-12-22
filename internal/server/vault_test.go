package server

import (
	"context"
	"strings"
	"testing"
)

func TestVaultAPIWorkflowRBACAuditAndConcurrency(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/tenants/acme/vault/sets"
	if st, _, _ := e.do("GET", base, "", nil, nil); st != 401 {
		t.Fatalf("unauth list=%d", st)
	}
	if st, body, _ := e.do("GET", base, e.readerToken, nil, nil); st != 200 || len(body["items"].([]any)) != 0 {
		t.Fatalf("reader list=%d %v", st, body)
	}
	if st, _, _ := e.do("POST", base, e.readerToken, map[string]any{"name": "nope", "entries": map[string]string{"k": "v"}}, nil); st != 403 {
		t.Fatalf("reader create=%d", st)
	}
	st, created, hdr := e.do("POST", base, e.ownerToken, map[string]any{
		"name": "GitHub", "entries": map[string]string{"username": "alice", "password": "super-secret"},
	}, nil)
	if st != 201 {
		t.Fatalf("owner create=%d %v", st, created)
	}
	if created["name"] != "GitHub" || created["entryCount"].(float64) != 2 || created["keyVersion"].(float64) != 1 || created["version"].(float64) != 1 || hdr.Get("ETag") != `"1"` {
		t.Fatalf("created=%v etag=%q", created, hdr.Get("ETag"))
	}
	if strings.Contains(mustJSON(created), "super-secret") || created["entries"] != nil {
		t.Fatalf("create leaked entries: %v", created)
	}
	uid := created["uid"].(string)
	setPath := base + "/" + uid

	st, got, hdr := e.do("GET", setPath, e.readerToken, nil, nil)
	if st != 200 || got["name"] != "GitHub" || hdr.Get("ETag") != `"1"` || strings.Contains(mustJSON(got), "super-secret") {
		t.Fatalf("reader get=%d %v etag=%q", st, got, hdr.Get("ETag"))
	}
	if st, _, _ := e.do("POST", setPath+"/reveal", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader reveal=%d", st)
	}
	st, revealed, _ := e.do("POST", setPath+"/reveal", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("owner reveal=%d %v", st, revealed)
	}
	entries, _ := revealed["entries"].(map[string]any)
	if entries["username"] != "alice" || entries["password"] != "super-secret" {
		t.Fatalf("revealed=%v", revealed)
	}
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	foundReveal := false
	for _, ev := range events {
		if ev.Action == "vault.reveal" && ev.TargetUID == uid {
			foundReveal = true
			if strings.Contains(mustJSON(ev.Details), "super-secret") {
				t.Fatalf("audit leaked vault values: %+v", ev)
			}
		}
	}
	if !foundReveal {
		t.Fatalf("missing vault.reveal audit event: %+v", events)
	}

	st, updated, hdr := e.do("PUT", setPath, e.ownerToken, map[string]any{
		"name": "GitHub Pro", "entries": map[string]string{"password": "rotated-secret"},
	}, map[string]string{"If-Match": `"1"`})
	if st != 200 || updated["name"] != "GitHub Pro" || updated["version"].(float64) != 2 || updated["entryCount"].(float64) != 1 || hdr.Get("ETag") != `"2"` {
		t.Fatalf("update=%d %v etag=%q", st, updated, hdr.Get("ETag"))
	}
	if st, _, _ := e.do("PUT", setPath, e.ownerToken, map[string]any{"name": "Stale"}, map[string]string{"If-Match": `"1"`}); st != 409 {
		t.Fatalf("stale update=%d", st)
	}
	st, rotated, hdr := e.do("POST", setPath+"/rotate", e.ownerToken, nil, map[string]string{"If-Match": `"2"`})
	if st != 200 || rotated["keyVersion"].(float64) != 2 || rotated["version"].(float64) != 3 || hdr.Get("ETag") != `"3"` || rotated["keyFingerprint"] == updated["keyFingerprint"] {
		t.Fatalf("rotate=%d %v etag=%q", st, rotated, hdr.Get("ETag"))
	}
	st, revealed, _ = e.do("POST", setPath+"/reveal", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("reveal after rotate=%d %v", st, revealed)
	}
	entries, _ = revealed["entries"].(map[string]any)
	if entries["password"] != "rotated-secret" || entries["username"] != nil {
		t.Fatalf("revealed after rotate=%v", revealed)
	}
	st, versions, _ := e.do("GET", setPath+"/versions", e.readerToken, nil, nil)
	items, _ := versions["items"].([]any)
	if st != 200 || len(items) != 3 || items[0].(map[string]any)["reason"] != "rotate" || items[2].(map[string]any)["reason"] != "create" {
		t.Fatalf("versions=%d %v", st, versions)
	}
	if st, _, _ := e.do("DELETE", setPath, e.ownerToken, nil, map[string]string{"If-Match": `"2"`}); st != 409 {
		t.Fatalf("stale delete=%d", st)
	}
	if st, _, _ := e.do("DELETE", setPath, e.ownerToken, nil, map[string]string{"If-Match": `"3"`}); st != 204 {
		t.Fatalf("delete=%d", st)
	}
	if st, _, _ := e.do("GET", setPath, e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("get after delete=%d", st)
	}
	if st, _, _ := e.do("POST", base, e.ownerToken, map[string]any{"name": "x", "entries": map[string]string{"k\n": "v"}}, nil); st != 422 {
		t.Fatalf("invalid create=%d", st)
	}
}
