package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type graphQLTestResponse struct {
	Data   map[string]any `json:"data"`
	Errors []struct {
		Message    string         `json:"message"`
		Extensions map[string]any `json:"extensions"`
	} `json:"errors"`
}

func doGraphQL(t *testing.T, client *http.Client, base, csrf, query string, variables map[string]any) (*http.Response, graphQLTestResponse, string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"query": query, "variables": variables})
	headers := map[string]string{"Content-Type": "application/json"}
	if csrf != "" {
		headers["X-CSRF-Token"] = csrf
	}
	res := mustDo(t, client, "POST", base+"/api/v1/graphql", strings.NewReader(string(payload)), headers)
	body := readAll(t, res)
	var decoded graphQLTestResponse
	_ = json.Unmarshal([]byte(body), &decoded)
	return res, decoded, body
}

func TestGraphQLUnifiedAPIAndActionsOnBothAPIs(t *testing.T) {
	p := newTestPortal(t, []string{"admins", "users"}, "alice")
	fakeLLDAP, _ := newFakeLLDAP(t)
	client, err := newDirectoryClient(fakeLLDAP.URL, "admin", "lldap-secret", "")
	if err != nil {
		t.Fatal(err)
	}
	p.srv.directory = client
	admin, csrf := p.adminSession(t)

	res, decoded, body := doGraphQL(t, admin, p.ts.URL, "", `
		query PortalSnapshot {
			identity { provider { name issuer adminGroup passkeysUrl authMethods } user { username isAdmin groups } role groups directory { provider configured } }
			services { total items { id name protected } }
			service(id: "git") { id name unit }
			status { checkedAt items { id status } }
			system { hostname cpu { percent } memory { percent } disks { mount percent } }
			units { unit activeState }
			architecture { width height nodes { id label } edges { from to } }
			unitLogs(unit: "forgejo.service", lines: 5) { unit lines }
			directoryUsers { id displayName isAdmin groups { displayName } }
			directoryGroups { id displayName isAdminGroup members { id } }
		}`, nil)
	if res.StatusCode != http.StatusOK || len(decoded.Errors) != 0 {
		t.Fatalf("GraphQL query = %d body=%s", res.StatusCode, body)
	}
	identity, _ := decoded.Data["identity"].(map[string]any)
	provider, _ := identity["provider"].(map[string]any)
	if provider["name"] != "Authelia" || provider["adminGroup"] != "admins" {
		t.Fatalf("identity provider = %+v", provider)
	}
	if identity["role"] != "admin" {
		t.Fatalf("identity role = %+v", identity)
	}
	services, _ := decoded.Data["services"].(map[string]any)
	if services["total"].(float64) != 1 {
		t.Fatalf("services = %+v", services)
	}
	system, _ := decoded.Data["system"].(map[string]any)
	if system["hostname"] != "n100-demo" {
		t.Fatalf("system = %+v", system)
	}
	logs, _ := decoded.Data["unitLogs"].(map[string]any)
	if lines, _ := logs["lines"].([]any); len(lines) == 0 || !strings.Contains(lines[0].(string), "ligne de log 1") {
		t.Fatalf("logs = %+v", logs)
	}
	users, _ := decoded.Data["directoryUsers"].([]any)
	if len(users) != 2 {
		t.Fatalf("directoryUsers = %+v", users)
	}
	groups, _ := decoded.Data["directoryGroups"].([]any)
	if len(groups) != 2 {
		t.Fatalf("directoryGroups = %+v", groups)
	}
	_ = res.Body.Close()

	// GraphQL query depth is bounded before execution.
	deep := "{ " + strings.Repeat("a { ", 12) + "id" + strings.Repeat(" }", 12) + " }"
	res, decoded, body = doGraphQL(t, admin, p.ts.URL, "", deep, nil)
	if res.StatusCode != http.StatusBadRequest || len(decoded.Errors) == 0 ||
		decoded.Errors[0].Extensions["code"] != "invalid_query" || !strings.Contains(decoded.Errors[0].Message, "profondeur") {
		t.Fatalf("GraphQL deep query = %d body=%s", res.StatusCode, body)
	}
	_ = res.Body.Close()

	// Mutation without CSRF is rejected before execution.
	res, decoded, body = doGraphQL(t, admin, p.ts.URL, "", `
		mutation { unitAction(unit: "forgejo.service", action: RESTART) { unit action result ok } }`, nil)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("GraphQL mutation without CSRF = %d body=%s", res.StatusCode, body)
	}
	if len(decoded.Errors) == 0 || decoded.Errors[0].Extensions["code"] != "csrf_failed" {
		t.Fatalf("GraphQL CSRF error = %s", body)
	}
	_ = res.Body.Close()

	// Same action is available via GraphQL mutation and REST endpoint, both
	// audited and executed through the same portal-agent client.
	res, decoded, body = doGraphQL(t, admin, p.ts.URL, csrf, `
		mutation RestartGit($unit: String!) {
			unitAction(unit: $unit, action: RESTART, force: false) { unit action force result ok }
		}`, map[string]any{"unit": "forgejo.service"})
	if res.StatusCode != http.StatusOK || len(decoded.Errors) != 0 {
		t.Fatalf("GraphQL mutation = %d body=%s", res.StatusCode, body)
	}
	action := decoded.Data["unitAction"].(map[string]any)
	if action["unit"] != "forgejo.service" || action["action"] != "restart" || action["result"] != "done" || action["ok"] != true {
		t.Fatalf("GraphQL action = %+v", action)
	}
	_ = res.Body.Close()

	res = mustDo(t, admin, "POST", p.ts.URL+"/api/v1/units/forgejo.service/action",
		strings.NewReader(`{"action":"stop","force":true}`),
		map[string]string{"Content-Type": "application/json", "X-CSRF-Token": csrf})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("REST action = %d body=%s", res.StatusCode, readAll(t, res))
	}
	_ = res.Body.Close()
	p.agent.mu.Lock()
	actions := append([]string(nil), p.agent.actions...)
	p.agent.mu.Unlock()
	if len(actions) != 2 || actions[0] != "forgejo.service:restart:false" || actions[1] != "forgejo.service:stop:true" {
		t.Fatalf("actions mirrored on REST and GraphQL = %v", actions)
	}

	// Viewer: identity read works, admin-only GraphQL fields and mutations fail.
	viewerSess, viewerToken, err := p.srv.sessions.create(User{Username: "bob", Groups: []string{"users"}})
	if err != nil {
		t.Fatal(err)
	}
	viewer := &http.Client{}
	viewerReq := func(query, csrf string) (*http.Response, graphQLTestResponse, string) {
		payload, _ := json.Marshal(map[string]any{"query": query})
		req, _ := http.NewRequest("POST", p.ts.URL+"/api/v1/graphql", strings.NewReader(string(payload)))
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: viewerToken})
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		res := mustDoClient(t, viewer, req)
		body := readAll(t, res)
		var out graphQLTestResponse
		_ = json.Unmarshal([]byte(body), &out)
		return res, out, body
	}
	res, decoded, body = viewerReq(`{ identity { role } }`, "")
	if res.StatusCode != http.StatusOK || decoded.Data["identity"].(map[string]any)["role"] != "viewer" {
		t.Fatalf("viewer identity = %d body=%s", res.StatusCode, body)
	}
	_ = res.Body.Close()
	res, decoded, body = viewerReq(`{ directoryUsers { id } }`, "")
	if res.StatusCode != http.StatusOK || len(decoded.Errors) == 0 || !strings.Contains(decoded.Errors[0].Message, "administrateur") {
		t.Fatalf("viewer directoryUsers = %d body=%s", res.StatusCode, body)
	}
	_ = res.Body.Close()
	res, decoded, body = viewerReq(`mutation { unitAction(unit: "forgejo.service", action: STOP) { result } }`, viewerSess.CSRF)
	if res.StatusCode != http.StatusOK || len(decoded.Errors) == 0 || !strings.Contains(decoded.Errors[0].Message, "administrateur") {
		t.Fatalf("viewer mutation = %d body=%s", res.StatusCode, body)
	}
	_ = res.Body.Close()

	// Unauthenticated GraphQL is rejected with 401.
	res, decoded, body = doGraphQL(t, &http.Client{}, p.ts.URL, "", `{ identity { role } }`, nil)
	if res.StatusCode != http.StatusUnauthorized || len(decoded.Errors) == 0 || decoded.Errors[0].Extensions["code"] != "unauthorized" {
		t.Fatalf("unauthenticated GraphQL = %d body=%s", res.StatusCode, body)
	}
	_ = res.Body.Close()
}
