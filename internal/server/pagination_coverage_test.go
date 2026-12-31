package server

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

func collectPaginatedItems(t *testing.T, e *testEnv, path, token string, limit int) ([]map[string]any, int) {
	t.Helper()
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	items := []map[string]any{}
	total := 0
	cursor := ""
	for page := 0; page < 100; page++ {
		u := fmt.Sprintf("%s%slimit=%d", path, sep, limit)
		if cursor != "" {
			u += "&cursor=" + url.QueryEscape(cursor)
		}
		st, body, _ := e.do("GET", u, token, nil, nil)
		if st != 200 {
			t.Fatalf("GET %s=%d %v", u, st, body)
		}
		rawItems, ok := body["items"].([]any)
		if !ok {
			// Jobs runs use a dedicated "runs" field.
			rawItems, ok = body["runs"].([]any)
		}
		if !ok {
			t.Fatalf("GET %s missing items: %v", u, body)
		}
		for _, raw := range rawItems {
			items = append(items, raw.(map[string]any))
		}
		info, ok := body["page"].(map[string]any)
		if !ok {
			info, ok = body["runsPage"].(map[string]any)
		}
		if !ok || info == nil {
			t.Fatalf("GET %s missing page metadata: %v", u, body)
		}
		if info["total"] == nil || info["nextCursor"] == nil && info["hasMore"] == true {
			t.Fatalf("GET %s incomplete page metadata: %v", u, info)
		}
		hasMore := body["hasMore"] == true
		total = int(body["total"].(float64))
		if runsTotal, ok := body["runsTotal"].(float64); ok {
			hasMore = body["runsHasMore"] == true
			total = int(runsTotal)
		}
		if !hasMore {
			return items, total
		}
		cursor, _ = body["nextCursor"].(string)
		if runsCursor, ok := body["runsNextCursor"].(string); ok {
			cursor = runsCursor
		}
		if cursor == "" {
			t.Fatalf("GET %s hasMore without cursor: %v", u, body)
		}
	}
	t.Fatalf("GET %s exceeded page safety limit", path)
	return nil, 0
}

func uniqueField(t *testing.T, items []map[string]any, field string) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	for _, item := range items {
		value, _ := item[field].(string)
		if value == "" {
			t.Fatalf("item missing %s: %v", field, item)
		}
		if seen[value] {
			t.Fatalf("duplicate %s=%q across pages", field, value)
		}
		seen[value] = true
	}
	return seen
}

func TestApplicationsRoleAssignmentsServicePrincipalsAndVaultPagination(t *testing.T) {
	e := newEnv(t)

	// Applications: legacy shape unchanged, opt-in pages cover every unique client.
	appIDs := []string{}
	for i := 0; i < 3; i++ {
		st, body, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
			"name": fmt.Sprintf("paginated-app-%d", i), "public": true,
			"redirectUris": []string{"https://app.example.test/callback"}, "scopes": []string{"openid"},
		}, nil)
		if st != 201 {
			t.Fatalf("create app %d=%d %v", i, st, body)
		}
		createdApp := body["application"].(map[string]any)
		appIDs = append(appIDs, createdApp["clientId"].(string))
	}
	st, legacyApps, _ := e.do("GET", "/api/v1/tenants/acme/applications", e.ownerToken, nil, nil)
	if st != 200 || len(legacyApps["items"].([]any)) < 5 {
		t.Fatalf("legacy applications=%d %v", st, legacyApps)
	}
	if _, exists := legacyApps["hasMore"]; exists {
		t.Fatalf("legacy applications must keep legacy shape: %v", legacyApps)
	}
	apps, totalApps := collectPaginatedItems(t, e, "/api/v1/tenants/acme/applications", e.ownerToken, 2)
	if len(apps) != totalApps || totalApps < 5 {
		t.Fatalf("applications pages=%d total=%d", len(apps), totalApps)
	}
	seenApps := uniqueField(t, apps, "clientId")
	for _, id := range appIDs {
		if !seenApps[id] {
			t.Fatalf("applications pagination skipped %s", id)
		}
	}

	// Role assignments: unique UID ordering across pages (no duplicate/skip).
	for i := 0; i < 2; i++ {
		st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
			"name": fmt.Sprintf("Assign User %d", i), "email": fmt.Sprintf("assign%d@example.test", i), "password": "password123",
		}, nil)
		if st != 201 {
			t.Fatalf("create user %d=%d %v", i, st, user)
		}
		uid := user["uid"].(string)
		st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
			"principalUid": uid, "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID,
		}, nil)
		if st != 201 {
			t.Fatalf("assign role %d=%d %v", i, st, body)
		}
	}
	st, legacyAssignments, _ := e.do("GET", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, nil, nil)
	if st != 200 || len(legacyAssignments["items"].([]any)) != 4 {
		t.Fatalf("legacy assignments=%d %v", st, legacyAssignments)
	}
	if _, exists := legacyAssignments["hasMore"]; exists {
		t.Fatalf("legacy assignments must keep legacy shape: %v", legacyAssignments)
	}
	assignments, totalAssignments := collectPaginatedItems(t, e, "/api/v1/tenants/acme/roleAssignments", e.ownerToken, 1)
	if len(assignments) != 4 || totalAssignments != 4 {
		t.Fatalf("assignments pages=%d total=%d", len(assignments), totalAssignments)
	}
	uniqueField(t, assignments, "uid")

	// Service principals: paginated list is deterministic and complete.
	spIDs := []string{}
	for i := 0; i < 3; i++ {
		st, sp, _ := e.do("POST", "/api/v1/tenants/acme/servicePrincipals", e.ownerToken, map[string]string{"name": fmt.Sprintf("sp-%d", i)}, nil)
		if st != 201 {
			t.Fatalf("create sp %d=%d %v", i, st, sp)
		}
		spIDs = append(spIDs, sp["uid"].(string))
	}
	st, legacySP, _ := e.do("GET", "/api/v1/tenants/acme/servicePrincipals", e.ownerToken, nil, nil)
	if st != 200 || len(legacySP["items"].([]any)) < 3 {
		t.Fatalf("legacy service principals=%d %v", st, legacySP)
	}
	if _, exists := legacySP["hasMore"]; exists {
		t.Fatalf("legacy service principals must keep legacy shape: %v", legacySP)
	}
	sps, totalSP := collectPaginatedItems(t, e, "/api/v1/tenants/acme/servicePrincipals", e.ownerToken, 2)
	if len(sps) != totalSP || totalSP < 3 {
		t.Fatalf("service principals pages=%d total=%d", len(sps), totalSP)
	}
	seenSP := uniqueField(t, sps, "uid")
	for _, id := range spIDs {
		if !seenSP[id] {
			t.Fatalf("service principals pagination skipped %s", id)
		}
	}

	// Vault sets: server pagination preserves total and unique UIDs.
	vaultUIDs := []string{}
	for i := 0; i < 3; i++ {
		st, set, _ := e.do("POST", "/api/v1/tenants/acme/vault/sets", e.ownerToken, map[string]any{
			"name": fmt.Sprintf("vault-%d", i), "entries": map[string]string{"token": "value"},
		}, nil)
		if st != 201 {
			t.Fatalf("create vault set %d=%d %v", i, st, set)
		}
		vaultUIDs = append(vaultUIDs, set["uid"].(string))
	}
	st, legacyVault, _ := e.do("GET", "/api/v1/tenants/acme/vault/sets", e.ownerToken, nil, nil)
	if st != 200 || len(legacyVault["items"].([]any)) != 3 {
		t.Fatalf("legacy vault=%d %v", st, legacyVault)
	}
	if _, exists := legacyVault["hasMore"]; exists {
		t.Fatalf("legacy vault must keep legacy shape: %v", legacyVault)
	}
	sets, totalVault := collectPaginatedItems(t, e, "/api/v1/tenants/acme/vault/sets", e.ownerToken, 2)
	if len(sets) != 3 || totalVault != 3 {
		t.Fatalf("vault sets pages=%d total=%d", len(sets), totalVault)
	}
	seenVault := uniqueField(t, sets, "uid")
	for _, id := range vaultUIDs {
		if !seenVault[id] {
			t.Fatalf("vault pagination skipped %s", id)
		}
	}
	if _, found := sets[0]["entries"]; found {
		t.Fatalf("vault list leaked entries: %v", sets[0])
	}

	// Managed identities: multiple entries page through deterministically.
	miIDs := []string{}
	for i := 0; i < 3; i++ {
		st, mi, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{
			"name": fmt.Sprintf("mi-paginated-%d", i),
		}, nil)
		if st != 201 {
			t.Fatalf("create managed identity %d=%d %v", i, st, mi)
		}
		miIDs = append(miIDs, mi["principalId"].(string))
	}
	identities, totalIdentities := collectPaginatedItems(t, e, "/api/v1/tenants/acme/managedIdentities", e.ownerToken, 1)
	if len(identities) != 3 || totalIdentities != 3 {
		t.Fatalf("managed identity pages=%d total=%d", len(identities), totalIdentities)
	}
	seenIdentities := uniqueField(t, identities, "principalId")
	for _, id := range miIDs {
		if !seenIdentities[id] {
			t.Fatalf("managed identities pagination skipped %s", id)
		}
	}
}

func TestSharedAccountsMeetingsAndResourceActivityPagination(t *testing.T) {
	e := newEnv(t)

	// Shared service accounts: auto-provisioned for users, paginated per service.
	for i := 0; i < 3; i++ {
		st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
			"name": fmt.Sprintf("Shared User %d", i), "email": fmt.Sprintf("shared%d@example.test", i), "password": "password123",
		}, nil)
		if st != 201 {
			t.Fatalf("create shared user %d=%d %v", i, st, user)
		}
	}
	st, legacyAccounts, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/chat/accounts", e.ownerToken, nil, nil)
	if st != 200 || len(legacyAccounts["items"].([]any)) < 3 {
		t.Fatalf("legacy accounts=%d %v", st, legacyAccounts)
	}
	if _, exists := legacyAccounts["hasMore"]; exists {
		t.Fatalf("legacy shared accounts must keep legacy shape: %v", legacyAccounts)
	}
	accounts, totalAccounts := collectPaginatedItems(t, e, "/api/v1/tenants/acme/shared-services/chat/accounts", e.ownerToken, 1)
	if len(accounts) != totalAccounts || totalAccounts < 3 {
		t.Fatalf("shared accounts pages=%d total=%d", len(accounts), totalAccounts)
	}
	uniqueField(t, accounts, "uid")

	// Shared meetings with identical CreatedAt still page deterministically via UID tie-break.
	st, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("me=%d %v", st, me)
	}
	ownerUID := me["uid"].(string)
	fixed := time.Date(2099, 12, 30, 12, 0, 0, 0, time.UTC)
	expectedMeetings := []string{}
	for i := 0; i < 4; i++ {
		uid, err := domain.NewUID()
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.st.CreateSharedMeeting(context.Background(), domain.SharedMeeting{
			UID: uid, TenantUID: e.ten.UID, OwnerPrincipalUID: ownerUID,
			Room: fmt.Sprintf("tie-room-%d", i), Title: fmt.Sprintf("Tie %d", i),
			Lobby: true, ExpiresAt: fixed.Add(time.Hour), CreatedAt: fixed,
		})
		if err != nil {
			t.Fatal(err)
		}
		expectedMeetings = append(expectedMeetings, uid)
	}
	st, legacyMeetings, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/meet/meetings", e.ownerToken, nil, nil)
	if st != 200 || len(legacyMeetings["items"].([]any)) != 4 {
		t.Fatalf("legacy meetings=%d %v", st, legacyMeetings)
	}
	if _, exists := legacyMeetings["hasMore"]; exists {
		t.Fatalf("legacy meetings must keep legacy shape: %v", legacyMeetings)
	}
	meetings, totalMeetings := collectPaginatedItems(t, e, "/api/v1/tenants/acme/shared-services/meet/meetings", e.ownerToken, 1)
	if len(meetings) != 4 || totalMeetings != 4 {
		t.Fatalf("meetings pages=%d total=%d", len(meetings), totalMeetings)
	}
	seenMeetings := uniqueField(t, meetings, "uid")
	for _, uid := range expectedMeetings {
		if !seenMeetings[uid] {
			t.Fatalf("meetings pagination skipped tied UID %s", uid)
		}
	}
	ordered := append([]string(nil), expectedMeetings...)
	sort.Strings(ordered)
	for i, item := range meetings {
		if item["uid"] != ordered[i] {
			t.Fatalf("meetings tie order mismatch at %d: got %v want %s", i, item["uid"], ordered[i])
		}
	}

	// Resource activity pagination: operations and audit both paginate independently.
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	st, created, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
	if st != 202 {
		t.Fatalf("resource put=%d %v", st, created)
	}
	e.runOperationAndWait(created["operation"].(map[string]any)["uid"].(string))
	uid := created["resource"].(map[string]any)["uid"].(string)
	for i := 0; i < 2; i++ {
		st, action, _ := e.do("POST", base+"/actions/backup", e.ownerToken, nil, nil)
		if st != 200 {
			t.Fatalf("backup action %d=%d %v", i, st, action)
		}
		if action["status"] != "Succeeded" {
			e.runOperationAndWait(action["uid"].(string))
		}
	}
	activityBase := "/api/v1/tenants/acme/resources/" + uid + "/activity"
	st, legacyActivity, _ := e.do("GET", activityBase, e.ownerToken, nil, nil)
	if st != 200 || len(legacyActivity["operations"].([]any)) < 3 || len(legacyActivity["audit"].([]any)) < 1 {
		t.Fatalf("legacy activity=%d %v", st, legacyActivity)
	}
	if _, exists := legacyActivity["operationsHasMore"]; exists {
		t.Fatalf("legacy activity must not add pagination envelope: %v", legacyActivity)
	}

	collectActivity := func(kind string) ([]map[string]any, int) {
		t.Helper()
		items := []map[string]any{}
		cursor := ""
		total := 0
		prefix := kind
		cursorKey := prefix + "Cursor"
		totalKey := prefix + "Total"
		hasMoreKey := prefix + "HasMore"
		nextKey := prefix + "NextCursor"
		for page := 0; page < 100; page++ {
			u := activityBase + "?operationsLimit=1&auditLimit=1"
			if cursor != "" {
				u += "&" + cursorKey + "=" + url.QueryEscape(cursor)
			}
			st, body, _ := e.do("GET", u, e.ownerToken, nil, nil)
			if st != 200 {
				t.Fatalf("activity %s=%d %v", kind, st, body)
			}
			rawItems, ok := body[kind].([]any)
			if !ok {
				t.Fatalf("activity %s missing items: %v", kind, body)
			}
			for _, raw := range rawItems {
				items = append(items, raw.(map[string]any))
			}
			info, ok := body[prefix+"Page"].(map[string]any)
			if !ok || info == nil {
				t.Fatalf("activity %s missing page metadata: %v", kind, body)
			}
			if info["total"] == nil {
				t.Fatalf("activity %s page missing total: %v", kind, info)
			}
			total = int(body[totalKey].(float64))
			if body[hasMoreKey] != true {
				return items, total
			}
			cursor, _ = body[nextKey].(string)
			if cursor == "" {
				t.Fatalf("activity %s hasMore without cursor: %v", kind, body)
			}
		}
		t.Fatalf("activity %s exceeded safety limit", kind)
		return nil, 0
	}

	ops, totalOps := collectActivity("operations")
	if len(ops) != totalOps || totalOps < 3 {
		t.Fatalf("activity operations pages=%d total=%d", len(ops), totalOps)
	}
	uniqueField(t, ops, "uid")
	audit, totalAudit := collectActivity("audit")
	if len(audit) != totalAudit || totalAudit < 1 {
		t.Fatalf("activity audit pages=%d total=%d", len(audit), totalAudit)
	}
	uniqueField(t, audit, "uid")
}

func TestResourcePaginationTieBreakerAcrossProjects(t *testing.T) {
	e := newEnv(t)
	for _, project := range []string{"prod", "other"} {
		e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": project}, nil)
		e.do("POST", "/api/v1/tenants/acme/projects/"+project+"/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
		base := "/api/v1/tenants/acme/projects/" + project + "/resourceGroups/data/providers/db/postgresql/shared-name"
		st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
		if st != 202 {
			t.Fatalf("resource %s=%d %v", project, st, body)
		}
		e.runOperationAndWait(body["operation"].(map[string]any)["uid"].(string))
	}
	items, total := collectPaginatedItems(t, e, "/api/v1/tenants/acme/resources?summary=true", e.ownerToken, 1)
	if len(items) != 2 || total != 2 {
		t.Fatalf("tied resource pages=%d total=%d", len(items), total)
	}
	seen := uniqueField(t, items, "uid")
	if len(seen) != 2 {
		t.Fatalf("tied resources=%v", seen)
	}
}
