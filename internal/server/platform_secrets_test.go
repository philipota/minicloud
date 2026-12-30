package server

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPlatformServiceRotateSecretAuthenticatedAndAtomic(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	const ref = "secret://platform/vpn/backend-token"
	if _, err := e.sec.Put(ctx, "", "platform/vpn", ref, []byte("old-vpn-token")); err != nil {
		t.Fatal(err)
	}
	redeployed := false
	e.srv.platformRedeployHook = func(_ context.Context, serviceID string) error {
		if serviceID != "vpn" {
			t.Fatalf("redeploy service=%q", serviceID)
		}
		redeployed = true
		return nil
	}

	// Reader is denied (no unauthenticated or under-privileged mutation).
	st, body, _ := e.do("POST", "/api/v1/platform/services/vpn/rotate-secret", e.readerToken, nil, nil)
	if st != 403 {
		t.Fatalf("reader rotate status=%d body=%v", st, body)
	}

	// Owner rotates the VPN backend token.
	st, body, _ = e.do("POST", "/api/v1/platform/services/vpn/rotate-secret", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("owner rotate status=%d body=%v", st, body)
	}
	if body["rotated"].(float64) != 1 || body["service"] != "vpn" || body["restarted"] != true {
		t.Fatalf("rotate body=%v", body)
	}
	if !redeployed {
		t.Fatal("platform redeploy hook not invoked")
	}
	newVal, err := e.sec.Reveal(ctx, "", ref)
	if err != nil || string(newVal) == "old-vpn-token" {
		t.Fatalf("secret not rotated: %q err=%v", newVal, err)
	}

	// Audit records the rotation without the secret value.
	events, err := e.st.ListAudit(ctx, e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		if ev.Action == "platform.secrets.rotate" {
			found = true
			raw := mustJSON(ev)
			if strings.Contains(raw, "old-vpn-token") || strings.Contains(raw, string(newVal)) {
				t.Fatalf("audit leaked secret: %s", raw)
			}
		}
	}
	if !found {
		t.Fatal("platform.secrets.rotate audit event missing")
	}
}

func TestPlatformRotateMidRotationFailureRollsBack(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	refs := platformSecretRefsForService("chat")
	original := map[string]string{}
	for i, ref := range refs {
		val := "chat-original-" + string(rune('a'+i))
		if _, err := e.sec.Put(ctx, "", "platform/chat", ref, []byte(val)); err != nil {
			t.Fatal(err)
		}
		original[ref] = val
	}
	// Fail on the third ref so the first two are already rotated when the
	// rotation aborts; the rollback must restore them.
	failRef := refs[2]
	e.srv.platformSecretRotateHook = func(_ context.Context, ref string, value []byte) error {
		if ref == failRef {
			return errors.New("injected rotate failure")
		}
		_, err := e.sec.Rotate(ctx, "", ref, value)
		return err
	}

	st, _, _ := e.do("POST", "/api/v1/platform/services/chat/rotate-secret", e.ownerToken, nil, nil)
	if st != 500 {
		t.Fatalf("mid-rotation failure status=%d want 500", st)
	}
	for ref, want := range original {
		raw, err := e.sec.Reveal(ctx, "", ref)
		if err != nil || string(raw) != want {
			t.Fatalf("ref %s not restored: got=%q want=%q err=%v", ref, raw, want, err)
		}
	}
	// No success audit on partial rotation.
	events, err := e.st.ListAudit(ctx, e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Action == "platform.secrets.rotate" {
			t.Fatalf("unexpected success audit on partial rotation: %s", mustJSON(ev))
		}
	}
}

func TestPlatformRotateRedeployFailureRollsBack(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	const ref = "secret://platform/vpn/backend-token"
	if _, err := e.sec.Put(ctx, "", "platform/vpn", ref, []byte("old-vpn-token")); err != nil {
		t.Fatal(err)
	}
	e.srv.platformRedeployHook = func(_ context.Context, serviceID string) error {
		return errors.New("injected redeploy failure")
	}

	st, _, _ := e.do("POST", "/api/v1/platform/services/vpn/rotate-secret", e.ownerToken, nil, nil)
	if st != 502 {
		t.Fatalf("redeploy failure status=%d want 502", st)
	}
	raw, err := e.sec.Reveal(ctx, "", ref)
	if err != nil || string(raw) != "old-vpn-token" {
		t.Fatalf("secret not rolled back after redeploy failure: got=%q err=%v", raw, err)
	}
	events, err := e.st.ListAudit(ctx, e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Action == "platform.secrets.rotate" {
			t.Fatalf("unexpected success audit on redeploy failure: %s", mustJSON(ev))
		}
	}
}

func TestPlatformRedeployFailsClosedWhenNotWired(t *testing.T) {
	e := newEnv(t)
	const ref = "secret://platform/vpn/backend-token"
	if _, err := e.sec.Put(context.Background(), "", "platform/vpn", ref, []byte("old-vpn-token")); err != nil {
		t.Fatal(err)
	}
	// No platformRedeployHook and no SharedServices runtime: must fail closed
	// after the (successful) rotation, rolling the secret back.
	st, _, _ := e.do("POST", "/api/v1/platform/services/vpn/rotate-secret", e.ownerToken, nil, nil)
	if st != 502 {
		t.Fatalf("unwired redeploy status=%d want 502", st)
	}
	raw, err := e.sec.Reveal(context.Background(), "", ref)
	if err != nil || string(raw) != "old-vpn-token" {
		t.Fatalf("secret not rolled back when redeploy unwired: got=%q err=%v", raw, err)
	}
}

func TestPlatformServiceRotateSecretUnknownService(t *testing.T) {
	e := newEnv(t)
	st, _, _ := e.do("POST", "/api/v1/platform/services/unknown/rotate-secret", e.ownerToken, nil, nil)
	if st != 404 {
		t.Fatalf("unknown service status=%d", st)
	}
}

func TestPlatformSecretRefsForService(t *testing.T) {
	if got := platformSecretRefsForService("vpn"); len(got) != 1 || got[0] != "secret://platform/vpn/backend-token" {
		t.Fatalf("vpn refs=%v", got)
	}
	if got := platformSecretRefsForService("chat"); len(got) != 4 {
		t.Fatalf("chat refs=%v", got)
	}
	if got := platformSecretRefsForService("meet"); len(got) != 5 {
		t.Fatalf("meet refs=%v", got)
	}
	for _, ref := range platformSecretRefsForService("chat") {
		if !strings.HasPrefix(ref, "secret://platform/") {
			t.Fatalf("non-platform ref %q", ref)
		}
	}
	if got := platformSecretRefsForService("nope"); len(got) != 0 {
		t.Fatalf("unknown refs=%v", got)
	}
}
