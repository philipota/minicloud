package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
)

func TestOperationsAndAuditPaginationCursorAndFilter(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/"
	uids := make([]string, 0, 3)
	for _, name := range []string{"orders", "billing", "search"} {
		st, body, _ := e.do("PUT", base+name, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
		if st != 202 {
			t.Fatalf("put %s=%d %v", name, st, body)
		}
		op := body["operation"].(map[string]any)
		e.runOperationAndWait(op["uid"].(string))
		uids = append(uids, body["resource"].(map[string]any)["uid"].(string))
	}

	// Legacy response shape must stay unchanged when no pagination parameter is sent.
	st, legacy, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/operations", e.ownerToken, nil, nil)
	if st != 200 || len(legacy["items"].([]any)) != 3 {
		t.Fatalf("legacy operations=%d %v", st, legacy)
	}
	if _, exists := legacy["hasMore"]; exists {
		t.Fatalf("legacy operations must not add pagination envelope: %v", legacy)
	}

	// Opt-in pagination with limit/cursor.
	st, page1, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/operations?limit=2", e.ownerToken, nil, nil)
	if st != 200 || len(page1["items"].([]any)) != 2 || page1["hasMore"] != true || page1["total"].(float64) != 3 {
		t.Fatalf("operations page1=%d %v", st, page1)
	}
	cursor, _ := page1["nextCursor"].(string)
	if cursor == "" {
		t.Fatalf("operations missing nextCursor: %v", page1)
	}
	info, _ := page1["page"].(map[string]any)
	if info == nil || info["limit"].(float64) != 2 || info["count"].(float64) != 2 || info["hasMore"] != true {
		t.Fatalf("operations page metadata=%v", page1["page"])
	}
	st, page2, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/operations?limit=2&cursor="+url.QueryEscape(cursor), e.ownerToken, nil, nil)
	if st != 200 || len(page2["items"].([]any)) != 1 || page2["hasMore"] != false || page2["nextCursor"] != nil {
		t.Fatalf("operations page2=%d %v", st, page2)
	}
	first := page1["items"].([]any)[0].(map[string]any)["uid"]
	second := page2["items"].([]any)[0].(map[string]any)["uid"]
	if first == second {
		t.Fatal("cursor pagination returned duplicate operation")
	}

	// Invalid pagination parameters are rejected.
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/operations?limit=nope", e.ownerToken, nil, nil); st != 400 {
		t.Fatalf("invalid limit=%d %v", st, body)
	}
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/operations?cursor=not-a-cursor", e.ownerToken, nil, nil); st != 400 {
		t.Fatalf("invalid cursor=%d %v", st, body)
	}

	// Target filter on operations.
	st, filtered, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/operations?targetUid="+url.QueryEscape(uids[0]), e.ownerToken, nil, nil)
	if st != 200 || len(filtered["items"].([]any)) < 1 {
		t.Fatalf("filtered operations=%d %v", st, filtered)
	}
	for _, raw := range filtered["items"].([]any) {
		if raw.(map[string]any)["targetUid"] != uids[0] {
			t.Fatalf("target filter leaked operation: %v", raw)
		}
	}

	// Audit legacy shape and opt-in pagination + targetUid SQL filter.
	st, auditLegacy, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/audit", e.ownerToken, nil, nil)
	if st != 200 || len(auditLegacy["items"].([]any)) == 0 {
		t.Fatalf("legacy audit=%d %v", st, auditLegacy)
	}
	if _, exists := auditLegacy["hasMore"]; exists {
		t.Fatalf("legacy audit must not add pagination envelope: %v", auditLegacy)
	}
	st, audit1, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/audit?limit=1&targetUid="+url.QueryEscape(uids[0]), e.ownerToken, nil, nil)
	if st != 200 || len(audit1["items"].([]any)) != 1 || audit1["total"].(float64) < 1 {
		t.Fatalf("audit page=%d %v", st, audit1)
	}
	if audit1["items"].([]any)[0].(map[string]any)["targetUid"] != uids[0] {
		t.Fatalf("audit target filter ignored: %v", audit1)
	}
	if total := audit1["total"].(float64); total > 1 {
		ac, _ := audit1["nextCursor"].(string)
		if ac == "" || audit1["hasMore"] != true {
			t.Fatalf("audit pagination missing next cursor: %v", audit1)
		}
		st, audit2, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/audit?limit=1&targetUid="+url.QueryEscape(uids[0])+"&cursor="+url.QueryEscape(ac), e.ownerToken, nil, nil)
		if st != 200 || len(audit2["items"].([]any)) != 1 {
			t.Fatalf("audit page2=%d %v", st, audit2)
		}
		if audit2["items"].([]any)[0].(map[string]any)["uid"] == audit1["items"].([]any)[0].(map[string]any)["uid"] {
			t.Fatal("audit cursor returned duplicate event")
		}
	}
}

func TestResourcesPaginationSummaryAndRBACContext(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	_, projectsBody, _ := e.do("GET", "/api/v1/tenants/acme/projects", e.ownerToken, nil, nil)
	var prodUID string
	for _, item := range projectsBody["items"].([]any) {
		p := item.(map[string]any)
		if p["name"] == "prod" {
			prodUID = p["uid"].(string)
		}
	}
	if prodUID == "" {
		t.Fatalf("missing prod project: %v", projectsBody)
	}
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "other"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/other/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	mk := func(project, name string) string {
		base := "/api/v1/tenants/acme/projects/" + project + "/resourceGroups/data/providers/db/postgresql/"
		st, body, _ := e.do("PUT", base+name, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
		if st != 202 {
			t.Fatalf("put %s/%s=%d %v", project, name, st, body)
		}
		op := body["operation"].(map[string]any)
		e.runOperationAndWait(op["uid"].(string))
		return body["resource"].(map[string]any)["uid"].(string)
	}
	uid1 := mk("prod", "orders")
	uid2 := mk("prod", "billing")
	mk("other", "outside")

	// Legacy list keeps full objects and existing total field.
	st, legacy, _ := e.do("GET", "/api/v1/tenants/acme/resources", e.ownerToken, nil, nil)
	if st != 200 || len(legacy["items"].([]any)) != 3 || legacy["total"].(float64) != 3 {
		t.Fatalf("legacy resources=%d %v", st, legacy)
	}
	if _, exists := legacy["hasMore"]; exists {
		t.Fatalf("legacy resources must not add pagination envelope: %v", legacy)
	}
	if _, exists := legacy["items"].([]any)[0].(map[string]any)["spec"]; !exists {
		t.Fatal("legacy resources should keep spec")
	}

	// summary=true strips spec/outputs/secretRefs.
	st, summary1, _ := e.do("GET", "/api/v1/tenants/acme/resources?limit=2&summary=true", e.ownerToken, nil, nil)
	if st != 200 || len(summary1["items"].([]any)) != 2 || summary1["total"].(float64) != 3 || summary1["hasMore"] != true {
		t.Fatalf("summary page=%d %v", st, summary1)
	}
	item := summary1["items"].([]any)[0].(map[string]any)
	for _, forbidden := range []string{"spec", "outputs", "secretRefs"} {
		if _, exists := item[forbidden]; exists {
			t.Fatalf("summary leaked %q: %v", forbidden, item)
		}
	}
	next, _ := summary1["nextCursor"].(string)
	if next == "" {
		t.Fatalf("summary missing cursor: %v", summary1)
	}
	st, summary2, _ := e.do("GET", "/api/v1/tenants/acme/resources?limit=2&summary=true&cursor="+url.QueryEscape(next), e.ownerToken, nil, nil)
	if st != 200 || len(summary2["items"].([]any)) != 1 || summary2["hasMore"] != false {
		t.Fatalf("summary page2=%d %v", st, summary2)
	}
	seen := map[string]bool{}
	for _, raw := range append(summary1["items"].([]any), summary2["items"].([]any)...) {
		seen[raw.(map[string]any)["uid"].(string)] = true
	}
	if !seen[uid1] || !seen[uid2] || len(seen) != 3 {
		t.Fatalf("summary cursor set=%v", seen)
	}

	// Project-scoped RBAC: a user with reader only on prod sees prod resources,
	// not the resource in project other. The list computes the authz snapshot once.
	st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Scoped Reader", "email": "scoped.reader@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, user)
	}
	uid := user["uid"].(string)
	st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": uid, "role": "reader", "scopeType": "project", "scopeUid": prodUID,
	}, nil)
	if st != 201 {
		t.Fatalf("assign role=%d %v", st, body)
	}
	userToken, _, err := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, scoped, _ := e.do("GET", "/api/v1/tenants/acme/resources?limit=2&summary=true", userToken, nil, nil)
	if st != 200 || scoped["total"].(float64) != 2 || len(scoped["items"].([]any)) != 2 || scoped["hasMore"] != false {
		t.Fatalf("scoped reader resources=%d %v", st, scoped)
	}
	for _, raw := range scoped["items"].([]any) {
		if raw.(map[string]any)["project"] != "prod" {
			t.Fatalf("RBAC leaked resource from another project: %v", raw)
		}
	}
}

func TestDirectoryGroupsManagedIdentitiesAndJobsPagination(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 2; i++ {
		st, body, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
			"name": fmt.Sprintf("User %d", i), "email": fmt.Sprintf("user%d@example.test", i), "password": "password123", "groups": []string{"admins"},
		}, nil)
		if st != 201 {
			t.Fatalf("create user %d=%d %v", i, st, body)
		}
	}
	// Directory users: legacy shape unchanged, opt-in pagination + batched fields.
	st, legacyUsers, _ := e.do("GET", "/api/v1/tenants/acme/directory/users", e.ownerToken, nil, nil)
	if st != 200 || len(legacyUsers["items"].([]any)) < 4 {
		t.Fatalf("legacy users=%d %v", st, legacyUsers)
	}
	if _, exists := legacyUsers["hasMore"]; exists {
		t.Fatalf("legacy users must not add pagination envelope: %v", legacyUsers)
	}
	st, usersPage, _ := e.do("GET", "/api/v1/tenants/acme/directory/users?limit=2", e.ownerToken, nil, nil)
	if st != 200 || len(usersPage["items"].([]any)) != 2 || usersPage["hasMore"] != true || usersPage["total"].(float64) < 4 {
		t.Fatalf("users page=%d %v", st, usersPage)
	}
	firstUser := usersPage["items"].([]any)[0].(map[string]any)
	if _, ok := firstUser["groups"].([]any); !ok {
		t.Fatalf("user view missing groups: %v", firstUser)
	}

	// Groups pagination + batched members.
	st, group, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "operators"}, nil)
	if st != 201 {
		t.Fatalf("create group=%d %v", st, group)
	}
	st, groupsPage, _ := e.do("GET", "/api/v1/tenants/acme/groups?limit=1", e.ownerToken, nil, nil)
	if st != 200 || len(groupsPage["items"].([]any)) != 1 || groupsPage["total"].(float64) < 2 || groupsPage["hasMore"] != true {
		t.Fatalf("groups page=%d %v", st, groupsPage)
	}

	// Managed identities pagination payload still includes groups/assignments.
	st, mi, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{"name": "batch-id"}, nil)
	if st != 201 {
		t.Fatalf("create managed identity=%d %v", st, mi)
	}
	st, miPage, _ := e.do("GET", "/api/v1/tenants/acme/managedIdentities?limit=1", e.ownerToken, nil, nil)
	if st != 200 || len(miPage["items"].([]any)) != 1 || miPage["hasMore"] != false {
		t.Fatalf("managed identities page=%d %v", st, miPage)
	}
	miView := miPage["items"].([]any)[0].(map[string]any)
	if _, ok := miView["groups"].([]any); !ok {
		t.Fatalf("managed identity missing groups: %v", miView)
	}
	if _, ok := miView["roleAssignments"].([]any); !ok {
		t.Fatalf("managed identity missing assignments: %v", miView)
	}

	// Jobs runs pagination with runsLimit/runsCursor.
	sched := jobs.NewScheduler(e.st, e.srv.deps.Audit)
	e.srv.deps.Jobs = sched
	if err := e.st.EnsureJobDefinition(context.Background(), domain.JobDefinition{
		JobName: "pagination-job", TenantUID: e.ten.UID, ScopeKey: "platform", IntervalSeconds: 30, BatchSize: 20,
		Status: "pending", Enabled: true, NextRunAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		if _, err := e.st.CreateJobRun(context.Background(), domain.JobRun{
			JobName: "pagination-job", TenantUID: e.ten.UID, ScopeKey: "platform", Trigger: "manual",
			Status: "succeeded", CreatedAt: now.Add(time.Duration(i) * time.Second), UpdatedAt: now.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}
	st, jobsPage, _ := e.do("GET", "/api/v1/jobs?runsLimit=2", e.ownerToken, nil, nil)
	if st != http.StatusOK || len(jobsPage["runs"].([]any)) != 2 || jobsPage["runsTotal"].(float64) != 3 || jobsPage["runsHasMore"] != true {
		t.Fatalf("jobs runs page=%d %v", st, jobsPage)
	}
	rc, _ := jobsPage["runsNextCursor"].(string)
	if rc == "" {
		t.Fatalf("jobs runs missing cursor: %v", jobsPage)
	}
	st, jobsPage2, _ := e.do("GET", "/api/v1/jobs?runsLimit=2&runsCursor="+url.QueryEscape(rc), e.ownerToken, nil, nil)
	if st != http.StatusOK || len(jobsPage2["runs"].([]any)) != 1 || jobsPage2["runsHasMore"] != false {
		t.Fatalf("jobs runs page2=%d %v", st, jobsPage2)
	}
}
