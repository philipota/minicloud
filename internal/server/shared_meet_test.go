package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/sharedservices"
)

type testMeetService struct {
	mu       sync.Mutex
	policies map[string]map[string]any
	revoked  []string
	fail     bool
}

func newTestMeetService(t *testing.T) (*testMeetService, *httptest.Server) {
	t.Helper()
	f := &testMeetService{policies: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.fail {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"password":"leaked-room-password","secret":"leaked-jwt-secret"}`))
			return
		}
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/rooms/") && strings.HasSuffix(r.URL.Path, "/policy") {
			room := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/rooms/"), "/policy")
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			f.policies[room] = payload
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/rooms/") && strings.HasSuffix(r.URL.Path, "/revoke") {
			room := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/rooms/"), "/revoke")
			f.revoked = append(f.revoked, room)
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *testMeetService) policy(room string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.policies[room]
}

func newTestMeetAdapter(t *testing.T, baseURL string) (*sharedservices.MeetAdapter, time.Time) {
	t.Helper()
	now := time.Now().UTC()
	adapter, err := sharedservices.NewMeetAdapter(sharedservices.MeetConfig{
		HTTP:      sharedservices.HTTPOptions{BaseURL: baseURL, BearerToken: "meet-admin-secret"},
		Audience:  "jitsi",
		Issuer:    "minicloud",
		Domain:    "meet.example.test",
		JWTSecret: "meet-jwt-secret-value",
		PublicURL: "https://meet.example.test",
		Clock:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter, now
}

func auditRaw(t *testing.T, e *testEnv) string {
	t.Helper()
	events, err := e.srv.deps.Audit.List(context.Background(), e.ten.UID, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(events)
	return string(raw)
}

func TestSharedMeetCreateUsesInjectedAdapterJWTAndPolicy(t *testing.T) {
	e := newEnv(t)
	backend, backendSrv := newTestMeetService(t)
	adapter, now := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)

	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, body, _ := e.do("POST", path, e.ownerToken, map[string]any{
		"title": "Adapter call", "lobby": false, "password": "room-password-secret",
		"expiresInMinutes": 90, "maxParticipants": 12,
	}, nil)
	if st != 201 {
		t.Fatalf("create meeting=%d %v", st, body)
	}
	room := body["room"].(string)
	joinURL := body["joinUrl"].(string)
	if joinURL != "https://meet.example.test/"+room {
		t.Fatalf("joinUrl=%q room=%q", joinURL, room)
	}
	if body["moderator"] != true || body["maxParticipants"].(float64) != 12 || body["hasPassword"] != true || body["lobby"] != false {
		t.Fatalf("meeting response policy=%v", body)
	}
	jwt, _ := body["moderatorJwt"].(string)
	moderatorURL, _ := body["moderatorUrl"].(string)
	if jwt == "" || !strings.Contains(moderatorURL, "jwt=") {
		t.Fatalf("moderator token missing: %v", body)
	}
	claims, err := adapter.VerifyMeetingJWT(jwt)
	if err != nil || claims.Room != room || claims.Context.User == nil || !claims.Context.User.Moderator || claims.Context.User.ID == "" {
		t.Fatalf("moderator JWT claims=%+v err=%v", claims, err)
	}
	expiresAt, err := time.Parse(time.RFC3339, body["expiresAt"].(string))
	if err != nil || !expiresAt.After(now) || claims.Exp != expiresAt.Unix() {
		t.Fatalf("JWT exp=%d response expiresAt=%v err=%v", claims.Exp, body["expiresAt"], err)
	}
	policy := backend.policy(room)
	if policy == nil || policy["lobby"] != false || policy["password"] != "room-password-secret" ||
		policy["requiresPassword"] != true || policy["maxParticipants"].(float64) != 12 || policy["moderator"] != true {
		t.Fatalf("backend policy=%v", policy)
	}
	if strings.Contains(mustJSON(body), "room-password-secret") || strings.Contains(mustJSON(body), "passwordHash") {
		t.Fatalf("meeting response leaked password: %s", mustJSON(body))
	}
	rawAudit := auditRaw(t, e)
	if strings.Contains(rawAudit, "room-password-secret") || strings.Contains(rawAudit, jwt) || strings.Contains(rawAudit, "meet-jwt-secret-value") {
		t.Fatalf("audit leaked room or signing secret: %s", rawAudit)
	}
	if !strings.Contains(rawAudit, "shared.meet.meeting.create") {
		t.Fatalf("audit event missing: %s", rawAudit)
	}
	// Listing returns the join link and no secrets.
	st, list, _ := e.do("GET", path, e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 1 {
		t.Fatalf("list=%d %v", st, list)
	}
	item := list["items"].([]any)[0].(map[string]any)
	if item["joinUrl"] != joinURL || strings.Contains(mustJSON(list), "room-password-secret") || strings.Contains(mustJSON(list), jwt) {
		t.Fatalf("list leaked or lost joinUrl: %v", list)
	}
	// Quota is enforced by the adapter.
	st, body, _ = e.do("POST", path, e.ownerToken, map[string]any{
		"title": "Too many", "maxParticipants": sharedservices.MaxHomelabParticipants + 1,
	}, nil)
	if st != 422 {
		t.Fatalf("quota meeting=%d %v", st, body)
	}
}

func TestSharedMeetCreateUsesEnvironmentAdapterAndSanitizedErrors(t *testing.T) {
	e := newEnv(t)
	backend, backendSrv := newTestMeetService(t)
	t.Setenv("MINICLOUD_MEET_BACKEND_URL", backendSrv.URL)
	t.Setenv("MINICLOUD_MEET_JWT_SECRET", "env-jitsi-secret")
	t.Setenv("MINICLOUD_MEET_DOMAIN", "meet.env.test")
	t.Setenv("MINICLOUD_MEET_PUBLIC_URL", "https://meet.env.test")
	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, body, _ := e.do("POST", path, e.ownerToken, map[string]any{
		"title": "Env call", "password": "leaked-room-password", "expiresInMinutes": 30,
	}, nil)
	if st != 201 || !strings.HasPrefix(body["joinUrl"].(string), "https://meet.env.test/") {
		t.Fatalf("env meeting=%d %v", st, body)
	}
	room := body["room"].(string)
	if backend.policy(room) == nil {
		t.Fatal("env adapter did not configure room policy")
	}
	if jwt := body["moderatorJwt"].(string); jwt == "" {
		t.Fatal("env adapter did not issue JWT")
	}
	// Backend errors are sanitized and never echo password/JWT secrets.
	backend.mu.Lock()
	backend.fail = true
	backend.mu.Unlock()
	st, body, _ = e.do("POST", path, e.ownerToken, map[string]any{
		"title": "Failing call", "password": "leaked-room-password",
	}, nil)
	if st != 502 {
		t.Fatalf("failing meeting=%d %v", st, body)
	}
	raw := mustJSON(body)
	if strings.Contains(raw, "leaked-room-password") || strings.Contains(raw, "leaked-jwt-secret") {
		t.Fatalf("error response leaked secret: %s", raw)
	}
}

func TestSharedMeetDetailDeletePermissionsAuditAndRestart(t *testing.T) {
	e := newEnv(t)
	backend, backendSrv := newTestMeetService(t)
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)
	e.srv.RegisterSharedMeetRoutes()

	meetingPath := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, created, _ := e.do("POST", meetingPath, e.ownerToken, map[string]any{
		"title": "Owner room", "lobby": true, "password": "meeting-secret-password", "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, created)
	}
	uid := created["uid"].(string)
	room := created["room"].(string)
	jwt, _ := created["moderatorJwt"].(string)
	detailPath := meetingPath + "/" + uid

	st, detail, _ := e.do("GET", detailPath, e.ownerToken, nil, nil)
	if st != 200 || detail["uid"] != uid || detail["room"] != room || detail["joinUrl"] == "" {
		t.Fatalf("detail=%d %v", st, detail)
	}
	rawDetail := mustJSON(detail)
	if strings.Contains(rawDetail, "meeting-secret-password") || strings.Contains(rawDetail, "passwordHash") || (jwt != "" && strings.Contains(rawDetail, jwt)) {
		t.Fatalf("detail leaked secret material: %s", rawDetail)
	}
	// Reader cannot revoke a meeting.
	if st, _, _ := e.do("DELETE", detailPath, e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader delete=%d", st)
	}
	// Another creator can manage their own meeting but not the owner's.
	st, member, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Meet Member", "email": "member.delete@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create member=%d %v", st, member)
	}
	memberUID := member["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "meet-only-delete-test", "permissions": []string{"shared/meet/create"},
	}, nil); st != 201 {
		t.Fatalf("create role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": memberUID, "role": "meet-only-delete-test", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign role=%d %v", st, body)
	}
	memberToken, _, err := e.srv.deps.Tokens.Generate(t.Context(), memberUID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("GET", detailPath, memberToken, nil, nil); st != 403 {
		t.Fatalf("member detail of owner meeting=%d", st)
	}
	if st, _, _ := e.do("DELETE", detailPath, memberToken, nil, nil); st != 403 {
		t.Fatalf("member delete of owner meeting=%d", st)
	}
	if st, _, _ := e.do("DELETE", detailPath, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("owner delete=%d", st)
	}
	backend.mu.Lock()
	revoked := append([]string(nil), backend.revoked...)
	backend.mu.Unlock()
	if len(revoked) == 0 || revoked[len(revoked)-1] != room {
		t.Fatalf("backend room was not revoked: %v", revoked)
	}
	if st, _, _ := e.do("GET", detailPath, e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("detail after delete=%d", st)
	}
	st, list, _ := e.do("GET", meetingPath, e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 0 {
		t.Fatalf("list after delete=%d %v", st, list)
	}
	rawAudit := auditRaw(t, e)
	if !strings.Contains(rawAudit, "shared.meet.meeting.revoke") {
		t.Fatalf("revoke audit missing: %s", rawAudit)
	}
	for _, forbidden := range []string{"meeting-secret-password", "meeting-jwt-secret-value", jwt} {
		if forbidden != "" && strings.Contains(rawAudit, forbidden) {
			t.Fatalf("revoke audit leaked %q: %s", forbidden, rawAudit)
		}
	}
	// Deletion tombstone is persisted in the encrypted secret store and still
	// hides the meeting after a server recreation with the same dependencies.
	srv2, err := New(Config{StateDir: t.TempDir()}, e.srv.deps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv2.Close)
	srv2.SetSharedMeetAdapter(adapter)
	srv2.RegisterSharedMeetRoutes()
	ts2 := httptest.NewServer(srv2.Handler())
	t.Cleanup(ts2.Close)
	req, _ := http.NewRequest(http.MethodGet, ts2.URL+detailPath, nil)
	req.Header.Set("Authorization", "Bearer "+e.ownerToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("detail after restart=%d", res.StatusCode)
	}
}

func TestSharedMeetPatchOwnerPermissionsAuditAndPersistence(t *testing.T) {
	e := newEnv(t)
	backend, backendSrv := newTestMeetService(t)
	adapter, err := sharedservices.NewMeetAdapter(sharedservices.MeetConfig{
		HTTP:      sharedservices.HTTPOptions{BaseURL: backendSrv.URL, BearerToken: "meet-admin-secret"},
		Audience:  "jitsi",
		Issuer:    "minicloud",
		Domain:    "meet.example.test",
		JWTSecret: "meet-jwt-secret-value",
		PublicURL: "https://meet.example.test",
		Clock:     func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.SetSharedMeetAdapter(adapter)
	e.srv.RegisterSharedMeetRoutes()

	meetingPath := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, created, _ := e.do("POST", meetingPath, e.ownerToken, map[string]any{
		"title": "Initial room", "lobby": true, "password": "initial-room-password", "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, created)
	}
	uid := created["uid"].(string)
	room := created["room"].(string)
	jwt, _ := created["moderatorJwt"].(string)
	detailPath := meetingPath + "/" + uid

	// Reader and a non-owner without settings/manage cannot patch.
	if st, _, _ := e.do("PATCH", detailPath, e.readerToken, map[string]any{"title": "Nope"}, nil); st != 403 {
		t.Fatalf("reader patch=%d", st)
	}
	st, member, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Meet Member", "email": "member.patch@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create member=%d %v", st, member)
	}
	memberToken, _, err := e.srv.deps.Tokens.Generate(context.Background(), member["uid"].(string), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("PATCH", detailPath, memberToken, map[string]any{"title": "Nope"}, nil); st != 403 {
		t.Fatalf("member patch=%d", st)
	}
	if st, _, _ := e.do("PATCH", detailPath, e.ownerToken, map[string]any{"title": " "}, nil); st != 422 {
		t.Fatalf("empty title patch=%d", st)
	}
	if st, _, _ := e.do("PATCH", detailPath, e.ownerToken, map[string]any{"expiresInMinutes": 1}, nil); st != 422 {
		t.Fatalf("short expiration patch=%d", st)
	}

	st, patched, _ := e.do("PATCH", detailPath, e.ownerToken, map[string]any{
		"title": "Updated room", "lobby": false, "password": "updated-room-password", "expiresInMinutes": 90,
	}, nil)
	if st != 200 || patched["title"] != "Updated room" || patched["lobby"] != false || patched["hasPassword"] != true {
		t.Fatalf("owner patch=%d %v", st, patched)
	}
	if patched["uid"] != uid || patched["room"] != room || patched["joinUrl"] == "" {
		t.Fatalf("patched identity changed=%v", patched)
	}
	if strings.Contains(mustJSON(patched), "updated-room-password") || strings.Contains(mustJSON(patched), "passwordHash") ||
		(jwt != "" && strings.Contains(mustJSON(patched), jwt)) {
		t.Fatalf("patch response leaked secret: %v", patched)
	}
	policy := backend.policy(room)
	if policy == nil || policy["lobby"] != false || policy["password"] != "updated-room-password" || policy["requiresPassword"] != true {
		t.Fatalf("policy after patch=%v", policy)
	}
	rawAudit := auditRaw(t, e)
	if !strings.Contains(rawAudit, "shared.meet.meeting.update") {
		t.Fatalf("update audit missing: %s", rawAudit)
	}
	for _, forbidden := range []string{"initial-room-password", "updated-room-password", "meet-jwt-secret-value", jwt} {
		if forbidden != "" && strings.Contains(rawAudit, forbidden) {
			t.Fatalf("update audit leaked %q: %s", forbidden, rawAudit)
		}
	}

	// Patching title only keeps the existing backend password.
	st, patched, _ = e.do("PATCH", detailPath, e.ownerToken, map[string]any{"title": "Title only"}, nil)
	if st != 200 || patched["title"] != "Title only" || patched["hasPassword"] != true {
		t.Fatalf("title-only patch=%d %v", st, patched)
	}
	policy = backend.policy(room)
	if policy == nil || policy["password"] != "updated-room-password" || policy["requiresPassword"] != true || policy["lobby"] != false {
		t.Fatalf("policy after title-only patch=%v", policy)
	}

	// Clearing the password removes it from the backend policy and responses.
	st, patched, _ = e.do("PATCH", detailPath, e.ownerToken, map[string]any{"password": ""}, nil)
	if st != 200 || patched["hasPassword"] != false {
		t.Fatalf("clear password patch=%d %v", st, patched)
	}
	policy = backend.policy(room)
	if policy == nil || (policy["password"] != nil && policy["password"] != "") || policy["requiresPassword"] != false {
		t.Fatalf("policy after clear password=%v", policy)
	}

	// Detail/list reflect persisted overrides and survive a server recreation.
	st, detail, _ := e.do("GET", detailPath, e.ownerToken, nil, nil)
	if st != 200 || detail["title"] != "Title only" || detail["hasPassword"] != false {
		t.Fatalf("detail after patch=%d %v", st, detail)
	}
	st, list, _ := e.do("GET", meetingPath, e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 1 || list["items"].([]any)[0].(map[string]any)["title"] != "Title only" {
		t.Fatalf("list after patch=%d %v", st, list)
	}
	srv2, err := New(Config{StateDir: t.TempDir()}, e.srv.deps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv2.Close)
	srv2.SetSharedMeetAdapter(adapter)
	srv2.RegisterSharedMeetRoutes()
	ts2 := httptest.NewServer(srv2.Handler())
	t.Cleanup(ts2.Close)
	req, _ := http.NewRequest(http.MethodGet, ts2.URL+detailPath, nil)
	req.Header.Set("Authorization", "Bearer "+e.ownerToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("detail after restart=%d", res.StatusCode)
	}
	var restarted map[string]any
	if err := json.NewDecoder(res.Body).Decode(&restarted); err != nil {
		t.Fatal(err)
	}
	if restarted["title"] != "Title only" || restarted["hasPassword"] != false {
		t.Fatalf("patch not persisted after restart: %v", restarted)
	}
}

func TestSharedMeetAppliesPersistedMaxParticipantsAndLobby(t *testing.T) {
	e := newEnv(t)
	e.srv.RegisterSharedServicesAdminRoutes()
	backend, backendSrv := newTestMeetService(t)
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)

	configPath := "/api/v1/tenants/acme/shared-services/meet/config"
	if st, body, _ := e.do("PUT", configPath, e.ownerToken, map[string]any{
		"maxParticipants": 25, "lobby": false,
	}, nil); st != 200 {
		t.Fatalf("config put=%d %v", st, body)
	}
	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, body, _ := e.do("POST", path, e.ownerToken, map[string]any{"title": "Configured call"}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, body)
	}
	if body["maxParticipants"].(float64) != 25 || body["lobby"] != false {
		t.Fatalf("persisted config not applied: %v", body)
	}
	policy := backend.policy(body["room"].(string))
	if policy["maxParticipants"].(float64) != 25 || policy["lobby"] != false {
		t.Fatalf("backend policy=%v", policy)
	}
	if st, body, _ := e.do("POST", path, e.ownerToken, map[string]any{
		"title": "Over quota", "maxParticipants": 26,
	}, nil); st != 422 {
		t.Fatalf("over configured quota=%d %v", st, body)
	}
	// Explicit lobby=true still overrides the default, quota remains bounded.
	st, body, _ = e.do("POST", path, e.ownerToken, map[string]any{
		"title": "Explicit lobby", "lobby": true,
	}, nil)
	if st != 201 || body["lobby"] != true || body["maxParticipants"].(float64) != 25 {
		t.Fatalf("explicit lobby=%d %v", st, body)
	}
}

func TestSharedMeetParticipantConfigValidatedAgainstAdapterLimit(t *testing.T) {
	e := newEnv(t)
	e.srv.RegisterSharedServicesAdminRoutes()
	backend, backendSrv := newTestMeetService(t)
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)
	e.srv.RegisterSharedMeetRoutes()

	configPath := "/api/v1/tenants/acme/shared-services/meet/config"
	if st, body, _ := e.do("PUT", configPath, e.ownerToken, map[string]any{"maxParticipants": 101}, nil); st != 422 {
		t.Fatalf("config above adapter limit=%d %v", st, body)
	} else if !strings.Contains(mustJSON(body), "limite maximale") || !strings.Contains(mustJSON(body), "100") {
		t.Fatalf("config limit error not explicit: %v", body)
	}
	if st, body, _ := e.do("PUT", configPath, e.ownerToken, map[string]any{"maxParticipants": 25.5}, nil); st != 422 {
		t.Fatalf("fractional config accepted=%d %v", st, body)
	}
	if st, body, _ := e.do("PUT", configPath, e.ownerToken, map[string]any{"maxParticipants": 80}, nil); st != 200 {
		t.Fatalf("valid config=%d %v", st, body)
	}

	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, created, _ := e.do("POST", path, e.ownerToken, map[string]any{"title": "Configured before lowering"}, nil)
	if st != 201 || created["maxParticipants"].(float64) != 80 {
		t.Fatalf("create before lowering=%d %v", st, created)
	}
	uid := created["uid"].(string)

	// Lower the deployment/adapter cap: persisted config above the new limit
	// must be rejected clearly at serve time (create and PATCH) and at store time.
	lowered, err := sharedservices.NewMeetAdapter(sharedservices.MeetConfig{
		HTTP:                   sharedservices.HTTPOptions{BaseURL: backendSrv.URL, BearerToken: "meet-admin-secret"},
		Audience:               "jitsi",
		Issuer:                 "minicloud",
		Domain:                 "meet.example.test",
		JWTSecret:              "meet-jwt-secret-value",
		PublicURL:              "https://meet.example.test",
		DefaultMaxParticipants: 50,
		MaxParticipantsLimit:   50,
		Clock:                  func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.SetSharedMeetAdapter(lowered)
	if st, body, _ := e.do("POST", path, e.ownerToken, map[string]any{"title": "Persisted over new cap"}, nil); st != 422 {
		t.Fatalf("create with persisted config over adapter cap=%d %v", st, body)
	} else if !strings.Contains(mustJSON(body), "configuration Meet invalide") || !strings.Contains(mustJSON(body), "80") || !strings.Contains(mustJSON(body), "50") {
		t.Fatalf("serve-time config cap error not explicit: %v", body)
	}
	if st, body, _ := e.do("PATCH", path+"/"+uid, e.ownerToken, map[string]any{"title": "Patched over cap"}, nil); st != 422 {
		t.Fatalf("patch with persisted config over adapter cap=%d %v", st, body)
	} else if !strings.Contains(mustJSON(body), "configuration Meet invalide") || !strings.Contains(mustJSON(body), "50") {
		t.Fatalf("patch-time config cap error not explicit: %v", body)
	}
	if st, body, _ := e.do("PUT", configPath, e.ownerToken, map[string]any{"maxParticipants": 60}, nil); st != 422 {
		t.Fatalf("config store above lowered adapter limit=%d %v", st, body)
	} else if !strings.Contains(mustJSON(body), "limite maximale") || !strings.Contains(mustJSON(body), "50") {
		t.Fatalf("store-time config cap error not explicit: %v", body)
	}
	if policy := backend.policy(created["room"].(string)); policy["maxParticipants"].(float64) != 80 {
		t.Fatalf("backend policy changed unexpectedly: %v", policy)
	}
}

func TestSharedMeetDefaultMaxParticipantsIsHundred(t *testing.T) {
	e := newEnv(t)
	backend, backendSrv := newTestMeetService(t)
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)
	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, body, _ := e.do("POST", path, e.ownerToken, map[string]any{"title": "Default call"}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, body)
	}
	maxParticipants := body["maxParticipants"].(float64)
	if maxParticipants != sharedservices.DefaultMaxParticipants {
		t.Fatalf("default maxParticipants=%v want %d", maxParticipants, sharedservices.DefaultMaxParticipants)
	}
	if maxParticipants != 100 {
		t.Fatalf("default maxParticipants=%v want 100", maxParticipants)
	}
	if body["lobby"] != true {
		t.Fatalf("default lobby=%v want true", body["lobby"])
	}
	if policy := backend.policy(body["room"].(string)); policy["maxParticipants"].(float64) != 100 {
		t.Fatalf("backend default policy=%v", policy)
	}
}

func TestSharedMeetResolveAdapterReadsCAFileAndPEM(t *testing.T) {
	e := newEnv(t)
	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	t.Setenv("MINICLOUD_MEET_BACKEND_URL", "https://127.0.0.1:1")
	t.Setenv("MINICLOUD_MEET_JWT_SECRET", "env-jitsi-secret")
	t.Setenv("MINICLOUD_MEET_DOMAIN", "meet.env.test")
	t.Setenv("MINICLOUD_MEET_PUBLIC_URL", "https://meet.env.test")
	t.Setenv("MINICLOUD_MEET_CA_FILE", filepath.Join(t.TempDir(), "missing-ca.pem"))
	st, body, _ := e.do("POST", path, e.ownerToken, map[string]any{"title": "CA file"}, nil)
	if st != 503 {
		t.Fatalf("missing CA file create=%d %v", st, body)
	}
	t.Setenv("MINICLOUD_MEET_CA_FILE", "")
	t.Setenv("MINICLOUD_MEET_CA_PEM", "not-a-pem-bundle")
	st, body, _ = e.do("POST", path, e.ownerToken, map[string]any{"title": "CA PEM"}, nil)
	if st != 503 {
		t.Fatalf("invalid CA PEM create=%d %v", st, body)
	}
}
