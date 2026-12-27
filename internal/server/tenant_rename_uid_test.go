package server

import (
	"strings"
	"testing"
)

func TestTenantRenameKeepsCanonicalUIDURLs(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.ar-philipot.fr"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "ar-philipot.fr")
	tenantUID := e.ten.UID
	uidPath := "/identity/" + tenantUID + "/v1"

	discovery := func(path string) map[string]any {
		t.Helper()
		st, body, _ := e.do("GET", path+"/.well-known/openid-configuration", "", nil, nil)
		if st != 200 {
			t.Fatalf("discovery %s=%d %v", path, st, body)
		}
		return body
	}
	before := discovery(uidPath)
	wantIssuer := "https://minicloud.ar-philipot.fr" + uidPath
	if before["issuer"] != wantIssuer {
		t.Fatalf("issuer=%v want %s", before["issuer"], wantIssuer)
	}
	if !strings.Contains(before["token_endpoint"].(string), uidPath+"/token") {
		t.Fatalf("token_endpoint=%v want UID path", before["token_endpoint"])
	}

	_, servicesBefore, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	chatBefore := platformServiceItem(t, servicesBefore, "chat")
	wantAlternative := "https://chat." + tenantUID + ".ar-philipot.fr"
	if got := stringList(chatBefore["alternativeEndpoints"]); len(got) != 1 || got[0] != wantAlternative {
		t.Fatalf("chat alternativeEndpoints=%v want [%s]", got, wantAlternative)
	}

	// Reader cannot rename.
	if st, _, _ := e.do("PATCH", "/api/v1/tenants/"+tenantUID, e.readerToken, map[string]any{"name": "maison"}, nil); st != 403 {
		t.Fatalf("reader tenant rename=%d", st)
	}
	st, renamed, _ := e.do("PATCH", "/api/v1/tenants/"+tenantUID, e.ownerToken, map[string]any{"name": "maison"}, nil)
	if st != 200 || renamed["uid"] != tenantUID || renamed["name"] != "maison" {
		t.Fatalf("tenant rename=%d %v", st, renamed)
	}

	after := discovery(uidPath)
	if after["issuer"] != before["issuer"] || after["token_endpoint"] != before["token_endpoint"] {
		t.Fatalf("issuer/endpoints changed after rename: before=%v after=%v", before, after)
	}
	_, servicesAfter, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	chatAfter := platformServiceItem(t, servicesAfter, "chat")
	if got := stringList(chatAfter["alternativeEndpoints"]); len(got) != 1 || got[0] != wantAlternative {
		t.Fatalf("chat alternativeEndpoints after rename=%v want [%s]", got, wantAlternative)
	}
}
