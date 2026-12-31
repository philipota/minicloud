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

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/sharedservices"
)

type testMeetService struct {
	mu               sync.Mutex
	policies         map[string]map[string]any
	revoked          []string
	fail             bool
	lobbyRequests    map[string][]sharedservices.MeetingLobbyRequest
	lobbyActions     []string
	lobbyUnsupported bool
}

func newTestMeetService(t *testing.T) (*testMeetService, *httptest.Server) {
	t.Helper()
	f := &testMeetService{policies: map[string]map[string]any{}, lobbyRequests: map[string][]sharedservices.MeetingLobbyRequest{}}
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
		if strings.HasPrefix(r.URL.Path, "/api/v1/rooms/") && strings.Contains(r.URL.Path, "/lobby") {
			if f.lobbyUnsupported {
				http.NotFound(w, r)
				return
			}
			rest := strings.TrimPrefix(r.URL.Path, "/api/v1/rooms/")
			parts := strings.Split(rest, "/")
			if len(parts) == 2 && parts[1] == "lobby" && r.Method == http.MethodGet {
				requests := f.lobbyRequests[parts[0]]
				if requests == nil {
					requests = []sharedservices.MeetingLobbyRequest{}
				}
				writeTestJSON(w, http.StatusOK, map[string]any{"room": parts[0], "requests": requests})
				return
			}
			if len(parts) == 4 && parts[1] == "lobby" && (parts[3] == "approve" || parts[3] == "deny") && r.Method == http.MethodPost {
				room, requestID, action := parts[0], parts[2], parts[3]
				current := f.lobbyRequests[room]
				found := false
				remaining := make([]sharedservices.MeetingLobbyRequest, 0, len(current))
				for _, item := range current {
					if item.ID == requestID {
						found = true
						continue
					}
					remaining = append(remaining, item)
				}
				if !found {
					writeTestJSON(w, http.StatusNotFound, map[string]string{"error": "demande de lobby introuvable"})
					return
				}
				f.lobbyRequests[room] = remaining
				f.lobbyActions = append(f.lobbyActions, action+":"+room+":"+requestID)
				writeTestJSON(w, http.StatusOK, map[string]any{"room": room, "requestId": requestID, "action": action})
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func writeTestJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (f *testMeetService) seedLobby(room string, requests ...sharedservices.MeetingLobbyRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lobbyRequests[room] = append([]sharedservices.MeetingLobbyRequest(nil), requests...)
}

func (f *testMeetService) actions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.lobbyActions...)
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

func TestSharedMeetLobbyOwnerPermissionsActionsAndAudit(t *testing.T) {
	e := newEnv(t)
	backend, backendSrv := newTestMeetService(t)
	adapter, now := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)
	e.srv.RegisterSharedMeetRoutes()

	meetingPath := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, created, _ := e.do("POST", meetingPath, e.ownerToken, map[string]any{
		"title": "Lobby moderation", "lobby": true, "password": "lobby-room-password", "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, created)
	}
	uid := created["uid"].(string)
	room := created["room"].(string)
	jwt, _ := created["moderatorJwt"].(string)
	lobbyPath := meetingPath + "/" + uid + "/lobby"
	backend.seedLobby(room,
		sharedservices.MeetingLobbyRequest{ID: "guest-1", Name: "Guest One", Nick: "guest-1", RequestedAt: now},
		sharedservices.MeetingLobbyRequest{ID: "guest-2", Name: "Guest Two", Nick: "guest-2", RequestedAt: now.Add(time.Second)},
	)

	// Unauthenticated and non-owner users cannot list or act on the lobby.
	if st, _, _ := e.do("GET", lobbyPath, "", nil, nil); st != 401 {
		t.Fatalf("unauthenticated lobby list=%d", st)
	}
	for _, token := range []string{e.readerToken} {
		if st, _, _ := e.do("GET", lobbyPath, token, nil, nil); st != 403 {
			t.Fatalf("reader lobby list=%d", st)
		}
		if st, _, _ := e.do("POST", lobbyPath+"/guest-1/approve", token, nil, nil); st != 403 {
			t.Fatalf("reader lobby approve=%d", st)
		}
		if st, _, _ := e.do("POST", lobbyPath+"/guest-1/deny", token, nil, nil); st != 403 {
			t.Fatalf("reader lobby deny=%d", st)
		}
	}
	st, member, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Lobby Member", "email": "lobby.member@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create member=%d %v", st, member)
	}
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "meet-lobby-only", "permissions": []string{"shared/meet/create"},
	}, nil); st != 201 {
		t.Fatalf("create role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": member["uid"].(string), "role": "meet-lobby-only", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign role=%d %v", st, body)
	}
	memberToken, _, err := e.srv.deps.Tokens.Generate(context.Background(), member["uid"].(string), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("GET", lobbyPath, memberToken, nil, nil); st != 403 {
		t.Fatalf("member lobby list=%d", st)
	}
	if st, _, _ := e.do("POST", lobbyPath+"/guest-1/approve", memberToken, nil, nil); st != 403 {
		t.Fatalf("member lobby approve=%d", st)
	}
	if len(backend.actions()) != 0 {
		t.Fatalf("unauthorized lobby action reached backend: %v", backend.actions())
	}

	st, lobby, _ := e.do("GET", lobbyPath, e.ownerToken, nil, nil)
	if st != 200 || lobby["available"] != true || lobby["lobbyModeration"] != true ||
		lobby["capability"] != sharedservices.MeetingCapabilityLobbyModeration || lobby["room"] != room {
		t.Fatalf("owner lobby list=%d %v", st, lobby)
	}
	requests, _ := lobby["requests"].([]any)
	if len(requests) != 2 || requests[0].(map[string]any)["id"] != "guest-1" || requests[1].(map[string]any)["name"] != "Guest Two" {
		t.Fatalf("owner lobby requests=%v", lobby["requests"])
	}
	if strings.Contains(mustJSON(lobby), "lobby-room-password") || (jwt != "" && strings.Contains(mustJSON(lobby), jwt)) {
		t.Fatalf("lobby list leaked secret: %v", lobby)
	}
	st, approved, _ := e.do("POST", lobbyPath+"/guest-1/approve", e.ownerToken, nil, nil)
	if st != 200 || approved["status"] != "Succeeded" || approved["action"] != "approve" || approved["requestId"] != "guest-1" {
		t.Fatalf("owner approve=%d %v", st, approved)
	}
	st, denied, _ := e.do("POST", lobbyPath+"/guest-2/deny", e.ownerToken, nil, nil)
	if st != 200 || denied["status"] != "Succeeded" || denied["action"] != "deny" {
		t.Fatalf("owner deny=%d %v", st, denied)
	}
	if st, _, _ := e.do("POST", lobbyPath+"/guest-missing/approve", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("missing lobby request approve=%d", st)
	}
	if actions := backend.actions(); len(actions) != 2 || actions[0] != "approve:"+room+":guest-1" || actions[1] != "deny:"+room+":guest-2" {
		t.Fatalf("backend lobby actions=%v", actions)
	}
	rawAudit := auditRaw(t, e)
	for _, marker := range []string{"shared.meet.lobby.approve", "shared.meet.lobby.deny"} {
		if !strings.Contains(rawAudit, marker) {
			t.Fatalf("lobby audit missing %s: %s", marker, rawAudit)
		}
	}
	for _, forbidden := range []string{"lobby-room-password", "meet-jwt-secret-value", jwt} {
		if forbidden != "" && strings.Contains(rawAudit, forbidden) {
			t.Fatalf("lobby audit leaked %q: %s", forbidden, rawAudit)
		}
	}
}

func TestSharedMeetLobbyNormalOwnerModerationAndNonOwnerForbidden(t *testing.T) {
	e := newEnv(t)
	backend, backendSrv := newTestMeetService(t)
	adapter, now := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)
	e.srv.RegisterSharedMeetRoutes()
	meetingPath := "/api/v1/tenants/acme/shared-services/meet/meetings"

	// Two non-admin users whose only permission is shared/meet/create.
	createMember := func(name, email, password string) (string, string) {
		t.Helper()
		st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
			"name": name, "email": email, "password": password,
		}, nil)
		if st != 201 {
			t.Fatalf("create user %s=%d %v", email, st, user)
		}
		uid := user["uid"].(string)
		token, _, err := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return uid, token
	}
	ownerUID, ownerToken := createMember("Normal Meet Owner", "normal.owner@example.test", "password123")
	otherUID, otherToken := createMember("Other Meet User", "other.meet@example.test", "password123")
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "meet-creator-only", "permissions": []string{"shared/meet/create"},
	}, nil); st != 201 {
		t.Fatalf("create role=%d %v", st, body)
	}
	for _, uid := range []string{ownerUID, otherUID} {
		if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
			"principalUid": uid, "role": "meet-creator-only", "scopeType": "tenant", "scopeUid": e.ten.UID,
		}, nil); st != 201 {
			t.Fatalf("assign role %s=%d %v", uid, st, body)
		}
	}

	st, created, _ := e.do("POST", meetingPath, ownerToken, map[string]any{
		"title": "Owned by normal user", "lobby": true, "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("normal owner create=%d %v", st, created)
	}
	uid := created["uid"].(string)
	room := created["room"].(string)
	lobbyPath := meetingPath + "/" + uid + "/lobby"
	backend.seedLobby(room,
		sharedservices.MeetingLobbyRequest{ID: "guest-1", Name: "Guest One", Nick: "guest-1", RequestedAt: now},
		sharedservices.MeetingLobbyRequest{ID: "guest-2", Name: "Guest Two", Nick: "guest-2", RequestedAt: now.Add(time.Second)},
	)

	// The non-admin creator is recognized as owner and can list/approve/deny.
	st, lobby, _ := e.do("GET", lobbyPath, ownerToken, nil, nil)
	if st != 200 || lobby["available"] != true || lobby["lobbyModeration"] != true {
		t.Fatalf("normal owner lobby list=%d %v", st, lobby)
	}
	requests, _ := lobby["requests"].([]any)
	if len(requests) != 2 {
		t.Fatalf("normal owner requests=%v", lobby["requests"])
	}
	for _, raw := range requests {
		item := raw.(map[string]any)
		if item["id"] == ownerUID || item["id"] == "owner" {
			t.Fatalf("owner appears in own pending list: %v", lobby["requests"])
		}
	}
	if strings.Contains(mustJSON(lobby), ownerUID) {
		t.Fatalf("owner identity leaked in pending list: %v", lobby)
	}
	// Another non-owner (even with shared/meet/create) receives 403 everywhere.
	if st, _, _ := e.do("GET", lobbyPath, otherToken, nil, nil); st != 403 {
		t.Fatalf("other user lobby list=%d", st)
	}
	if st, _, _ := e.do("POST", lobbyPath+"/guest-1/approve", otherToken, nil, nil); st != 403 {
		t.Fatalf("other user lobby approve=%d", st)
	}
	if st, _, _ := e.do("POST", lobbyPath+"/guest-1/deny", otherToken, nil, nil); st != 403 {
		t.Fatalf("other user lobby deny=%d", st)
	}
	if actions := backend.actions(); len(actions) != 0 {
		t.Fatalf("non-owner action reached backend: %v", actions)
	}
	st, approved, _ := e.do("POST", lobbyPath+"/guest-1/approve", ownerToken, nil, nil)
	if st != 200 || approved["status"] != "Succeeded" || approved["action"] != "approve" {
		t.Fatalf("normal owner approve=%d %v", st, approved)
	}
	st, denied, _ := e.do("POST", lobbyPath+"/guest-2/deny", ownerToken, nil, nil)
	if st != 200 || denied["status"] != "Succeeded" || denied["action"] != "deny" {
		t.Fatalf("normal owner deny=%d %v", st, denied)
	}
	if actions := backend.actions(); len(actions) != 2 || actions[0] != "approve:"+room+":guest-1" || actions[1] != "deny:"+room+":guest-2" {
		t.Fatalf("normal owner backend actions=%v", actions)
	}
	if st, lobby, _ := e.do("GET", lobbyPath, ownerToken, nil, nil); st != 200 || len(lobby["requests"].([]any)) != 0 {
		t.Fatalf("normal owner lobby after actions=%d %v", st, lobby)
	}
}

func TestSharedMeetListOwnerScopeForCreateOnlyUsers(t *testing.T) {
	e := newEnv(t)
	backend, backendSrv := newTestMeetService(t)
	adapter, now := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)
	e.srv.RegisterSharedMeetRoutes()
	meetingPath := "/api/v1/tenants/acme/shared-services/meet/meetings"

	createMember := func(name, email, password string) (string, string) {
		t.Helper()
		st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
			"name": name, "email": email, "password": password,
		}, nil)
		if st != 201 {
			t.Fatalf("create user %s=%d %v", email, st, user)
		}
		uid := user["uid"].(string)
		token, _, err := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return uid, token
	}
	assignRole := func(roleName string, permissions []string, userUIDs ...string) {
		t.Helper()
		if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
			"name": roleName, "permissions": permissions,
		}, nil); st != 201 {
			t.Fatalf("create role %s=%d %v", roleName, st, body)
		}
		for _, uid := range userUIDs {
			if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
				"principalUid": uid, "role": roleName, "scopeType": "tenant", "scopeUid": e.ten.UID,
			}, nil); st != 201 {
				t.Fatalf("assign role %s to %s=%d %v", roleName, uid, st, body)
			}
		}
	}
	userAUID, tokenA := createMember("Meet Owner A", "meet.owner.a@example.test", "password123")
	userBUID, tokenB := createMember("Meet Owner B", "meet.owner.b@example.test", "password123")
	assignRole("meet-creator-list-only", []string{"shared/meet/create"}, userAUID, userBUID)

	st, createdA, _ := e.do("POST", meetingPath, tokenA, map[string]any{
		"title": "Owner A active", "lobby": true, "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create A=%d %v", st, createdA)
	}
	st, createdB, _ := e.do("POST", meetingPath, tokenB, map[string]any{
		"title": "Owner B active", "lobby": true, "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create B=%d %v", st, createdB)
	}
	uidA, uidB := createdA["uid"].(string), createdB["uid"].(string)
	roomA := createdA["room"].(string)
	backend.seedLobby(roomA, sharedservices.MeetingLobbyRequest{
		ID: "guest-a", Name: "Guest A", Nick: "guest-a", RequestedAt: now,
	})

	// Expired meetings owned by A and B remain hidden from normal owners.
	expiredAUID, _ := domain.NewUID()
	expiredBUID, _ := domain.NewUID()
	for _, item := range []domain.SharedMeeting{
		{UID: expiredAUID, TenantUID: e.ten.UID, OwnerPrincipalUID: userAUID, Room: "mc-a-expired", Title: "A expired", Lobby: true, ExpiresAt: now.Add(-time.Minute), CreatedAt: now.Add(-2 * time.Hour)},
		{UID: expiredBUID, TenantUID: e.ten.UID, OwnerPrincipalUID: userBUID, Room: "mc-b-expired", Title: "B expired", Lobby: true, ExpiresAt: now.Add(-time.Minute), CreatedAt: now.Add(-2 * time.Hour)},
	} {
		if _, err := e.st.CreateSharedMeeting(context.Background(), item); err != nil {
			t.Fatal(err)
		}
	}

	listMeetingUIDs := func(token string, query string) (int, map[string]bool, map[string]any) {
		t.Helper()
		st, body, _ := e.do("GET", meetingPath+query, token, nil, nil)
		ids := map[string]bool{}
		if st == 200 {
			for _, raw := range body["items"].([]any) {
				ids[raw.(map[string]any)["uid"].(string)] = true
			}
		}
		return st, ids, body
	}

	// shared/meet/create-only user A sees only own active meeting.
	st, idsA, bodyA := listMeetingUIDs(tokenA, "")
	if st != 200 || len(idsA) != 1 || !idsA[uidA] || idsA[uidB] || idsA[expiredAUID] {
		t.Fatalf("owner A list=%d ids=%v body=%v", st, idsA, bodyA)
	}
	// includeExpired stays admin-only (settings/manage) for create-only users.
	if st, _, _ := listMeetingUIDs(tokenA, "?includeExpired=true"); st != 403 {
		t.Fatalf("owner A includeExpired=%d", st)
	}
	if st, _, _ := listMeetingUIDs(tokenA, "?includeExpired=1"); st != 403 {
		t.Fatalf("owner A includeExpired=1=%d", st)
	}
	// A can open their own meeting detail and lobby moderation.
	if st, detail, _ := e.do("GET", meetingPath+"/"+uidA, tokenA, nil, nil); st != 200 || detail["uid"] != uidA {
		t.Fatalf("owner A detail=%d %v", st, detail)
	}
	if st, lobby, _ := e.do("GET", meetingPath+"/"+uidA+"/lobby", tokenA, nil, nil); st != 200 || lobby["available"] != true || len(lobby["requests"].([]any)) != 1 {
		t.Fatalf("owner A lobby=%d %v", st, lobby)
	}

	// User B sees only own active meeting and cannot access A's detail/lobby.
	st, idsB, bodyB := listMeetingUIDs(tokenB, "")
	if st != 200 || len(idsB) != 1 || !idsB[uidB] || idsB[uidA] || idsB[expiredBUID] {
		t.Fatalf("owner B list=%d ids=%v body=%v", st, idsB, bodyB)
	}
	if st, _, _ := e.do("GET", meetingPath+"/"+uidA, tokenB, nil, nil); st != 403 {
		t.Fatalf("owner B detail A=%d", st)
	}
	if st, _, _ := e.do("GET", meetingPath+"/"+uidA+"/lobby", tokenB, nil, nil); st != 403 {
		t.Fatalf("owner B lobby A=%d", st)
	}
	if st, _, _ := e.do("POST", meetingPath+"/"+uidA+"/lobby/guest-a/approve", tokenB, nil, nil); st != 403 {
		t.Fatalf("owner B approve A=%d", st)
	}

	// Tenant-wide listing for settings/read is unchanged (active only), while
	// settings/manage/admin includes expired meetings.
	st, ownerIDs, ownerBody := listMeetingUIDs(e.ownerToken, "")
	if st != 200 || !ownerIDs[uidA] || !ownerIDs[uidB] || ownerIDs[expiredAUID] || ownerIDs[expiredBUID] {
		t.Fatalf("admin default list=%d ids=%v body=%v", st, ownerIDs, ownerBody)
	}
	st, ownerAllIDs, ownerAllBody := listMeetingUIDs(e.ownerToken, "?includeExpired=true")
	if st != 200 || !ownerAllIDs[uidA] || !ownerAllIDs[uidB] || !ownerAllIDs[expiredAUID] || !ownerAllIDs[expiredBUID] {
		t.Fatalf("admin includeExpired=%d ids=%v body=%v", st, ownerAllIDs, ownerAllBody)
	}
	st, readerIDs, readerBody := listMeetingUIDs(e.readerToken, "")
	if st != 200 || !readerIDs[uidA] || !readerIDs[uidB] || readerIDs[expiredAUID] {
		t.Fatalf("reader list=%d ids=%v body=%v", st, readerIDs, readerBody)
	}
	if st, _, _ := listMeetingUIDs(e.readerToken, "?includeExpired=true"); st != 403 {
		t.Fatalf("reader includeExpired=%d", st)
	}
	// settings/manage alone is sufficient for tenant-wide listing and includeExpired.
	manageUID, manageToken := createMember("Meet Manager", "meet.manager@example.test", "password123")
	assignRole("meet-settings-manager", []string{"settings/manage"}, manageUID)
	st, manageIDs, manageBody := listMeetingUIDs(manageToken, "")
	if st != 200 || !manageIDs[uidA] || !manageIDs[uidB] || manageIDs[expiredAUID] {
		t.Fatalf("manager default list=%d ids=%v body=%v", st, manageIDs, manageBody)
	}
	st, manageAllIDs, manageAllBody := listMeetingUIDs(manageToken, "?includeExpired=true")
	if st != 200 || !manageAllIDs[uidA] || !manageAllIDs[expiredAUID] || !manageAllIDs[expiredBUID] {
		t.Fatalf("manager includeExpired=%d ids=%v body=%v", st, manageAllIDs, manageAllBody)
	}
}

func TestSharedMeetLobbyUnavailableFallbackAndAuthorization(t *testing.T) {
	e := newEnv(t)
	backend, backendSrv := newTestMeetService(t)
	backend.lobbyUnsupported = true
	adapter, _ := newTestMeetAdapter(t, backendSrv.URL)
	e.srv.SetSharedMeetAdapter(adapter)
	e.srv.RegisterSharedMeetRoutes()
	meetingPath := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, created, _ := e.do("POST", meetingPath, e.ownerToken, map[string]any{
		"title": "External Meet", "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, created)
	}
	lobbyPath := meetingPath + "/" + created["uid"].(string) + "/lobby"
	st, lobby, _ := e.do("GET", lobbyPath, e.ownerToken, nil, nil)
	if st != 200 || lobby["available"] != false || lobby["lobbyModeration"] != false ||
		lobby["capability"] != sharedservices.MeetingCapabilityLobbyModeration {
		t.Fatalf("unavailable lobby=%d %v", st, lobby)
	}
	if requests, ok := lobby["requests"].([]any); !ok || len(requests) != 0 {
		t.Fatalf("unavailable lobby requests=%v", lobby["requests"])
	}
	if st, _, _ := e.do("GET", lobbyPath, e.readerToken, nil, nil); st != 403 {
		t.Fatalf("non-owner unavailable lobby list=%d", st)
	}
	if st, body, _ := e.do("POST", lobbyPath+"/guest-1/approve", e.ownerToken, nil, nil); st != 503 {
		t.Fatalf("unavailable approve=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", lobbyPath+"/guest-1/deny", e.ownerToken, nil, nil); st != 503 {
		t.Fatalf("unavailable deny=%d %v", st, body)
	}
	// Without any configured adapter the same honest unavailable state is returned.
	e.srv.SetSharedMeetAdapter(nil)
	st, legacyCreated, _ := e.do("POST", meetingPath, e.ownerToken, map[string]any{
		"title": "Legacy Meet", "expiresInMinutes": 60,
	}, nil)
	if st != 201 {
		t.Fatalf("legacy create=%d %v", st, legacyCreated)
	}
	legacyLobby := meetingPath + "/" + legacyCreated["uid"].(string) + "/lobby"
	st, lobby, _ = e.do("GET", legacyLobby, e.ownerToken, nil, nil)
	if st != 200 || lobby["available"] != false {
		t.Fatalf("legacy lobby=%d %v", st, lobby)
	}
	if st, _, _ := e.do("POST", legacyLobby+"/guest-1/deny", e.ownerToken, nil, nil); st != 503 {
		t.Fatalf("legacy deny=%d", st)
	}
}

func TestSharedMeetExpiredMeetingsFilterIncludeExpiredAndCleanup(t *testing.T) {
	e := newEnv(t)
	srv := e.srv
	srv.RegisterSharedMeetRoutes()
	st, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("me=%d %v", st, me)
	}
	ownerUID := me["uid"].(string)
	now := time.Now().UTC()
	expiredUID, _ := domain.NewUID()
	activeUID, _ := domain.NewUID()
	expiredMeeting := domain.SharedMeeting{
		UID: expiredUID, TenantUID: e.ten.UID, OwnerPrincipalUID: ownerUID,
		Room: "mc-expired-room", Title: "Expired", Lobby: true,
		ExpiresAt: now.Add(-time.Minute), CreatedAt: now.Add(-2 * time.Hour),
	}
	if _, err := e.st.CreateSharedMeeting(context.Background(), expiredMeeting); err != nil {
		t.Fatal(err)
	}
	activeMeeting := domain.SharedMeeting{
		UID: activeUID, TenantUID: e.ten.UID, OwnerPrincipalUID: ownerUID,
		Room: "mc-active-room", Title: "Active", Lobby: true,
		ExpiresAt: now.Add(time.Hour), CreatedAt: now,
	}
	if _, err := e.st.CreateSharedMeeting(context.Background(), activeMeeting); err != nil {
		t.Fatal(err)
	}
	if err := srv.saveSharedMeetingMetadata(context.Background(), e.ten.UID, expiredUID, sharedMeetMetadata{
		Title: "Expired", Lobby: true, ExpiresAt: expiredMeeting.ExpiresAt, HasPassword: true, PasswordHash: "hash",
	}); err != nil {
		t.Fatal(err)
	}
	srv.storeSharedMeetingPassword(context.Background(), e.ten.UID, expiredUID, "expired-room-password")

	path := "/api/v1/tenants/acme/shared-services/meet/meetings"
	st, list, _ := e.do("GET", path, e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 1 || list["items"].([]any)[0].(map[string]any)["uid"] != activeUID {
		t.Fatalf("default list=%d %v", st, list)
	}
	// The reader keeps settings/read but cannot request expired meetings.
	st, readerList, _ := e.do("GET", path, e.readerToken, nil, nil)
	if st != 200 || len(readerList["items"].([]any)) != 1 {
		t.Fatalf("reader default list=%d %v", st, readerList)
	}
	if st, _, _ := e.do("GET", path+"?includeExpired=true", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader includeExpired=%d", st)
	}
	st, adminList, _ := e.do("GET", path+"?includeExpired=true", e.ownerToken, nil, nil)
	if st != 200 || len(adminList["items"].([]any)) != 2 {
		t.Fatalf("includeExpired list=%d %v", st, adminList)
	}
	// Lobby moderation refuses expired meetings even for the owner.
	if st, _, _ := e.do("GET", path+"/"+expiredUID+"/lobby", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("expired lobby=%d", st)
	}
	cleaned, err := srv.CleanupExpiredSharedMeetings(context.Background(), e.ten.UID, now)
	if err != nil || cleaned != 1 {
		t.Fatalf("cleanup=%d err=%v", cleaned, err)
	}
	cleaned, err = srv.CleanupExpiredSharedMeetings(context.Background(), e.ten.UID, now)
	if err != nil || cleaned != 0 {
		t.Fatalf("idempotent cleanup=%d err=%v", cleaned, err)
	}
	items, err := e.st.ListSharedMeetings(context.Background(), e.ten.UID)
	if err != nil || len(items) != 1 || items[0].UID != activeUID {
		t.Fatalf("store after cleanup=%v err=%v", items, err)
	}
	if _, err := e.sec.Reveal(context.Background(), e.ten.UID, sharedMeetingMetadataRef(expiredUID)); err == nil {
		t.Fatal("expired meeting metadata secret was not purged")
	}
	if _, err := e.sec.Reveal(context.Background(), e.ten.UID, sharedMeetingPasswordRef(expiredUID)); err == nil {
		t.Fatal("expired meeting password secret was not purged")
	}
	// Cleanup HTTP endpoint is admin-only and idempotent.
	secondExpiredUID, _ := domain.NewUID()
	if _, err := e.st.CreateSharedMeeting(context.Background(), domain.SharedMeeting{
		UID: secondExpiredUID, TenantUID: e.ten.UID, OwnerPrincipalUID: ownerUID,
		Room: "mc-expired-two", Title: "Expired Two", Lobby: false,
		ExpiresAt: now.Add(-time.Minute), CreatedAt: now.Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("POST", path+"/cleanup", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader cleanup=%d", st)
	}
	st, cleanupBody, _ := e.do("POST", path+"/cleanup", e.ownerToken, nil, nil)
	if st != 200 || cleanupBody["cleaned"].(float64) != 1 {
		t.Fatalf("cleanup endpoint=%d %v", st, cleanupBody)
	}
	st, cleanupBody, _ = e.do("POST", path+"/cleanup", e.ownerToken, nil, nil)
	if st != 200 || cleanupBody["cleaned"].(float64) != 0 {
		t.Fatalf("second cleanup endpoint=%d %v", st, cleanupBody)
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
