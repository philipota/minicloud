package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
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
