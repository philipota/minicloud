package sharedservices

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeMeetBackend struct {
	t        *testing.T
	mu       sync.Mutex
	requests []recordedRequest
	policies map[string]map[string]any
	revoked  []string
	fail     bool
	echo     string
}

func newFakeMeetBackend(t *testing.T) (*fakeMeetBackend, *httptest.Server) {
	t.Helper()
	f := &fakeMeetBackend{t: t, policies: make(map[string]map[string]any)}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeMeetBackend) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := readAll(r)
	f.mu.Lock()
	f.requests = append(f.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Body: body})
	fail, echo := f.fail, f.echo
	f.mu.Unlock()
	if fail {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(echo))
		return
	}
	if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/rooms/") && strings.HasSuffix(r.URL.Path, "/policy") {
		room := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/rooms/"), "/policy")
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.policies[room] = payload
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/rooms/") && strings.HasSuffix(r.URL.Path, "/revoke") {
		room := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/rooms/"), "/revoke")
		f.mu.Lock()
		f.revoked = append(f.revoked, room)
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}

func readAll(r *http.Request) ([]byte, error) {
	var buf [8192]byte
	var out []byte
	for {
		n, err := r.Body.Read(buf[:])
		out = append(out, buf[:n]...)
		if err != nil {
			break
		}
	}
	return out, nil
}

func testMeetAdapter(t *testing.T, baseURL, secret string, now time.Time) *MeetAdapter {
	t.Helper()
	adapter, err := NewMeetAdapter(MeetConfig{
		HTTP:      HTTPOptions{BaseURL: baseURL, BearerToken: "meet-admin-secret"},
		Audience:  "jitsi",
		Issuer:    "minicloud",
		Domain:    "meet.example.test",
		JWTSecret: secret,
		Clock:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

func decodeJWT(t *testing.T, raw string) (map[string]any, map[string]any) {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("malformed JWT %q", raw)
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var header, claims map[string]any
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		t.Fatal(err)
	}
	return header, claims
}

func TestJitsiJWTHS256ClaimsAndVerification(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	const signingValue = "jitsi-signing-secret-value"
	adapter := testMeetAdapter(t, "https://unused.invalid", signingValue, now)
	expires := now.Add(90 * time.Minute)
	token, claims, err := adapter.IssueMeetingJWT(JitsiTokenRequest{
		Room: "mc-room-1", ExpiresAt: expires, PrincipalUID: "user-1",
		Name: "Alice", Email: "alice@example.test", Moderator: true,
	})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	header, payload := decodeJWT(t, token)
	if header["alg"] != "HS256" || header["typ"] != "JWT" {
		t.Fatalf("header=%v", header)
	}
	if payload["aud"] != "jitsi" || payload["iss"] != "minicloud" || payload["sub"] != "meet.example.test" || payload["room"] != "mc-room-1" {
		t.Fatalf("claims=%v", payload)
	}
	if int64(payload["exp"].(float64)) != expires.Unix() {
		t.Fatalf("exp=%v want %d", payload["exp"], expires.Unix())
	}
	user, ok := payload["context"].(map[string]any)["user"].(map[string]any)
	if !ok || user["id"] != "user-1" || user["name"] != "Alice" || user["email"] != "alice@example.test" || user["moderator"] != true {
		t.Fatalf("context.user=%v", payload["context"])
	}
	if claims.JTI == "" || payload["jti"] != claims.JTI {
		t.Fatalf("jti missing: %v", payload)
	}
	// Verify HS256 signature independently.
	parts := strings.Split(token, ".")
	mac := hmac.New(sha256.New, []byte(signingValue))
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	wantSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if parts[2] != wantSig {
		t.Fatalf("signature mismatch")
	}
	verified, err := adapter.VerifyMeetingJWT(token)
	if err != nil || verified.Room != "mc-room-1" || verified.Context.User == nil || verified.Context.User.ID != "user-1" {
		t.Fatalf("verify=%+v err=%v", verified, err)
	}
	// Tampering or wrong signingValue is rejected.
	tampered := token[:len(token)-2] + "xx"
	if _, err := adapter.VerifyMeetingJWT(tampered); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("tampered err=%v", err)
	}
	if _, err := VerifyJitsiJWT(JitsiJWTConfig{Secret: "other-signing-secret", Audience: "jitsi", Issuer: "minicloud", Subject: "meet.example.test"}, now, token); err == nil {
		t.Fatal("wrong signingValue accepted")
	}
	// Expiration is enforced.
	if _, err := VerifyJitsiJWT(JitsiJWTConfig{Secret: signingValue, Audience: "jitsi", Issuer: "minicloud", Subject: "meet.example.test"}, expires.Add(time.Second), token); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expired err=%v", err)
	}
	// No signingValue or token leaked in verification errors.
	_, err = adapter.VerifyMeetingJWT(token + "broken")
	if err == nil || strings.Contains(err.Error(), signingValue) || strings.Contains(err.Error(), token) {
		t.Fatalf("verification error leaked signingValue/token: %v", err)
	}
	// Token-specific revocation.
	if err := adapter.RevokeToken(claims.JTI); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.VerifyMeetingJWT(token); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("revoked token err=%v", err)
	}
}

func TestMeetAdapterCreateMeetingPolicyAndRevocation(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	backend, srv := newFakeMeetBackend(t)
	const signingValue = "jitsi-signing-secret-value"
	adapter := testMeetAdapter(t, srv.URL, signingValue, now)
	lobby := true
	access, err := adapter.CreateMeeting(context.Background(), MeetingRequest{
		UID: "meeting-1", TenantUID: "tenant-1", OwnerPrincipalUID: "user-1",
		OwnerName: "Alice", OwnerEmail: "alice@example.test", Title: "Weekly call",
		Room: "mc-room-1", Lobby: &lobby, Password: "room-password-secret",
		ExpiresInMinutes: 60, MaxParticipants: 15,
	})
	if err != nil {
		t.Fatalf("create meeting: %v", err)
	}
	if access.Room != "mc-room-1" || access.JoinURL != "https://meet.example.test/mc-room-1" ||
		access.ExpiresAt != now.Add(time.Hour) || !access.Lobby || !access.HasPassword ||
		access.MaxParticipants != 15 || access.ModeratorJWT == "" ||
		!strings.Contains(access.ModeratorURL, "jwt=") {
		t.Fatalf("meeting access=%+v", access)
	}
	backend.mu.Lock()
	policy := backend.policies["mc-room-1"]
	requests := append([]recordedRequest(nil), backend.requests...)
	backend.mu.Unlock()
	if policy == nil {
		t.Fatal("policy was not configured")
	}
	if policy["lobby"] != true || policy["password"] != "room-password-secret" || policy["requiresPassword"] != true ||
		policy["maxParticipants"].(float64) != 15 || policy["moderator"] != true ||
		policy["title"] != "Weekly call" || policy["ownerPrincipalUid"] != "user-1" {
		t.Fatalf("policy=%v", policy)
	}
	expiresAt, err := time.Parse(time.RFC3339, policy["expiresAt"].(string))
	if err != nil || !expiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("policy expiry=%v err=%v", policy["expiresAt"], err)
	}
	if len(requests) != 1 || requests[0].Method != http.MethodPut || requests[0].Path != "/api/v1/rooms/mc-room-1/policy" || requests[0].Auth != "Bearer meet-admin-secret" {
		t.Fatalf("policy request=%+v", requests)
	}
	claims, err := adapter.VerifyMeetingJWT(access.ModeratorJWT)
	if err != nil || claims.Room != "mc-room-1" || claims.Context.User == nil || !claims.Context.User.Moderator {
		t.Fatalf("moderator claims=%+v err=%v", claims, err)
	}
	// Password and JWT never appear in returned JSON or formatted output.
	raw, _ := json.Marshal(access)
	if strings.Contains(string(raw), "room-password-secret") || strings.Contains(string(raw), access.ModeratorJWT) {
		t.Fatalf("meeting JSON leaked signingValue: %s", raw)
	}
	if strings.Contains(access.String(), access.ModeratorJWT) || strings.Contains(access.String(), "room-password-secret") {
		t.Fatalf("meeting String leaked signingValue: %s", access.String())
	}
	// Revocation invalidates the token and calls the backend.
	if err := adapter.RevokeMeeting(context.Background(), "mc-room-1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := adapter.VerifyMeetingJWT(access.ModeratorJWT); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("revoked meeting token err=%v", err)
	}
	if _, _, err := adapter.IssueMeetingJWT(JitsiTokenRequest{Room: "mc-room-1", ExpiresAt: now.Add(time.Hour), PrincipalUID: "user-1"}); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("issuing token for revoked room err=%v", err)
	}
	backend.mu.Lock()
	revoked := append([]string(nil), backend.revoked...)
	backend.mu.Unlock()
	if len(revoked) != 1 || revoked[0] != "mc-room-1" {
		t.Fatalf("backend revoked=%v", revoked)
	}
	// Token expiration is enforced by the same adapter.
	second, err := adapter.CreateMeeting(context.Background(), MeetingRequest{
		TenantUID: "tenant-1", OwnerPrincipalUID: "user-1", Title: "Second",
		Room: "mc-room-2", ExpiresInMinutes: 5,
	})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	if _, err := VerifyJitsiJWT(JitsiJWTConfig{Secret: signingValue, Audience: "jitsi", Issuer: "minicloud", Subject: "meet.example.test"}, now.Add(5*time.Minute), second.ModeratorJWT); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expired meeting token err=%v", err)
	}
}

func TestModeratorURLUsesFragment(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	_, srv := newFakeMeetBackend(t)
	adapter := testMeetAdapter(t, srv.URL, "jitsi-signing-secret-value", now)
	access, err := adapter.CreateMeeting(context.Background(), MeetingRequest{
		UID: "meeting-1", TenantUID: "tenant-1", OwnerPrincipalUID: "user-1",
		OwnerName: "Alice", Title: "Fragment room", Room: "mc-frag",
		ExpiresInMinutes: 60, MaxParticipants: 10,
	})
	if err != nil {
		t.Fatalf("create meeting: %v", err)
	}
	if !strings.Contains(access.ModeratorURL, "#jwt=") {
		t.Fatalf("moderator URL must use fragment #jwt=: %q", access.ModeratorURL)
	}
	if strings.Contains(access.ModeratorURL, "?jwt=") {
		t.Fatalf("moderator URL must not use query ?jwt=: %q", access.ModeratorURL)
	}
	if strings.Contains(access.JoinURL, "jwt=") {
		t.Fatalf("guest join URL must never carry the JWT: %q", access.JoinURL)
	}
}

func TestMeetAdapterValidationAndSecretRedactionOnErrors(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	backend, srv := newFakeMeetBackend(t)
	const signingValue = "jitsi-signing-secret-value"
	adapter := testMeetAdapter(t, srv.URL, signingValue, now)
	base := MeetingRequest{TenantUID: "t1", OwnerPrincipalUID: "u1", Title: "Title", Room: "mc-room-ok"}
	// Disabled or anonymous users cannot create meetings.
	disabled := base
	disabled.OwnerDisabled = true
	if _, err := adapter.CreateMeeting(context.Background(), disabled); err == nil {
		t.Fatal("disabled owner accepted")
	}
	anonymous := base
	anonymous.OwnerPrincipalUID = ""
	if _, err := adapter.CreateMeeting(context.Background(), anonymous); err == nil {
		t.Fatal("anonymous owner accepted")
	}
	// Duration and quota bounds.
	tooShort := base
	tooShort.ExpiresInMinutes = 4
	if _, err := adapter.CreateMeeting(context.Background(), tooShort); err == nil {
		t.Fatal("meeting shorter than 5 minutes accepted")
	}
	tooLong := base
	tooLong.ExpiresInMinutes = 481
	if _, err := adapter.CreateMeeting(context.Background(), tooLong); err == nil {
		t.Fatal("meeting longer than 480 minutes accepted")
	}
	tooMany := base
	tooMany.MaxParticipants = MaxHomelabParticipants + 1
	if _, err := adapter.CreateMeeting(context.Background(), tooMany); err == nil {
		t.Fatal("meeting over homelab participant quota accepted")
	}
	if _, err := adapter.CreateMeeting(context.Background(), MeetingRequest{
		TenantUID: "t1", OwnerPrincipalUID: "u1", Title: "Bad room", Room: "../escape",
	}); err == nil {
		t.Fatal("unsafe room name accepted")
	}
	// Backend error echoing password/signingValue must stay sanitized.
	backend.mu.Lock()
	backend.fail = true
	backend.echo = `{"password":"room-password-secret","secret":"` + signingValue + `"}`
	backend.mu.Unlock()
	lobby := false
	_, err := adapter.CreateMeeting(context.Background(), MeetingRequest{
		TenantUID: "t1", OwnerPrincipalUID: "u1", Title: "Title", Room: "mc-room-3",
		Lobby: &lobby, Password: "room-password-secret", ExpiresInMinutes: 30,
	})
	if err == nil {
		t.Fatal("expected backend error")
	}
	if strings.Contains(err.Error(), "room-password-secret") || strings.Contains(err.Error(), signingValue) {
		t.Fatalf("backend error leaked signingValue: %v", err)
	}
	if _, err := NewMeetAdapter(MeetConfig{HTTP: HTTPOptions{BaseURL: srv.URL}, JWTSecret: ""}); err == nil {
		t.Fatal("empty JWT signingValue accepted")
	}
}

func TestMeetAdapterLobbyModerationCapabilityAndUnavailableFallback(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	backend, srv := newFakeMeetBackend(t)
	adapter := testMeetAdapter(t, srv.URL, "jitsi-signing-secret-value", now)
	var paths []string
	var mu sync.Mutex
	// Reuse the helper server for policy, and add a dedicated lobby handler for
	// the capability endpoints.
	lobbySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.EscapedPath())
		mu.Unlock()
		if r.URL.Path == "/api/v1/rooms/mc-room-1/lobby" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"requests":[{"id":"guest-1","name":"Guest","nick":"guest-1","requestedAt":"2026-12-23T10:00:00Z"}]}`))
			return
		}
		if r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/approve") || strings.HasSuffix(r.URL.Path, "/deny")) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer lobbySrv.Close()
	lobbyAdapter := testMeetAdapter(t, lobbySrv.URL, "jitsi-signing-secret-value", now)
	requests, err := lobbyAdapter.ListLobby(context.Background(), "mc-room-1")
	if err != nil || len(requests) != 1 || requests[0].ID != "guest-1" || requests[0].Name != "Guest" {
		t.Fatalf("ListLobby=%+v err=%v", requests, err)
	}
	if err := lobbyAdapter.ApproveLobby(context.Background(), "mc-room-1", "guest-1"); err != nil {
		t.Fatalf("ApproveLobby=%v", err)
	}
	if err := lobbyAdapter.DenyLobby(context.Background(), "mc-room-1", "guest-2"); err != nil {
		t.Fatalf("DenyLobby=%v", err)
	}
	mu.Lock()
	gotPaths := append([]string(nil), paths...)
	mu.Unlock()
	wantPaths := []string{
		"GET /api/v1/rooms/mc-room-1/lobby",
		"POST /api/v1/rooms/mc-room-1/lobby/guest-1/approve",
		"POST /api/v1/rooms/mc-room-1/lobby/guest-2/deny",
	}
	if strings.Join(gotPaths, "|") != strings.Join(wantPaths, "|") {
		t.Fatalf("lobby paths=%v want=%v", gotPaths, wantPaths)
	}
	if _, err := lobbyAdapter.ListLobby(context.Background(), "../bad"); err == nil {
		t.Fatal("invalid room accepted")
	}
	if err := lobbyAdapter.ApproveLobby(context.Background(), "mc-room-1", "../bad"); err == nil {
		t.Fatal("invalid lobby request id accepted")
	}
	// External backends without the native lobby endpoints yield the explicit
	// unavailable sentinel instead of a raw upstream error.
	_ = backend
	if _, err := adapter.ListLobby(context.Background(), "mc-room-1"); !errors.Is(err, ErrLobbyModerationUnavailable) {
		t.Fatalf("unsupported backend err=%v", err)
	}
}
