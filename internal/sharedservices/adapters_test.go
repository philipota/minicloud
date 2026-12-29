package sharedservices

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/chatjid"
	"github.com/philipota/minicloud/internal/domain"
)

func writeTestFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

type recordedRequest struct {
	Method string
	Path   string
	Auth   string
	Body   []byte
}

type fakeAccountBackend struct {
	t        *testing.T
	mu       sync.Mutex
	accounts map[string]map[string]any
	requests []recordedRequest
	fail     bool
	echo     string
}

func newFakeAccountBackend(t *testing.T) (*fakeAccountBackend, *httptest.Server) {
	t.Helper()
	f := &fakeAccountBackend{t: t, accounts: make(map[string]map[string]any)}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeAccountBackend) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, recordedRequest{
		Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Body: body,
	})
	fail := f.fail
	echo := f.echo
	f.mu.Unlock()
	if fail {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(echo))
		return
	}
	const prefix = "/api/v1/accounts/"
	if r.URL.Path == "/api/v1/health" && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
		return
	}
	if strings.HasPrefix(r.URL.Path, prefix) {
		rest := strings.TrimPrefix(r.URL.Path, prefix)
		if r.Method == http.MethodPost && strings.HasSuffix(rest, "/credential") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"password":"one-time-chat-secret","websocketUrl":"wss://chat.example.test/xmpp-websocket"}`))
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(rest, "/disable") {
			id := strings.TrimSuffix(rest, "/disable")
			f.mu.Lock()
			account, ok := f.accounts[id]
			if ok {
				account["disabled"] = true
			}
			f.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodPut {
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			f.mu.Lock()
			f.accounts[rest] = payload
			f.mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodDelete {
			f.mu.Lock()
			_, ok := f.accounts[rest]
			delete(f.accounts, rest)
			f.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	http.NotFound(w, r)
}

func (f *fakeAccountBackend) lastRequest(method string) recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.requests) - 1; i >= 0; i-- {
		if f.requests[i].Method == method {
			return f.requests[i]
		}
	}
	return recordedRequest{}
}

func (f *fakeAccountBackend) account(id string) (map[string]any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	value, ok := f.accounts[id]
	return value, ok
}

func TestChatAdapterProvisionUpdateDisableDelete(t *testing.T) {
	backend, srv := newFakeAccountBackend(t)
	adapter, err := NewChatAdapter(ChatConfig{
		HTTP:   HTTPOptions{BaseURL: srv.URL, BearerToken: "chat-admin-secret"},
		Domain: "chat.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	account := Account{
		UID: "acct-1", TenantUID: "tenant-1", PrincipalUID: "user-1", ServiceID: ServiceChat,
		ExternalID: "tenant-1:alice", Name: "Alice", Email: "alice@example.test",
		Groups: []string{"family", "operators"}, Roles: []string{"member", "moderator"}, Status: "Active",
	}
	if err := adapter.Ensure(ctx, account); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	stored, ok := backend.account("tenant-1:alice")
	if !ok {
		t.Fatal("account not provisioned")
	}
	expectedJID, err := chatjid.CanonicalJID("tenant-1:alice", "chat.example.test")
	if err != nil {
		t.Fatal(err)
	}
	if stored["jid"] != expectedJID || stored["disabled"] != false || stored["email"] != "alice@example.test" {
		t.Fatalf("provisioned payload=%v want jid %q", stored, expectedJID)
	}
	if jid, _ := stored["jid"].(string); strings.Contains(jid, ":") || strings.Contains(jid, "@chat.example.test@") {
		t.Fatalf("canonical JID leaked external ID: %q", jid)
	}
	if got := backend.lastRequest(http.MethodPut); got.Auth != "Bearer chat-admin-secret" {
		t.Fatalf("auth header=%q", got.Auth)
	}
	groups, _ := stored["groups"].([]any)
	if len(groups) != 2 || groups[0] != "family" || groups[1] != "operators" {
		t.Fatalf("groups=%v", stored["groups"])
	}
	roles, _ := stored["roles"].([]any)
	if len(roles) != 2 || roles[0] != "member" || roles[1] != "moderator" {
		t.Fatalf("roles=%v", stored["roles"])
	}
	account.Groups = []string{"operators"}
	account.Name = "Alice Updated"
	if err := adapter.Update(ctx, account); err != nil {
		t.Fatalf("update: %v", err)
	}
	stored, _ = backend.account("tenant-1:alice")
	if stored["name"] != "Alice Updated" || len(stored["groups"].([]any)) != 1 {
		t.Fatalf("updated payload=%v", stored)
	}
	if err := adapter.Disable(ctx, account); err != nil {
		t.Fatalf("disable: %v", err)
	}
	stored, _ = backend.account("tenant-1:alice")
	if stored["disabled"] != true {
		t.Fatalf("disable did not propagate: %v", stored)
	}
	if err := adapter.Delete(ctx, account); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := backend.account("tenant-1:alice"); ok {
		t.Fatal("account still present after delete")
	}
	if err := adapter.Delete(ctx, account); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	if err := adapter.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if err := adapter.Ensure(ctx, account); err != nil {
		t.Fatalf("ensure before credential: %v", err)
	}
	credential, err := adapter.IssueCredential(ctx, account)
	if err != nil {
		t.Fatalf("issue credential: %v", err)
	}
	if credential.JID != expectedJID || credential.Password != "one-time-chat-secret" ||
		credential.Server != "chat.example.test" || credential.ClientPort != 5223 || !credential.DirectTLS ||
		credential.Localpart == "" || credential.PortalURL != "https://chat.example.test/" ||
		credential.WebSocketURL != "wss://chat.example.test/xmpp-websocket" ||
		credential.BOSHURL != "https://chat.example.test/http-bind" {
		t.Fatalf("credential=%+v", credential)
	}
	if got := backend.lastRequest(http.MethodPost); got.Method != http.MethodPost || !strings.HasSuffix(got.Path, "/credential") {
		t.Fatalf("credential request=%+v", got)
	}
}

func TestChatAdapterBackendErrorDoesNotLeakBearerToken(t *testing.T) {
	backend, srv := newFakeAccountBackend(t)
	const bearerValue = "chat-bearer-secret-never-log"
	adapter, err := NewChatAdapter(ChatConfig{HTTP: HTTPOptions{BaseURL: srv.URL, BearerToken: bearerValue}})
	if err != nil {
		t.Fatal(err)
	}
	backend.mu.Lock()
	backend.fail = true
	backend.echo = `{"error":"echo ` + bearerValue + `"}`
	backend.mu.Unlock()
	err = adapter.Ensure(context.Background(), Account{TenantUID: "t1", PrincipalUID: "u1", ExternalID: "t1:alice"})
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), bearerValue) {
		t.Fatalf("error leaked bearer bearerValue: %v", err)
	}
}

func TestDriveAdapterProvisionQuotaDisableDelete(t *testing.T) {
	backend, srv := newFakeAccountBackend(t)
	adapter, err := NewDriveAdapter(DriveConfig{
		HTTP:              HTTPOptions{BaseURL: srv.URL},
		DefaultQuotaBytes: 5 << 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	account := Account{
		TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceDrive,
		ExternalID: "t1:bob@drive.minicloud", Name: "Bob", Email: "bob@example.test",
		Status: "Active",
	}
	if err := adapter.Ensure(ctx, account); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	stored, ok := backend.account("t1:bob@drive.minicloud")
	if !ok {
		t.Fatal("drive account missing")
	}
	if stored["quotaBytes"].(float64) != float64(5<<30) || stored["personalSpace"] != true || stored["oidc"] != true || stored["disabled"] != false {
		t.Fatalf("drive payload=%v", stored)
	}
	driveRoles, ok := stored["roles"].([]any)
	if !ok || len(driveRoles) != 0 {
		t.Fatalf("drive roles must be empty array: %v", stored["roles"])
	}
	account.Quota = 20 << 30
	account.Email = "bob+new@example.test"
	if err := adapter.Update(ctx, account); err != nil {
		t.Fatalf("update: %v", err)
	}
	stored, _ = backend.account("t1:bob@drive.minicloud")
	if stored["quotaBytes"].(float64) != float64(20<<30) || stored["email"] != "bob+new@example.test" {
		t.Fatalf("drive update payload=%v", stored)
	}
	if err := adapter.Disable(ctx, account); err != nil {
		t.Fatalf("disable: %v", err)
	}
	stored, _ = backend.account("t1:bob@drive.minicloud")
	if stored["disabled"] != true {
		t.Fatalf("drive disable payload=%v", stored)
	}
	if err := adapter.Delete(ctx, account); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := backend.account("t1:bob@drive.minicloud"); ok {
		t.Fatal("drive account still present")
	}
	if err := adapter.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// Invalid quotas/domains are rejected before any network call.
	if _, err := NewDriveAdapter(DriveConfig{HTTP: HTTPOptions{BaseURL: srv.URL}, DefaultQuotaBytes: -1}); err == nil {
		t.Fatal("negative default quota accepted")
	}
	if _, err := NewChatAdapter(ChatConfig{HTTP: HTTPOptions{BaseURL: srv.URL}, Domain: "bad\ndomain"}); err == nil {
		t.Fatal("invalid chat domain accepted")
	}
	if err := adapter.Ensure(ctx, Account{TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceDrive}); err == nil {
		t.Fatal("empty external ID accepted")
	}
	if err := adapter.Ensure(ctx, Account{TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceMeet, ExternalID: "t1:x"}); err == nil {
		t.Fatal("wrong service accepted")
	}
}

func TestAccountFromDomainCopiesProfileFields(t *testing.T) {
	account := AccountFromDomain(domain.SharedServiceAccount{
		UID: "acct-1", TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceChat,
		ExternalID: "t1:alice", Status: "Active",
		Name: "Alice", Email: "alice@example.test",
		Groups: []string{"family", "operators"}, Roles: []string{"member"},
	})
	if account.Name != "Alice" || account.Email != "alice@example.test" {
		t.Fatalf("profile fields not copied: %+v", account)
	}
	if strings.Join(account.Groups, ",") != "family,operators" || strings.Join(account.Roles, ",") != "member" {
		t.Fatalf("groups/roles not copied: %+v", account)
	}
}

func TestAccountPayloadRolesAlwaysArray(t *testing.T) {
	payload := baseAccountPayload(ServiceChat, Account{
		TenantUID: "t1", PrincipalUID: "u1", ExternalID: "t1:alice",
	}, false)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if string(decoded["roles"]) != "[]" {
		t.Fatalf("nil roles encoded as %s, want [] (payload=%s)", decoded["roles"], raw)
	}
}

func TestMeetingAccessRedaction(t *testing.T) {
	access := MeetingAccess{
		Room: "mc-room", JoinURL: "https://meet.example.test/mc-room",
		ModeratorJWT: "jwt-secret-token", ModeratorURL: "https://meet.example.test/mc-room?jwt=jwt-secret-token",
	}
	if strings.Contains(fmt.Sprintf("%v", access), "jwt-secret-token") || strings.Contains(fmt.Sprintf("%+v", access), "jwt-secret-token") {
		t.Fatalf("fmt leaked moderator JWT: %v", access)
	}
	raw, _ := json.Marshal(access)
	if strings.Contains(string(raw), "jwt-secret-token") {
		t.Fatalf("JSON leaked moderator JWT: %s", raw)
	}
	var buf strings.Builder
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	logger.Info("meeting", "access", access)
	if strings.Contains(buf.String(), "jwt-secret-token") {
		t.Fatalf("slog leaked moderator JWT: %s", buf.String())
	}
}

// Ensure meet account lifecycle satisfies the shared Adapter contract too.
func TestMeetAdapterAccountLifecycle(t *testing.T) {
	backend, srv := newFakeAccountBackend(t)
	adapter, err := NewMeetAdapter(MeetConfig{
		HTTP:      HTTPOptions{BaseURL: srv.URL},
		Domain:    "meet.example.test",
		JWTSecret: "jitsi-secret",
		Clock:     func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	account := Account{
		TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceMeet,
		ExternalID: "t1:carol", Name: "Carol", Status: "Active",
	}
	if err := adapter.Ensure(context.Background(), account); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	stored, ok := backend.account("t1:carol")
	if !ok || stored["jid"] != "t1:carol@meet.example.test" {
		t.Fatalf("meet account=%v ok=%v", stored, ok)
	}
	if err := adapter.Disable(context.Background(), account); err != nil {
		t.Fatalf("disable: %v", err)
	}
	stored, _ = backend.account("t1:carol")
	if stored["disabled"] != true {
		t.Fatalf("meet disable=%v", stored)
	}
	if err := adapter.Delete(context.Background(), account); err != nil {
		t.Fatalf("delete: %v", err)
	}
}
