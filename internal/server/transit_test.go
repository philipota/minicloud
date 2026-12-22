package server

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

func TestTransitAPIWorkflowRBACAuditRotationAndRewrap(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/tenants/acme/transit"
	if st, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("me=%d", st)
	} else if perms, _ := me["permissions"].(map[string]any); perms["transitRead"] != true || perms["transitWrite"] != true || perms["transitEncrypt"] != true || perms["transitDecrypt"] != true {
		t.Fatalf("owner transit permissions missing: %v", me["permissions"])
	}
	if st, me, _ := e.do("GET", "/api/v1/me", e.readerToken, nil, nil); st != 200 {
		t.Fatalf("reader me=%d", st)
	} else if perms, _ := me["permissions"].(map[string]any); perms["transitRead"] != true || perms["transitWrite"] != false || perms["transitEncrypt"] != false || perms["transitDecrypt"] != false {
		t.Fatalf("reader transit permissions unexpected: %v", me["permissions"])
	}
	if st, _, _ := e.do("GET", base+"/keys", "", nil, nil); st != 401 {
		t.Fatalf("unauth list=%d", st)
	}
	if st, _, _ := e.do("POST", base+"/keys", e.readerToken, map[string]any{"name": "orders"}, nil); st != 403 {
		t.Fatalf("reader create=%d", st)
	}
	st, created, hdr := e.do("POST", base+"/keys", e.ownerToken, map[string]any{"name": "orders", "derived": true}, nil)
	if st != 201 || created["name"] != "orders" || created["type"] != "aes256-gcm96" || created["latestVersion"].(float64) != 1 || hdr.Get("ETag") != `"1"` {
		t.Fatalf("create=%d %v etag=%q", st, created, hdr.Get("ETag"))
	}
	if strings.Contains(strings.ToLower(mustJSON(created)), "expir") {
		t.Fatalf("transit key exposes expiration: %v", created)
	}
	if st, _, _ := e.do("POST", base+"/keys", e.ownerToken, map[string]any{"name": "orders"}, nil); st != 409 {
		t.Fatalf("duplicate create=%d", st)
	}
	if st, _, _ := e.do("POST", base+"/keys", e.ownerToken, map[string]any{"name": "bad", "convergent": true}, nil); st != 422 {
		t.Fatalf("convergent without derived=%d", st)
	}
	plaintext := base64.StdEncoding.EncodeToString([]byte("api-secret-plaintext"))
	contextValue := base64.StdEncoding.EncodeToString([]byte("orders-context"))
	aadValue := base64.StdEncoding.EncodeToString([]byte("orders-aad"))
	st, encrypted, _ := e.do("POST", base+"/encrypt", e.ownerToken, map[string]any{
		"name": "orders", "plaintext": plaintext, "context": contextValue, "associatedData": aadValue,
	}, nil)
	if st != 200 || encrypted["keyVersion"].(float64) != 1 || !strings.HasPrefix(encrypted["ciphertext"].(string), "mc:v1:") {
		t.Fatalf("encrypt=%d %v", st, encrypted)
	}
	ciphertext := encrypted["ciphertext"].(string)
	if strings.Contains(mustJSON(encrypted), "api-secret-plaintext") || strings.Contains(ciphertext, plaintext) {
		t.Fatalf("encrypt response leaked plaintext: %v", encrypted)
	}
	if st, _, _ := e.do("POST", base+"/encrypt", e.readerToken, map[string]any{"name": "orders", "plaintext": plaintext, "context": contextValue}, nil); st != 403 {
		t.Fatalf("reader encrypt=%d", st)
	}
	if st, list, _ := e.do("GET", base+"/keys", e.readerToken, nil, nil); st != 200 || len(list["items"].([]any)) != 1 {
		t.Fatalf("reader list=%d %v", st, list)
	}
	if st, _, _ := e.do("POST", base+"/decrypt", e.readerToken, map[string]any{"name": "orders", "ciphertext": ciphertext, "context": contextValue, "associatedData": aadValue}, nil); st != 403 {
		t.Fatalf("reader decrypt=%d", st)
	}
	st, decrypted, _ := e.do("POST", base+"/decrypt", e.ownerToken, map[string]any{
		"name": "orders", "ciphertext": ciphertext, "context": contextValue, "associatedData": aadValue,
	}, nil)
	if st != 200 || decrypted["plaintext"] != plaintext || decrypted["keyVersion"].(float64) != 1 {
		t.Fatalf("decrypt=%d %v", st, decrypted)
	}
	if st, _, _ := e.do("POST", base+"/decrypt", e.ownerToken, map[string]any{
		"name": "orders", "ciphertext": ciphertext, "context": contextValue, "associatedData": base64.StdEncoding.EncodeToString([]byte("wrong")),
	}, nil); st != 400 {
		t.Fatalf("wrong AAD decrypt=%d", st)
	}
	// Rotate with optimistic concurrency and rewrap old ciphertext.
	if st, _, _ := e.do("POST", base+"/keys/orders/rotate", e.ownerToken, nil, map[string]string{"If-Match": `"9"`}); st != 409 {
		t.Fatalf("stale rotate=%d", st)
	}
	st, rotated, hdr := e.do("POST", base+"/keys/orders/rotate", e.ownerToken, map[string]any{"minEncryptionVersion": 1}, map[string]string{"If-Match": `"1"`})
	if st != 200 || rotated["latestVersion"].(float64) != 2 || hdr.Get("ETag") != `"2"` {
		t.Fatalf("rotate=%d %v etag=%q", st, rotated, hdr.Get("ETag"))
	}
	st, encrypted2, _ := e.do("POST", base+"/encrypt", e.ownerToken, map[string]any{
		"name": "orders", "plaintext": plaintext, "context": contextValue, "associatedData": aadValue,
	}, nil)
	if st != 200 || encrypted2["keyVersion"].(float64) != 2 || !strings.HasPrefix(encrypted2["ciphertext"].(string), "mc:v2:") {
		t.Fatalf("encrypt v2=%d %v", st, encrypted2)
	}
	st, rewrapped, _ := e.do("POST", base+"/rewrap", e.ownerToken, map[string]any{
		"name": "orders", "ciphertext": ciphertext, "context": contextValue, "associatedData": aadValue,
	}, nil)
	if st != 200 || rewrapped["keyVersion"].(float64) != 2 || !strings.HasPrefix(rewrapped["ciphertext"].(string), "mc:v2:") {
		t.Fatalf("rewrap=%d %v", st, rewrapped)
	}
	st, decryptedRewrap, _ := e.do("POST", base+"/decrypt", e.ownerToken, map[string]any{
		"name": "orders", "ciphertext": rewrapped["ciphertext"], "context": contextValue, "associatedData": aadValue,
	}, nil)
	if st != 200 || decryptedRewrap["plaintext"] != plaintext {
		t.Fatalf("decrypt rewrapped=%d %v", st, decryptedRewrap)
	}
	st, detail, _ := e.do("GET", base+"/keys/orders", e.readerToken, nil, nil)
	if st != 200 || detail["latestVersion"].(float64) != 2 || len(detail["versions"].([]any)) != 2 || strings.Contains(mustJSON(detail), "api-secret") {
		t.Fatalf("detail=%d %v", st, detail)
	}
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	foundEncrypt, foundDecrypt := false, false
	for _, ev := range events {
		if strings.HasPrefix(ev.Action, "transit.") {
			details := mustJSON(ev.Details)
			if strings.Contains(details, "api-secret-plaintext") || strings.Contains(details, ciphertext) || strings.Contains(details, plaintext) {
				t.Fatalf("audit leaked transit payload: %+v", ev)
			}
		}
		if ev.Action == "transit.encrypt" {
			foundEncrypt = true
		}
		if ev.Action == "transit.decrypt" {
			foundDecrypt = true
		}
	}
	if !foundEncrypt || !foundDecrypt {
		t.Fatalf("missing transit audit events: encrypt=%v decrypt=%v", foundEncrypt, foundDecrypt)
	}
	if st, _, _ := e.do("DELETE", base+"/keys/orders", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader delete=%d", st)
	}
	if st, _, _ := e.do("DELETE", base+"/keys/orders", e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete=%d", st)
	}
	if st, _, _ := e.do("POST", base+"/decrypt", e.ownerToken, map[string]any{
		"name": "orders", "ciphertext": ciphertext, "context": contextValue, "associatedData": aadValue,
	}, nil); st != 404 {
		t.Fatalf("decrypt after delete=%d", st)
	}
}
