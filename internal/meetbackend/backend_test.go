package meetbackend

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/version"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newTestBackend(t *testing.T, clock *testClock) (*Backend, string) {
	t.Helper()
	dir := t.TempDir()
	backend, err := New(Config{
		Token:         "meet-backend-secret",
		InternalToken: "meet-internal-secret",
		DataDir:       dir,
		Clock:         clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return backend, dir
}

func doRequest(t *testing.T, handler http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func doFormRequest(t *testing.T, handler http.Handler, method, path, token string, values url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestBackendContractPersistenceFilesAndAccountLifecycle(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	backend, dir := newTestBackend(t, clock)
	handler := backend.Handler()

	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/health", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated health=%d", rec.Code)
	}
	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/health", "meet-backend-secret", nil); rec.Code != http.StatusOK {
		t.Fatalf("health=%d %s", rec.Code, rec.Body.String())
	}
	accountPayload := map[string]any{
		"serviceId": "meet", "externalId": "tenant-1:alice@meet.example.test",
		"tenantUid": "tenant-1", "principalUid": "user-1", "name": "Alice",
		"email": "alice@example.test", "groups": []string{"users"}, "roles": []string{},
		"disabled": false, "jid": "tenant-1:alice@meet.example.test",
	}
	if rec := doRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+url.PathEscape("tenant-1:alice@meet.example.test"), "meet-backend-secret", accountPayload); rec.Code != http.StatusNoContent {
		t.Fatalf("put account=%d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape("tenant-1:alice@meet.example.test")+"/disable", "meet-backend-secret", map[string]bool{"disabled": true}); rec.Code != http.StatusNoContent {
		t.Fatalf("disable account=%d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, handler, http.MethodDelete, "/api/v1/accounts/"+url.PathEscape("tenant-1:alice@meet.example.test"), "meet-backend-secret", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete account=%d %s", rec.Code, rec.Body.String())
	}
	statePath := filepath.Join(dir, defaultStateFile)
	info, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("state mode=%o", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(dir)
	if err != nil || dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("data dir mode=%v err=%v", dirInfo, err)
	}
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"meet-backend-secret", "meet-internal-secret", "room-password-secret"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("state file leaked %q", secret)
		}
	}
}

func TestBackendRoomPolicyInternalConferenceRevocationAndExpiryPersist(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	backend, dir := newTestBackend(t, clock)
	handler := backend.Handler()
	expiresAt := clock.Now().Add(90 * time.Minute)
	policyPayload := map[string]any{
		"uid": "meeting-1", "room": "mc-room-1", "tenantUid": "tenant-1",
		"ownerPrincipalUid": "user-1", "title": "Weekly call", "lobby": true,
		"password": "room-password-secret", "requiresPassword": true, "moderator": true,
		"maxParticipants": 15, "expiresAt": expiresAt,
	}
	if rec := doRequest(t, handler, http.MethodPut, "/api/v1/rooms/mc-room-1/policy", "meet-backend-secret", policyPayload); rec.Code != http.StatusOK {
		t.Fatalf("put policy=%d %s", rec.Code, rec.Body.String())
	}
	// Reservation form endpoint used by Prosody mod_reservations.
	rec := doFormRequest(t, handler, http.MethodPost, "/internal/jitsi/conference", "meet-internal-secret", url.Values{
		"name": {"mc-room-1"}, "start_time": {formatJavaTime(clock.Now())}, "mail_owner": {"owner@meet.jitsi"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("conference form=%d %s", rec.Code, rec.Body.String())
	}
	var conf conferenceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &conf); err != nil {
		t.Fatal(err)
	}
	if conf.ID != "mc-room-1" || conf.Name != "mc-room-1" || conf.MailOwner != "owner@meet.jitsi" ||
		conf.Duration != reservationDurationSeconds || conf.MaxOccupants != 15 || !conf.Lobby || conf.Password != "room-password-secret" {
		t.Fatalf("conference=%+v", conf)
	}
	// Internal endpoints reject the contract bearer token and vice versa.
	if rec := doFormRequest(t, handler, http.MethodPost, "/internal/jitsi/conference", "meet-backend-secret", url.Values{"name": {"mc-room-1"}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("internal token check=%d", rec.Code)
	}
	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/health", "meet-internal-secret", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("contract token check=%d", rec.Code)
	}
	// Active room check returns current policy.
	rec = doRequest(t, handler, http.MethodPost, "/internal/jitsi/rooms/check", "meet-internal-secret", map[string]any{"rooms": []string{"mc-room-1", "unknown"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("check=%d %s", rec.Code, rec.Body.String())
	}
	var check roomsCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &check); err != nil {
		t.Fatal(err)
	}
	if len(check.Missing) != 1 || check.Missing[0] != "unknown" || check.Policies["mc-room-1"].Password != "room-password-secret" || check.Policies["mc-room-1"].Lobby != true {
		t.Fatalf("check=%+v", check)
	}
	// Revocation is persistent across a fresh backend instance.
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/rooms/mc-room-1/revoke", "meet-backend-secret", nil); rec.Code != http.StatusOK {
		t.Fatalf("revoke=%d %s", rec.Code, rec.Body.String())
	}
	restarted, err := New(Config{Token: "meet-backend-secret", InternalToken: "meet-internal-secret", DataDir: dir, Clock: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	restartedHandler := restarted.Handler()
	if rec := doFormRequest(t, restartedHandler, http.MethodPost, "/internal/jitsi/conference", "meet-internal-secret", url.Values{"name": {"mc-room-1"}}); rec.Code != http.StatusForbidden {
		t.Fatalf("revoked conference after restart=%d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, restartedHandler, http.MethodGet, "/internal/jitsi/conference/mc-room-1", "meet-internal-secret", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("revoked GET after restart=%d", rec.Code)
	}
	if rec := doRequest(t, restartedHandler, http.MethodPut, "/api/v1/rooms/mc-room-1/policy", "meet-backend-secret", policyPayload); rec.Code != http.StatusConflict {
		t.Fatalf("policy after revoke=%d %s", rec.Code, rec.Body.String())
	}
	check = restarted.checkRooms([]string{"mc-room-1"})
	if len(check.Revoked) != 1 || check.Revoked[0] != "mc-room-1" {
		t.Fatalf("revoked check=%+v", check)
	}
	// Expiration is enforced with the injected clock.
	expiring := map[string]any{
		"room": "mc-room-exp", "tenantUid": "tenant-1", "ownerPrincipalUid": "user-1",
		"title": "Short", "lobby": false, "maxParticipants": 5, "expiresAt": clock.Now().Add(10 * time.Minute),
	}
	if rec := doRequest(t, restartedHandler, http.MethodPut, "/api/v1/rooms/mc-room-exp/policy", "meet-backend-secret", expiring); rec.Code != http.StatusOK {
		t.Fatalf("put expiring=%d %s", rec.Code, rec.Body.String())
	}
	clock.Advance(11 * time.Minute)
	if rec := doFormRequest(t, restartedHandler, http.MethodPost, "/internal/jitsi/conference", "meet-internal-secret", url.Values{"name": {"mc-room-exp"}}); rec.Code != http.StatusForbidden {
		t.Fatalf("expired conference=%d %s", rec.Code, rec.Body.String())
	}
	check = restarted.checkRooms([]string{"mc-room-exp"})
	if len(check.Expired) != 1 || check.Expired[0] != "mc-room-exp" {
		t.Fatalf("expired check=%+v", check)
	}
	// State file stays 0600 and contains no bearer secrets.
	statePath := filepath.Join(dir, defaultStateFile)
	info, err := os.Stat(statePath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state mode err=%v info=%v", err, info)
	}
	raw, _ := os.ReadFile(statePath)
	if bytes.Contains(raw, []byte("meet-backend-secret")) || bytes.Contains(raw, []byte("meet-internal-secret")) {
		t.Fatal("state file contains bearer token")
	}
}

func TestBackendNativeLobbySyncListApproveDenyAndExpiry(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	backend, _ := newTestBackend(t, clock)
	handler := backend.Handler()
	putPolicy := func() {
		t.Helper()
		rec := doRequest(t, handler, http.MethodPut, "/api/v1/rooms/mc-lobby/policy", "meet-backend-secret", map[string]any{
			"uid": "meeting-lobby", "room": "mc-lobby", "tenantUid": "tenant-1",
			"ownerPrincipalUid": "user-1", "title": "Lobby call", "lobby": true,
			"password": "room-password-secret", "requiresPassword": true, "moderator": true,
			"maxParticipants": 10, "expiresAt": clock.Now().Add(30 * time.Minute),
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("put policy=%d %s", rec.Code, rec.Body.String())
		}
	}
	putPolicy()
	syncLobby := func(token string, rooms map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		return doRequest(t, handler, http.MethodPost, "/internal/jitsi/lobby/sync", token, map[string]any{"rooms": rooms})
	}
	// Tokens are strictly separated between the contract and Prosody APIs.
	if rec := syncLobby("meet-backend-secret", map[string]any{}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("sync with contract token=%d", rec.Code)
	}
	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/rooms/mc-lobby/lobby", "meet-internal-secret", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("lobby list with internal token=%d", rec.Code)
	}
	reports := map[string]any{
		"mc-lobby": []map[string]any{
			{"id": "guest-b", "name": "Bob", "nick": "guest-b"},
			{"id": "guest-a", "name": "Alice", "nick": "guest-a"},
			{"id": "bad id!", "name": "Ignored"},
			{"id": "guest-x", "name": "line\nbreak"},
		},
	}
	rec := syncLobby("meet-internal-secret", reports)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync=%d %s", rec.Code, rec.Body.String())
	}
	var syncResp lobbySyncResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &syncResp); err != nil {
		t.Fatal(err)
	}
	if len(syncResp.Actions) != 0 {
		t.Fatalf("unexpected actions=%+v", syncResp.Actions)
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/rooms/mc-lobby/lobby", "meet-backend-secret", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list lobby=%d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "room-password-secret") || strings.Contains(rec.Body.String(), "user-1") {
		t.Fatalf("lobby list leaked secrets: %s", rec.Body.String())
	}
	var listed struct {
		Room     string         `json:"room"`
		Requests []LobbyRequest `json:"requests"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Room != "mc-lobby" || len(listed.Requests) != 3 {
		t.Fatalf("listed=%+v", listed)
	}
	for i, want := range []string{"guest-a", "guest-b", "guest-x"} {
		if listed.Requests[i].ID != want {
			t.Fatalf("request order[%d]=%s want %s", i, listed.Requests[i].ID, want)
		}
		if listed.Requests[i].RequestedAt.IsZero() {
			t.Fatalf("request %s missing requestedAt", want)
		}
	}
	if listed.Requests[1].Name != "Bob" || listed.Requests[2].Name != "" {
		t.Fatalf("request names=%+v", listed.Requests)
	}
	// Approve guest-a: it disappears from the list immediately, and the action
	// is delivered exactly once to Prosody.
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/rooms/mc-lobby/lobby/guest-a/approve", "meet-backend-secret", nil); rec.Code != http.StatusOK {
		t.Fatalf("approve=%d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/rooms/mc-lobby/lobby", "meet-backend-secret", nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	if len(listed.Requests) != 2 {
		t.Fatalf("approved request still listed: %+v", listed.Requests)
	}
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/rooms/mc-lobby/lobby/guest-a/approve", "meet-backend-secret", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("double approve=%d", rec.Code)
	}
	rec = syncLobby("meet-internal-secret", map[string]any{"mc-lobby": reports["mc-lobby"]})
	if rec.Code != http.StatusOK {
		t.Fatalf("sync after approve=%d", rec.Code)
	}
	syncResp = lobbySyncResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &syncResp)
	if len(syncResp.Actions["mc-lobby"]) != 1 || syncResp.Actions["mc-lobby"][0].RequestID != "guest-a" || syncResp.Actions["mc-lobby"][0].Action != "approve" {
		t.Fatalf("approve action=%+v", syncResp.Actions)
	}
	// While the guest is still reported, the resolved request stays hidden and
	// the action is not replayed.
	rec = syncLobby("meet-internal-secret", map[string]any{"mc-lobby": reports["mc-lobby"]})
	syncResp = lobbySyncResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &syncResp)
	if len(syncResp.Actions["mc-lobby"]) != 0 {
		t.Fatalf("approve replayed=%+v", syncResp.Actions)
	}
	// Guest-a leaves the lobby; deny guest-b.
	afterApprove := []map[string]any{
		{"id": "guest-b", "name": "Bob", "nick": "guest-b"},
		{"id": "guest-x", "name": "line\nbreak"},
	}
	rec = syncLobby("meet-internal-secret", map[string]any{"mc-lobby": afterApprove})
	syncResp = lobbySyncResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &syncResp)
	if len(syncResp.Actions["mc-lobby"]) != 0 {
		t.Fatalf("stale actions=%+v", syncResp.Actions)
	}
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/rooms/mc-lobby/lobby/guest-b/deny", "meet-backend-secret", nil); rec.Code != http.StatusOK {
		t.Fatalf("deny=%d %s", rec.Code, rec.Body.String())
	}
	rec = syncLobby("meet-internal-secret", map[string]any{"mc-lobby": afterApprove})
	syncResp = lobbySyncResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &syncResp)
	if len(syncResp.Actions["mc-lobby"]) != 1 || syncResp.Actions["mc-lobby"][0].RequestID != "guest-b" || syncResp.Actions["mc-lobby"][0].Action != "deny" {
		t.Fatalf("deny action=%+v", syncResp.Actions)
	}
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/rooms/mc-lobby/lobby/missing/deny", "meet-backend-secret", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing deny=%d", rec.Code)
	}
	// Empty sync clears stale lobby state.
	rec = syncLobby("meet-internal-secret", map[string]any{"mc-lobby": []map[string]any{}})
	if rec.Code != http.StatusOK {
		t.Fatalf("empty sync=%d", rec.Code)
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/rooms/mc-lobby/lobby", "meet-backend-secret", nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	if len(listed.Requests) != 0 {
		t.Fatalf("lobby not cleared: %+v", listed.Requests)
	}
	// Unknown room is 404; revoked and expired rooms are 403 for lobby APIs.
	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/rooms/mc-unknown/lobby", "meet-backend-secret", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown lobby=%d", rec.Code)
	}
	clock.Advance(31 * time.Minute)
	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/rooms/mc-lobby/lobby", "meet-backend-secret", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expired lobby=%d", rec.Code)
	}
	putPolicy()
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/rooms/mc-lobby/revoke", "meet-backend-secret", nil); rec.Code != http.StatusOK {
		t.Fatalf("revoke=%d", rec.Code)
	}
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/rooms/mc-lobby/lobby/guest-a/deny", "meet-backend-secret", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("revoked lobby=%d", rec.Code)
	}
}

func TestBackendLobbySyncAcceptsLuaEmptyObjectAndMultiRoomSnapshot(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	backend, _ := newTestBackend(t, clock)
	handler := backend.Handler()
	for _, room := range []string{"mc-alpha", "mc-beta"} {
		rec := doRequest(t, handler, http.MethodPut, "/api/v1/rooms/"+room+"/policy", "meet-backend-secret", map[string]any{
			"uid": "meeting-" + room, "room": room, "tenantUid": "tenant-1",
			"ownerPrincipalUid": "user-1", "title": "Lobby " + room, "lobby": true,
			"maxParticipants": 10, "expiresAt": clock.Now().Add(30 * time.Minute),
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("put policy %s=%d %s", room, rec.Code, rec.Body.String())
		}
	}
	rawSync := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/internal/jitsi/lobby/sync", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer meet-internal-secret")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	list := func(room string) []LobbyRequest {
		t.Helper()
		rec := doRequest(t, handler, http.MethodGet, "/api/v1/rooms/"+room+"/lobby", "meet-backend-secret", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s=%d %s", room, rec.Code, rec.Body.String())
		}
		var payload struct {
			Requests []LobbyRequest `json:"requests"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return payload.Requests
	}
	// Multi-room real JSON payload containing an empty array and non-empty arrays.
	if rec := rawSync(`{"rooms":{"mc-alpha":[],"mc-beta":[{"id":"guest-b","name":"Bob","nick":"guest-b"}]}}`); rec.Code != http.StatusOK {
		t.Fatalf("empty array sync=%d %s", rec.Code, rec.Body.String())
	}
	if got := list("mc-alpha"); len(got) != 0 {
		t.Fatalf("alpha should be empty: %+v", got)
	}
	if got := list("mc-beta"); len(got) != 1 || got[0].ID != "guest-b" {
		t.Fatalf("beta requests=%+v", got)
	}
	if rec := rawSync(`{"rooms":{"mc-alpha":[{"id":"guest-a","name":"Alice","nick":"guest-a"}],"mc-beta":[{"id":"guest-b","name":"Bob","nick":"guest-b"}]}}`); rec.Code != http.StatusOK {
		t.Fatalf("multi-room sync=%d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/rooms/mc-alpha/lobby/guest-a/approve", "meet-backend-secret", nil); rec.Code != http.StatusOK {
		t.Fatalf("approve guest-a=%d %s", rec.Code, rec.Body.String())
	}
	if got := list("mc-alpha"); len(got) != 0 {
		t.Fatalf("approved request still listed: %+v", got)
	}
	// lua-cjson encodes an empty Lua table as {}; accept that real shape while
	// clearing the room's resolved state and preserving the other room.
	if rec := rawSync(`{"rooms":{"mc-alpha":{},"mc-beta":[{"id":"guest-b","name":"Bob","nick":"guest-b"}]}}`); rec.Code != http.StatusOK {
		t.Fatalf("lua empty object sync=%d %s", rec.Code, rec.Body.String())
	}
	if got := list("mc-alpha"); len(got) != 0 {
		t.Fatalf("alpha should stay clear after empty object: %+v", got)
	}
	if got := list("mc-beta"); len(got) != 1 || got[0].ID != "guest-b" {
		t.Fatalf("beta lost after empty object sync: %+v", got)
	}
	// Re-adding the guest after the empty-object sync proves its resolved
	// marker was cleared (it is a fresh request, not permanently suppressed).
	if rec := rawSync(`{"rooms":{"mc-alpha":[{"id":"guest-a","name":"Alice","nick":"guest-a"}],"mc-beta":[]}}`); rec.Code != http.StatusOK {
		t.Fatalf("reappearing guest sync=%d %s", rec.Code, rec.Body.String())
	}
	if got := list("mc-alpha"); len(got) != 1 || got[0].ID != "guest-a" {
		t.Fatalf("alpha re-request after empty sync=%+v", got)
	}
	if got := list("mc-beta"); len(got) != 0 {
		t.Fatalf("beta not cleared by empty array: %+v", got)
	}
	if rec := rawSync(`{"rooms":{"mc-alpha":{"bad":"shape"}}}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid room payload=%d %s", rec.Code, rec.Body.String())
	}
}

func TestRevokeRoomScrubsPasswordAndResponsesNoStore(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	backend, dir := newTestBackend(t, clock)
	handler := backend.Handler()

	rec := doRequest(t, handler, http.MethodPut, "/api/v1/rooms/mc-scrub/policy", "meet-backend-secret", map[string]any{
		"uid": "meeting-scrub", "room": "mc-scrub", "tenantUid": "tenant-1",
		"ownerPrincipalUid": "user-1", "title": "Scrub me", "lobby": true,
		"password": "room-password-secret", "requiresPassword": true, "moderator": true,
		"maxParticipants": 15, "expiresAt": clock.Now().Add(time.Hour),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put policy=%d %s", rec.Code, rec.Body.String())
	}
	// The JSON responses carry no-store/Pragma so passwords never cache.
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Pragma") != "no-cache" {
		t.Fatalf("policy response headers cache=%q pragma=%q", rec.Header().Get("Cache-Control"), rec.Header().Get("Pragma"))
	}
	backend.mu.Lock()
	hasPassword := backend.state.Rooms["mc-scrub"].Password != ""
	backend.mu.Unlock()
	if !hasPassword {
		t.Fatal("password was not stored before revoke")
	}

	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/rooms/mc-scrub/revoke", "meet-backend-secret", nil); rec.Code != http.StatusOK {
		t.Fatalf("revoke=%d %s", rec.Code, rec.Body.String())
	}
	backend.mu.Lock()
	policy, present := backend.state.Rooms["mc-scrub"]
	_, revoked := backend.state.Revoked["mc-scrub"]
	backend.mu.Unlock()
	if !present || !revoked {
		t.Fatalf("revocation tombstone missing: present=%v revoked=%v", present, revoked)
	}
	if policy.Password != "" || policy.RequiresPassword {
		t.Fatalf("revoked room still holds a password: %+v", policy)
	}
	// The scrub is durable across a restart.
	restarted, err := New(Config{Token: "meet-backend-secret", InternalToken: "meet-internal-secret", DataDir: dir, Clock: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	restarted.mu.Lock()
	persisted, ok := restarted.state.Rooms["mc-scrub"]
	restarted.mu.Unlock()
	if !ok || persisted.Password != "" {
		t.Fatalf("revoked room password not scrubbed after restart: %+v", persisted)
	}
}

func TestBackendRoomPolicyExpirationUpdatesAndLongReservation(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	backend, _ := newTestBackend(t, clock)
	handler := backend.Handler()
	putPolicy := func(expiresAt time.Time, password string, maxParticipants int) {
		t.Helper()
		rec := doRequest(t, handler, http.MethodPut, "/api/v1/rooms/mc-reschedule/policy", "meet-backend-secret", map[string]any{
			"uid": "meeting-reschedule", "room": "mc-reschedule", "tenantUid": "tenant-1",
			"ownerPrincipalUid": "user-1", "title": "Rescheduled call", "lobby": true,
			"password": password, "requiresPassword": password != "", "moderator": true,
			"maxParticipants": maxParticipants, "expiresAt": expiresAt,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("put policy=%d %s", rec.Code, rec.Body.String())
		}
	}
	originalExpiry := clock.Now().Add(30 * time.Minute)
	putPolicy(originalExpiry, "room-password-secret", 15)
	// The Jitsi reservation lifetime must outlive policy updates so
	// mod_reservations cannot destroy an extended active room early.
	rec := doFormRequest(t, handler, http.MethodPost, "/internal/jitsi/conference", "meet-internal-secret", url.Values{
		"name": {"mc-reschedule"}, "start_time": {formatJavaTime(clock.Now())},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("conference=%d %s", rec.Code, rec.Body.String())
	}
	var conf conferenceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &conf); err != nil {
		t.Fatal(err)
	}
	if conf.Duration < int((8 * time.Hour).Seconds()) {
		t.Fatalf("reservation duration=%d too short to survive extensions", conf.Duration)
	}
	check := backend.checkRooms([]string{"mc-reschedule"})
	if check.Policies["mc-reschedule"].ExpiresAtEpoch != originalExpiry.Unix() {
		t.Fatalf("original policy=%+v", check.Policies["mc-reschedule"])
	}
	// PATCH-style extension before the original expiry moves the authoritative
	// expiration; the room must stay active past the original timestamp.
	extendedExpiry := clock.Now().Add(120 * time.Minute)
	putPolicy(extendedExpiry, "room-password-2", 25)
	clock.Advance(31 * time.Minute)
	confRec := doFormRequest(t, handler, http.MethodPost, "/internal/jitsi/conference", "meet-internal-secret", url.Values{
		"name": {"mc-reschedule"},
	})
	if confRec.Code != http.StatusOK {
		t.Fatalf("extended conference past original expiry=%d %s", confRec.Code, confRec.Body.String())
	}
	check = backend.checkRooms([]string{"mc-reschedule"})
	policy, ok := check.Policies["mc-reschedule"]
	if !ok || policy.ExpiresAtEpoch != extendedExpiry.Unix() || policy.Password != "room-password-2" || policy.MaxParticipants != 25 {
		t.Fatalf("extended policy=%+v check=%+v", policy, check)
	}
	if len(check.Expired) != 0 {
		t.Fatalf("extended room reported expired: %+v", check)
	}
	// Shortening expiration is also returned live and expiry blocks access.
	shortExpiry := clock.Now().Add(10 * time.Minute)
	putPolicy(shortExpiry, "room-password-2", 25)
	clock.Advance(11 * time.Minute)
	check = backend.checkRooms([]string{"mc-reschedule"})
	if len(check.Expired) != 1 || check.Expired[0] != "mc-reschedule" {
		t.Fatalf("shortened expiry check=%+v", check)
	}
	if rec := doFormRequest(t, handler, http.MethodPost, "/internal/jitsi/conference", "meet-internal-secret", url.Values{
		"name": {"mc-reschedule"},
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("expired conference=%d %s", rec.Code, rec.Body.String())
	}
}

func TestBackendRequiresDistinctInternalToken(t *testing.T) {
	dir := t.TempDir()
	if _, err := New(Config{Token: "backend-token", DataDir: dir}); err == nil || !strings.Contains(err.Error(), "interne") {
		t.Fatalf("missing internal token err=%v", err)
	}
	if _, err := New(Config{Token: "same-token", InternalToken: "same-token", DataDir: dir}); err == nil || !strings.Contains(err.Error(), "distinct") {
		t.Fatalf("shared internal token err=%v", err)
	}
	t.Setenv("MEET_DATA_DIR", dir)
	t.Setenv("MEET_BACKEND_TOKEN", "backend-token")
	t.Setenv("MEET_INTERNAL_TOKEN", "")
	t.Setenv("MEET_BACKEND_TOKEN_FILE", "")
	t.Setenv("MEET_INTERNAL_TOKEN_FILE", "")
	if _, err := ConfigFromEnv(); err == nil || !strings.Contains(err.Error(), "MEET_INTERNAL_TOKEN") {
		t.Fatalf("missing env internal token err=%v", err)
	}
	t.Setenv("MEET_INTERNAL_TOKEN", "backend-token")
	if _, err := ConfigFromEnv(); err == nil || !strings.Contains(err.Error(), "distinct") {
		t.Fatalf("equal env tokens err=%v", err)
	}
	t.Setenv("MEET_INTERNAL_TOKEN", "internal-token")
	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Token != "backend-token" || cfg.InternalToken != "internal-token" {
		t.Fatalf("config tokens mismatch")
	}
}

func TestBackendDisablingAccountRevokesOwnedRooms(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	backend, _ := newTestBackend(t, clock)
	handler := backend.Handler()
	policy := map[string]any{
		"room": "mc-owned", "tenantUid": "tenant-1", "ownerPrincipalUid": "user-1",
		"title": "Owned", "lobby": true, "maxParticipants": 10,
		"expiresAt": clock.Now().Add(time.Hour),
	}
	if rec := doRequest(t, handler, http.MethodPut, "/api/v1/rooms/mc-owned/policy", "meet-backend-secret", policy); rec.Code != http.StatusOK {
		t.Fatalf("policy=%d", rec.Code)
	}
	account := map[string]any{
		"serviceId": "meet", "externalId": "tenant-1:user-1@meet.example.test",
		"tenantUid": "tenant-1", "principalUid": "user-1", "name": "User",
	}
	if rec := doRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+url.PathEscape("tenant-1:user-1@meet.example.test"), "meet-backend-secret", account); rec.Code != http.StatusNoContent {
		t.Fatalf("account=%d", rec.Code)
	}
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape("tenant-1:user-1@meet.example.test")+"/disable", "meet-backend-secret", map[string]bool{"disabled": true}); rec.Code != http.StatusNoContent {
		t.Fatalf("disable=%d", rec.Code)
	}
	if rec := doFormRequest(t, handler, http.MethodPost, "/internal/jitsi/conference", "meet-internal-secret", url.Values{"name": {"mc-owned"}}); rec.Code != http.StatusForbidden {
		t.Fatalf("owned room after disable=%d", rec.Code)
	}
}

func TestMeetAdapterIntegrationAgainstBackendAndJWT(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	clock := &testClock{now: now}
	backend, dir := newTestBackend(t, clock)
	server := httptest.NewServer(backend.Handler())
	t.Cleanup(server.Close)
	adapter, err := sharedservices.NewMeetAdapter(sharedservices.MeetConfig{
		HTTP:      sharedservices.HTTPOptions{BaseURL: server.URL, BearerToken: "meet-backend-secret"},
		Audience:  "jitsi",
		Issuer:    "minicloud",
		Domain:    "meet.example.test",
		JWTSecret: "jitsi-signing-secret",
		PublicURL: "https://meet.example.test",
		Clock:     clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	lobby := true
	access, err := adapter.CreateMeeting(context.Background(), sharedservices.MeetingRequest{
		UID: "meeting-1", TenantUID: "tenant-1", OwnerPrincipalUID: "user-1",
		OwnerName: "Alice", OwnerEmail: "alice@example.test", Title: "Weekly call",
		Room: "mc-room-1", Lobby: &lobby, Password: "room-password-secret",
		ExpiresInMinutes: 60, MaxParticipants: 15,
	})
	if err != nil {
		t.Fatalf("create meeting: %v", err)
	}
	if access.ModeratorJWT == "" || !strings.Contains(access.ModeratorURL, "jwt=") || !access.HasPassword {
		t.Fatalf("access=%+v", access)
	}
	// Independently verify HS256 JWT claims (aud/iss/sub/room/context.user).
	parts := strings.Split(access.ModeratorJWT, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt parts=%d", len(parts))
	}
	payloadRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payloadRaw, &claims); err != nil {
		t.Fatal(err)
	}
	user := claims["context"].(map[string]any)["user"].(map[string]any)
	if claims["aud"] != "jitsi" || claims["iss"] != "minicloud" || claims["sub"] != "meet.example.test" ||
		claims["room"] != "mc-room-1" || user["moderator"] != true || user["id"] != "user-1" {
		t.Fatalf("claims=%v", claims)
	}
	if _, err := adapter.VerifyMeetingJWT(access.ModeratorJWT); err != nil {
		t.Fatalf("verify jwt: %v", err)
	}
	// Prosody reservation API sees the persisted policy.
	rec := doFormRequest(t, backend.Handler(), http.MethodPost, "/internal/jitsi/conference", "meet-internal-secret", url.Values{"name": {"mc-room-1"}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"lobby":true`) || !strings.Contains(rec.Body.String(), `"max_occupants":15`) {
		t.Fatalf("reservation=%d %s", rec.Code, rec.Body.String())
	}
	// Native lobby moderation round-trip: Prosody sync -> adapter list/approve
	// -> next sync delivers the real action.
	rec = doRequest(t, backend.Handler(), http.MethodPost, "/internal/jitsi/lobby/sync", "meet-internal-secret", map[string]any{
		"rooms": map[string]any{
			"mc-room-1": []map[string]any{{"id": "guest-1", "name": "Guest One", "nick": "guest-1"}},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("lobby sync=%d %s", rec.Code, rec.Body.String())
	}
	requests, err := adapter.ListLobby(context.Background(), "mc-room-1")
	if err != nil || len(requests) != 1 || requests[0].ID != "guest-1" || requests[0].Name != "Guest One" {
		t.Fatalf("adapter lobby list=%+v err=%v", requests, err)
	}
	if err := adapter.ApproveLobby(context.Background(), "mc-room-1", "guest-1"); err != nil {
		t.Fatalf("adapter approve=%v", err)
	}
	rec = doRequest(t, backend.Handler(), http.MethodPost, "/internal/jitsi/lobby/sync", "meet-internal-secret", map[string]any{
		"rooms": map[string]any{
			"mc-room-1": []map[string]any{{"id": "guest-1", "name": "Guest One", "nick": "guest-1"}},
		},
	})
	var lobbyActions lobbySyncResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &lobbyActions); err != nil {
		t.Fatal(err)
	}
	if len(lobbyActions.Actions["mc-room-1"]) != 1 || lobbyActions.Actions["mc-room-1"][0].RequestID != "guest-1" || lobbyActions.Actions["mc-room-1"][0].Action != "approve" {
		t.Fatalf("adapter lobby action=%+v", lobbyActions.Actions)
	}
	if err := adapter.RevokeMeeting(context.Background(), "mc-room-1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := adapter.VerifyMeetingJWT(access.ModeratorJWT); !errors.Is(err, sharedservices.ErrTokenRevoked) {
		t.Fatalf("revoked jwt err=%v", err)
	}
	// Persistent revocation in the backend survives a restart.
	restarted, err := New(Config{Token: "meet-backend-secret", InternalToken: "meet-internal-secret", DataDir: dir, Clock: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	if check := restarted.checkRooms([]string{"mc-room-1"}); len(check.Revoked) != 1 {
		t.Fatalf("persistent revoke=%+v", check)
	}
}

type fakePlatformRuntime struct {
	mu      sync.Mutex
	ensure  []cloudruntime.ServiceSpec
	deletes []string
	observe cloudruntime.ObservedState
}

func (f *fakePlatformRuntime) Ensure(_ context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensure = append(f.ensure, spec)
	return cloudruntime.ObservedState{Running: true}, nil
}

func (f *fakePlatformRuntime) Observe(_ context.Context, _ string) (cloudruntime.ObservedState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observe, nil
}

func (f *fakePlatformRuntime) Delete(_ context.Context, uid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, uid)
	return nil
}

func (f *fakePlatformRuntime) Logs(_ context.Context, _ string, _ int) ([]string, error) {
	return nil, nil
}

type fakePlatformSecrets struct {
	values map[string][]byte
}

func newFakePlatformSecrets() *fakePlatformSecrets {
	return &fakePlatformSecrets{values: map[string][]byte{}}
}

func (f *fakePlatformSecrets) Put(_ context.Context, _, _ string, ref string, plaintext []byte) (domain.Secret, error) {
	if _, ok := f.values[ref]; ok {
		return domain.Secret{}, store.ErrConflict
	}
	f.values[ref] = append([]byte(nil), plaintext...)
	return domain.Secret{}, nil
}

func (f *fakePlatformSecrets) Reveal(_ context.Context, _, ref string) ([]byte, error) {
	value, ok := f.values[ref]
	if !ok {
		return nil, store.ErrNotFound
	}
	return append([]byte(nil), value...), nil
}

func (f *fakePlatformSecrets) Rotate(_ context.Context, _, ref string, plaintext []byte) (domain.Secret, error) {
	f.values[ref] = append([]byte(nil), plaintext...)
	return domain.Secret{}, nil
}

func (f *fakePlatformSecrets) Delete(_ context.Context, _, ref string) error {
	delete(f.values, ref)
	return nil
}

func TestPlatformContainerSpecJitsiSidecarsSecretsAndPorts(t *testing.T) {
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	creds := PlatformSecrets{
		JWTSecret: "jwt-secret", BackendToken: "backend-token", InternalToken: "internal-token",
		JicofoPassword: "jicofo-password", JVBPassword: "jvb-password",
	}
	spec := PlatformContainerSpec(uid, creds, PlatformConfig{PublicURL: "https://meet.minicloud.ar-philipot.fr", JVBAdvertiseIPs: "203.0.113.10"})
	if spec.ResourceUID != uid || spec.Image != images.JitsiWeb || spec.Tenant != "global" ||
		spec.ServiceType != "saas" || spec.Service != "meet" || spec.Instance != "backend" {
		t.Fatalf("spec identity=%+v", spec)
	}
	if spec.MountSidecarBinary != PlatformSidecarBinaryPath || len(spec.Command) != 2 || spec.Command[1] != "meet-backend" {
		t.Fatalf("command/mount=%+v", spec)
	}
	if !spec.DisableIdentitySidecar || spec.NativeTLS {
		t.Fatal("dormant MSI sidecar must be disabled while the TLS sidecar stays enabled")
	}
	if spec.SecretEnv["MEET_BACKEND_TOKEN"] != "backend-token" || spec.SecretEnv["MEET_INTERNAL_TOKEN"] != "internal-token" {
		t.Fatalf("app secret env=%v", spec.SecretEnv)
	}
	if len(spec.Ports) != 3 {
		t.Fatalf("ports=%+v", spec.Ports)
	}
	api, web, jvb := spec.Ports[0], spec.Ports[1], spec.Ports[2]
	if api.Name != "api" || api.ContainerPort != 18090 || api.HostPort != 18091 || api.Protocol != "tcp" || api.NoTLS || api.BindAddress != "127.0.0.1" {
		t.Fatalf("api port=%+v", api)
	}
	if web.Name != "web" || web.ContainerPort != 8000 || web.HostPort != 18084 || web.Protocol != "tcp" || !web.NoTLS || web.BindAddress != "127.0.0.1" {
		t.Fatalf("web port=%+v", web)
	}
	if jvb.Name != "jvb" || jvb.ContainerPort != 10000 || jvb.HostPort != 10000 || jvb.Protocol != "udp" || !jvb.NoTLS || jvb.BindAddress != "0.0.0.0" {
		t.Fatalf("jvb port=%+v", jvb)
	}
	byName := map[string]cloudruntime.Sidecar{}
	for _, sidecar := range spec.Sidecars {
		byName[sidecar.Name] = sidecar
		if len(sidecar.Tmpfs) == 0 || len(sidecar.Volumes) == 0 {
			t.Fatalf("sidecar %s missing tmpfs/volumes: %+v", sidecar.Name, sidecar)
		}
	}
	for name, image := range map[string]string{
		"prosody": images.JitsiProsody, "jicofo": images.JitsiJicofo, "jvb": images.JitsiJVB, "web": images.JitsiWeb,
	} {
		sidecar, ok := byName[name]
		if !ok || sidecar.Image != image {
			t.Fatalf("sidecar %s image=%q", name, sidecar.Image)
		}
		wantUser := "0:0"
		if name == "prosody" {
			wantUser = ""
		}
		if sidecar.User != wantUser {
			t.Fatalf("sidecar %s user=%q, want %q", name, sidecar.User, wantUser)
		}
		for _, want := range []string{"CAP_CHOWN", "CAP_SETUID", "CAP_SETGID", "CAP_DAC_OVERRIDE"} {
			found := false
			for _, cap := range sidecar.Capabilities {
				if cap == want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("sidecar %s missing capability %s: %v", name, want, sidecar.Capabilities)
			}
		}
	}
	prosody := byName["prosody"]
	if prosody.User == "0:0" {
		t.Fatalf("prosody sidecar must use the shared non-root runtime user, got %q", prosody.User)
	}
	if prosody.Env["ENABLE_AUTH"] != "1" || prosody.Env["AUTH_TYPE"] != "jwt" ||
		prosody.Env["ENABLE_GUESTS"] != "0" || prosody.Env["XMPP_GUEST_DOMAIN"] != "guest.meet.jitsi" ||
		prosody.Env["JWT_APP_ID"] != "jitsi" || prosody.Env["JWT_ACCEPTED_ISSUERS"] != "minicloud" ||
		prosody.Env["JWT_ACCEPTED_AUDIENCES"] != "jitsi" || prosody.Env["JWT_ALLOW_EMPTY"] != "false" ||
		prosody.Env["ENABLE_LOBBY"] != "1" || prosody.Env["PROSODY_RESERVATION_ENABLED"] != "true" ||
		prosody.Env["XMPP_MUC_CONFIGURATION"] != "token_verification_require_token_for_moderation = true" ||
		prosody.Env["XMPP_MODULES"] != "minicloud_rooms,persistent_lobby,reservations" {
		t.Fatalf("prosody env=%v", prosody.Env)
	}
	if prosody.SecretEnv["JWT_APP_SECRET"] != "jwt-secret" ||
		prosody.SecretEnv["JICOFO_AUTH_PASSWORD"] != "jicofo-password" ||
		prosody.SecretEnv["JVB_AUTH_PASSWORD"] != "jvb-password" ||
		prosody.SecretEnv["MINICLOUD_MEET_INTERNAL_TOKEN"] != "internal-token" ||
		!strings.Contains(prosody.SecretEnv["XMPP_CONFIGURATION"], "reservations_api_prefix = \"http://127.0.0.1:18090/internal/jitsi\"") ||
		!strings.Contains(prosody.SecretEnv["XMPP_CONFIGURATION"], "reservations_enable_lobby_support = true") ||
		!strings.Contains(prosody.SecretEnv["XMPP_CONFIGURATION"], "Bearer internal-token") {
		t.Fatalf("prosody secret env=%v", prosody.SecretEnv)
	}
	if len(prosody.Files) != 1 || prosody.Files[0].Path != platformProsodyPluginPath || !strings.Contains(prosody.Files[0].Content, "muc-occupant-pre-join") {
		t.Fatalf("prosody plugin files=%+v", prosody.Files)
	}
	webSidecar := byName["web"]
	if webSidecar.Env["PUBLIC_URL"] != "https://meet.minicloud.ar-philipot.fr" || webSidecar.Env["DISABLE_HTTPS"] != "1" ||
		webSidecar.Env["ENABLE_GUESTS"] != "0" || webSidecar.Env["XMPP_GUEST_DOMAIN"] != "guest.meet.jitsi" ||
		webSidecar.Env["ENABLE_WELCOME_PAGE"] != "0" || webSidecar.Env["ENABLE_PREJOIN_PAGE"] != "0" ||
		webSidecar.Env["XMPP_BOSH_URL_BASE"] != "http://127.0.0.1:5280" {
		t.Fatalf("web env=%v", webSidecar.Env)
	}
	jicofo := byName["jicofo"]
	if jicofo.Env["ENABLE_AUTO_OWNER"] != "0" || jicofo.SecretEnv["JICOFO_AUTH_PASSWORD"] != "jicofo-password" {
		t.Fatalf("jicofo=%+v", jicofo)
	}
	jvbSidecar := byName["jvb"]
	if jvbSidecar.Env["JVB_PORT"] != "10000" || jvbSidecar.Env["JVB_ADVERTISE_IPS"] != "203.0.113.10" || jvbSidecar.Env["JVB_DISABLE_STUN"] != "1" || jvbSidecar.SecretEnv["JVB_AUTH_PASSWORD"] != "jvb-password" {
		t.Fatalf("jvb=%+v", jvbSidecar)
	}
}

func TestPlatformManagerEnsureSecretsFingerprintAndUIDChange(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	rt := &fakePlatformRuntime{observe: cloudruntime.ObservedState{Running: true}}
	secrets := newFakePlatformSecrets()
	mgr, err := NewPlatformManager(PlatformConfig{
		Runtime: rt, Secrets: secrets, StateDir: stateDir,
		PublicURL: "https://meet.minicloud.ar-philipot.fr",
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := mgr.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Deployed || result.Skipped || !platformUIDRE.MatchString(result.ResourceUID) {
		t.Fatalf("result=%+v", result)
	}
	if result.PodName != "minicloud-saas-global-meet-backend-"+result.ResourceUID[:8]+"-pod" ||
		result.BackendURL != "https://127.0.0.1:18091" || result.WebURL != "http://127.0.0.1:18084" ||
		result.JWTSecret == "" || result.BearerToken == "" || result.InternalToken == "" {
		t.Fatalf("result=%+v", result)
	}
	for _, ref := range []string{PlatformSecretRef, PlatformJWTSecretRef, PlatformInternalTokenRef, PlatformJicofoPasswordRef, PlatformJVBPasswordRef} {
		if len(secrets.values[ref]) == 0 {
			t.Fatalf("missing platform secret %s", ref)
		}
	}
	stateFile := filepath.Join(stateDir, "platform-meet.json")
	info, err := os.Stat(stateFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state mode/err=%v/%v", info, err)
	}
	rawState, _ := os.ReadFile(stateFile)
	for _, secret := range []string{result.JWTSecret, result.BearerToken, result.InternalToken, "jicofo-password"} {
		if secret != "" && bytes.Contains(rawState, []byte(secret)) {
			t.Fatalf("secret leaked in platform state")
		}
	}
	if len(rt.ensure) != 1 {
		t.Fatalf("ensure calls=%d", len(rt.ensure))
	}
	spec := rt.ensure[0]
	if spec.SecretEnv["MEET_BACKEND_TOKEN"] != result.BearerToken || len(spec.Sidecars) != 4 {
		t.Fatalf("deployed spec mismatch")
	}
	again, err := mgr.Ensure(ctx)
	if err != nil || !again.Skipped || again.Deployed || len(rt.ensure) != 1 {
		t.Fatalf("second ensure=%+v err=%v calls=%d", again, err, len(rt.ensure))
	}
	fresh, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: secrets, StateDir: stateDir, PublicURL: "https://meet.minicloud.ar-philipot.fr"})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := fresh.Ensure(ctx)
	if err != nil || !reloaded.Skipped || reloaded.ResourceUID != result.ResourceUID || reloaded.BearerToken != result.BearerToken || len(rt.ensure) != 1 {
		t.Fatalf("fresh ensure=%+v err=%v calls=%d", reloaded, err, len(rt.ensure))
	}
	rt.observe = cloudruntime.ObservedState{Running: false}
	restarted, err := fresh.Ensure(ctx)
	if err != nil || restarted.Skipped || !restarted.Deployed || len(rt.ensure) != 2 {
		t.Fatalf("restart ensure=%+v err=%v calls=%d", restarted, err, len(rt.ensure))
	}
	// Changing the public URL changes the fingerprint and redeploys.
	changed, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: secrets, StateDir: stateDir, PublicURL: "https://meet2.minicloud.ar-philipot.fr"})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := changed.Ensure(ctx); err != nil || !res.Deployed || len(rt.ensure) != 3 {
		t.Fatalf("changed ensure=%+v err=%v calls=%d", res, err, len(rt.ensure))
	}
	// Changing the resource UID deletes the previous pod.
	firstUID := result.ResourceUID
	secondUID := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4e"
	withUID, err := NewPlatformManager(PlatformConfig{Runtime: rt, Secrets: secrets, StateDir: stateDir, PublicURL: "https://meet.minicloud.ar-philipot.fr", ResourceUID: secondUID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := withUID.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rt.deletes) != 1 || rt.deletes[0] != firstUID {
		t.Fatalf("deletes=%v want [%s]", rt.deletes, firstUID)
	}
}

func TestPlatformManagerValidatesConfig(t *testing.T) {
	if _, err := NewPlatformManager(PlatformConfig{Secrets: newFakePlatformSecrets(), StateDir: t.TempDir()}); err == nil {
		t.Fatal("nil runtime accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, StateDir: t.TempDir()}); err == nil {
		t.Fatal("nil secrets accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, Secrets: newFakePlatformSecrets()}); err == nil {
		t.Fatal("empty state dir accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, Secrets: newFakePlatformSecrets(), StateDir: t.TempDir(), ResourceUID: "../bad"}); err == nil {
		t.Fatal("invalid resource UID accepted")
	}
	if _, err := NewPlatformManager(PlatformConfig{Runtime: &fakePlatformRuntime{}, Secrets: newFakePlatformSecrets(), StateDir: t.TempDir(), PublicURL: "not-a-url"}); err == nil {
		t.Fatal("invalid public URL accepted")
	}
	// Runtime validation must accept the generated Meet pod spec.
	creds := PlatformSecrets{JWTSecret: "j", BackendToken: "b", InternalToken: "i", JicofoPassword: "c", JVBPassword: "v"}
	spec := PlatformContainerSpec("0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d", creds, PlatformConfig{PublicURL: "https://meet.minicloud.ar-philipot.fr"})
	if err := cloudruntime.ValidateServiceSpec(spec); err != nil {
		t.Fatalf("generated spec rejected by runtime validation: %v", err)
	}
}

func TestPlatformFingerprintTracksRuntimeVersion(t *testing.T) {
	prev := version.Version
	t.Cleanup(func() { version.Version = prev })
	spec := PlatformContainerSpec("0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d", PlatformSecrets{}, PlatformConfig{JVBAdvertiseIPs: "90.9.28.201"})
	version.Version = "1.0.0-test-a"
	first := platformFingerprint(spec, PlatformSecrets{})
	version.Version = "1.0.0-test-b"
	second := platformFingerprint(spec, PlatformSecrets{})
	if first == second {
		t.Fatal("meet platform fingerprint did not change with runtime version")
	}
}
