package azurecompat

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/rbac"
)

func valkeyWriteCommand(conn net.Conn, args ...string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(arg), arg)
	}
	return writeFull(conn, []byte(b.String()))
}

func valkeyClientAuthenticate(conn net.Conn, username, token string) (string, error) {
	args := []string{"AUTH", token}
	if username != "" {
		args = []string{"AUTH", username, token}
	}
	if err := valkeyWriteCommand(conn, args...); err != nil {
		return "", err
	}
	line, err := gatewayReadLine(conn)
	if err != nil {
		return "", err
	}
	if line == "+OK" {
		return "", nil
	}
	message := strings.TrimPrefix(line, "-")
	return message, errors.New("valkey authentication rejected: " + message)
}

func valkeyClientHelloAuth(conn net.Conn, username, token string) error {
	if err := valkeyWriteCommand(conn, "HELLO", "3", "AUTH", username, token); err != nil {
		return err
	}
	for {
		line, err := gatewayReadLine(conn)
		if err != nil {
			return err
		}
		if strings.HasPrefix(line, "-") {
			return errors.New("valkey hello rejected: " + strings.TrimPrefix(line, "-"))
		}
		if line == "standalone" {
			return nil
		}
	}
}

func startGatewayCacheHarness(t *testing.T, verifier TokenVerifier, now time.Time) (*gatewayHarness, *gatewayEchoBackend) {
	t.Helper()
	backend := startGatewayEchoBackend(t)
	cacheGateway, err := NewCacheTokenGateway(CacheTokenGatewayConfig{
		Verifier:           verifier,
		Now:                func() time.Time { return now },
		RequiredPermission: string(rbac.ActionResourcesRead),
	})
	if err != nil {
		t.Fatalf("NewCacheTokenGateway: %v", err)
	}
	gw, err := NewCacheStreamGateway(StreamGatewayConfig{
		Protocol:         GatewayProtocolValkey,
		ListenAddress:    "127.0.0.1:0",
		BackendAddress:   backend.Addr(),
		HandshakeTimeout: time.Second,
		DialTimeout:      time.Second,
		IdleTimeout:      2 * time.Second,
		Now:              func() time.Time { return now },
	}, cacheGateway)
	if err != nil {
		t.Fatalf("NewCacheStreamGateway: %v", err)
	}
	return startExistingGatewayHarness(t, gw), backend
}

func TestGatewayCacheValkeyMSIAndSPN(t *testing.T) {
	now := gatewayTestNow()
	t.Run("msi AUTH token", func(t *testing.T) {
		const raw = "valkey-msi-secret-token"
		claims := gatewayTestCacheClaims(now, TokenKindMSI, "cache-msi-object", "", []string{AudienceCache}, "")
		h, backend := startGatewayCacheHarness(t, gatewayTestVerifier(map[string]TokenClaims{raw: claims}), now)
		conn := gatewayDial(t, h.addr)
		if message, err := valkeyClientAuthenticate(conn, "", raw); err != nil {
			t.Fatalf("valkey auth: %v (message=%q)", err, message)
		}
		if err := writeFull(conn, []byte("PING")); err != nil {
			t.Fatal(err)
		}
		echo := make([]byte, 4)
		if _, err := io.ReadFull(conn, echo); err != nil {
			t.Fatalf("read echo: %v", err)
		}
		if string(echo) != "PING" {
			t.Fatalf("echo=%q", echo)
		}
		if h.gw.Stats().Authenticated != 1 || h.gw.Stats().Failed != 0 || h.gw.Stats().Accepted != 1 {
			t.Fatalf("stats=%+v", h.gw.Stats())
		}
		if backend.Accepted() != 1 {
			t.Fatalf("backend accepts=%d", backend.Accepted())
		}
	})

	t.Run("spn AUTH username token", func(t *testing.T) {
		const raw = "valkey-spn-secret-token"
		claims := gatewayTestCacheClaims(now, TokenKindServicePrincipal, "cache-spn-object", "cache-spn-client", nil, AudienceCache+"/.default")
		h, backend := startGatewayCacheHarness(t, gatewayTestVerifier(map[string]TokenClaims{raw: claims}), now)
		conn := gatewayDial(t, h.addr)
		if message, err := valkeyClientAuthenticate(conn, "cache-spn-object", raw); err != nil {
			t.Fatalf("valkey auth: %v (message=%q)", err, message)
		}
		if err := writeFull(conn, []byte("PONG")); err != nil {
			t.Fatal(err)
		}
		echo := make([]byte, 4)
		if _, err := io.ReadFull(conn, echo); err != nil {
			t.Fatalf("read echo: %v", err)
		}
		if string(echo) != "PONG" {
			t.Fatalf("echo=%q", echo)
		}
		if backend.Accepted() != 1 {
			t.Fatalf("backend accepts=%d", backend.Accepted())
		}
	})

	t.Run("msi HELLO auth", func(t *testing.T) {
		const raw = "valkey-msi-hello-secret-token"
		claims := gatewayTestCacheClaims(now, TokenKindMSI, "cache-hello-object", "", []string{AudienceCache}, "")
		h, backend := startGatewayCacheHarness(t, gatewayTestVerifier(map[string]TokenClaims{raw: claims}), now)
		conn := gatewayDial(t, h.addr)
		if err := valkeyClientHelloAuth(conn, "cache-hello-object", raw); err != nil {
			t.Fatalf("valkey HELLO auth: %v", err)
		}
		if err := writeFull(conn, []byte("PING")); err != nil {
			t.Fatal(err)
		}
		echo := make([]byte, 4)
		if _, err := io.ReadFull(conn, echo); err != nil {
			t.Fatalf("read echo: %v", err)
		}
		if string(echo) != "PING" {
			t.Fatalf("echo=%q", echo)
		}
		if backend.Accepted() != 1 {
			t.Fatalf("backend accepts=%d", backend.Accepted())
		}
	})
}

func TestGatewayCacheValkeyRejectsInvalidAndExpiredTokens(t *testing.T) {
	now := gatewayTestNow()
	t.Run("invalid leaky verifier", func(t *testing.T) {
		const raw = "valkey-invalid-secret-token"
		h, backend := startGatewayCacheHarness(t, gatewayTestVerifier(nil), now)
		conn := gatewayDial(t, h.addr)
		message, err := valkeyClientAuthenticate(conn, "", raw)
		if err == nil {
			t.Fatal("expected invalid token rejection")
		}
		if strings.Contains(err.Error(), raw) || strings.Contains(message, raw) {
			t.Fatalf("token leaked: err=%q message=%q", err, message)
		}
		waitGatewayCondition(t, time.Second, func() bool {
			return h.gw.Stats().Failed == 1
		})
		if h.gw.Stats().Authenticated != 0 || backend.Accepted() != 0 {
			t.Fatalf("stats=%+v backend=%d", h.gw.Stats(), backend.Accepted())
		}
	})

	t.Run("expired token", func(t *testing.T) {
		const raw = "valkey-expired-secret-token"
		claims := gatewayTestCacheClaims(now, TokenKindMSI, "cache-expired-object", "", []string{AudienceCache}, "")
		claims.ExpiresAt = now.Add(-time.Second)
		h, backend := startGatewayCacheHarness(t, gatewayTestVerifier(map[string]TokenClaims{raw: claims}), now)
		conn := gatewayDial(t, h.addr)
		message, err := valkeyClientAuthenticate(conn, "", raw)
		if err == nil {
			t.Fatal("expected expired token rejection")
		}
		if strings.Contains(err.Error(), raw) || strings.Contains(message, raw) {
			t.Fatalf("token leaked: err=%q message=%q", err, message)
		}
		waitGatewayCondition(t, time.Second, func() bool {
			return h.gw.Stats().Failed == 1
		})
		if backend.Accepted() != 0 {
			t.Fatalf("backend dialed after expired token: %d", backend.Accepted())
		}
	})
}
