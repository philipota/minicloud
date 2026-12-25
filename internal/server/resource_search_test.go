package server

import (
	"strings"
	"testing"
)

func TestTenantResourcesSearchByUUIDNameTypeAndDetailActivity(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/"
	create := func(name string) (string, map[string]any) {
		st, body, _ := e.do("PUT", base+name, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small", "tags": map[string]string{"team": "platform"}}, nil)
		if st != 202 {
			t.Fatalf("put %s=%d %v", name, st, body)
		}
		op := body["operation"].(map[string]any)
		if out := e.runOperationAndWait(op["uid"].(string)); out["status"] != "Succeeded" {
			t.Fatalf("run %s=%v", name, out)
		}
		res := body["resource"].(map[string]any)
		return res["uid"].(string), res
	}
	uid1, res1 := create("orders")
	uid2, _ := create("billing")
	_ = res1
	st, list, _ := e.do("GET", "/api/v1/tenants/acme/resources", e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 2 {
		t.Fatalf("list=%d %v", st, list)
	}
	// search by UUID substring
	st, byID, _ := e.do("GET", "/api/v1/tenants/acme/resources?q="+uid1, e.ownerToken, nil, nil)
	if st != 200 || len(byID["items"].([]any)) != 1 || byID["items"].([]any)[0].(map[string]any)["name"] != "orders" {
		t.Fatalf("by id=%d %v", st, byID)
	}
	// search by name
	st, byName, _ := e.do("GET", "/api/v1/tenants/acme/resources?q=billing", e.ownerToken, nil, nil)
	if st != 200 || len(byName["items"].([]any)) != 1 || byName["items"].([]any)[0].(map[string]any)["uid"] != uid2 {
		t.Fatalf("by name=%d %v", st, byName)
	}
	// filter by type
	st, byType, _ := e.do("GET", "/api/v1/tenants/acme/resources?type=db/postgresql", e.ownerToken, nil, nil)
	if st != 200 || len(byType["items"].([]any)) != 2 {
		t.Fatalf("by type=%d %v", st, byType)
	}
	st, none, _ := e.do("GET", "/api/v1/tenants/acme/resources?type=sql/mysql", e.ownerToken, nil, nil)
	if st != 200 || len(none["items"].([]any)) != 0 {
		t.Fatalf("unknown type=%d %v", st, none)
	}
	// detail + activity
	st, detail, _ := e.do("GET", "/api/v1/tenants/acme/resources/"+uid1, e.ownerToken, nil, nil)
	if st != 200 || detail["name"] != "orders" || detail["uid"] != uid1 {
		t.Fatalf("detail=%d %v", st, detail)
	}
	st, activity, _ := e.do("GET", "/api/v1/tenants/acme/resources/"+uid1+"/activity", e.ownerToken, nil, nil)
	if st != 200 || len(activity["operations"].([]any)) == 0 {
		t.Fatalf("activity=%d %v", st, activity)
	}
	if len(activity["audit"].([]any)) == 0 {
		t.Fatalf("audit missing: %v", activity)
	}
	// unknown tenant or UID
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/resources/00000000-0000-7000-8000-000000000000", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("unknown=%d %v", st, body)
	}
	if strings.TrimSpace(uid1) == "" {
		t.Fatal("empty uid")
	}
}
