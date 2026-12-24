package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/gatewayruntime"
	"github.com/philipota/minicloud/internal/rbac"
)

type apiGatewayEchoBackend struct {
	listener net.Listener
	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	wg       sync.WaitGroup
	once     sync.Once
}

func startAPIGatewayEchoBackend(t *testing.T) *apiGatewayEchoBackend {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &apiGatewayEchoBackend{listener: listener, conns: make(map[net.Conn]struct{})}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			b.mu.Lock()
			b.conns[conn] = struct{}{}
			b.mu.Unlock()
			b.wg.Add(1)
			go func() {
				defer b.wg.Done()
				defer func() {
					b.mu.Lock()
					delete(b.conns, conn)
					b.mu.Unlock()
					_ = conn.Close()
				}()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	t.Cleanup(b.Close)
	return b
}

func (b *apiGatewayEchoBackend) Addr() string { return b.listener.Addr().String() }

func (b *apiGatewayEchoBackend) Close() {
	b.once.Do(func() {
		_ = b.listener.Close()
		b.mu.Lock()
		for conn := range b.conns {
			_ = conn.Close()
		}
		b.mu.Unlock()
		b.wg.Wait()
	})
}

func apiGatewayWriteAll(conn net.Conn, data []byte) error {
	for len(data) > 0 {
		n, err := conn.Write(data)
		if n > 0 {
			data = data[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
	}
	return nil
}

func apiGatewayPGRead(conn net.Conn) (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return 0, nil, err
	}
	length := int(binary.BigEndian.Uint32(header[1:]))
	if length < 4 || length > 1<<20 {
		return 0, nil, fmt.Errorf("invalid postgres message length %d", length)
	}
	payload := make([]byte, length-4)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return 0, nil, err
	}
	return header[0], payload, nil
}

func apiGatewayPGAuth(conn net.Conn, user, database, token string) error {
	body := make([]byte, 0, 96)
	var version [4]byte
	binary.BigEndian.PutUint32(version[:], 196608)
	body = append(body, version[:]...)
	body = append(body, "user\x00"...)
	body = append(body, user...)
	body = append(body, 0, 'd', 'a', 't', 'a', 'b', 'a', 's', 'e', 0)
	body = append(body, database...)
	body = append(body, 0, 0)
	packet := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(packet[:4], uint32(4+len(body)))
	copy(packet[4:], body)
	if err := apiGatewayWriteAll(conn, packet); err != nil {
		return err
	}
	typ, payload, err := apiGatewayPGRead(conn)
	if err != nil {
		return err
	}
	if typ != 'R' || len(payload) != 4 || binary.BigEndian.Uint32(payload) != 3 {
		return fmt.Errorf("expected cleartext password request, got %q %x", typ, payload)
	}
	passwordPayload := append([]byte(token), 0)
	passwordPacket := make([]byte, 5+len(passwordPayload))
	passwordPacket[0] = 'p'
	binary.BigEndian.PutUint32(passwordPacket[1:5], uint32(4+len(passwordPayload)))
	copy(passwordPacket[5:], passwordPayload)
	if err := apiGatewayWriteAll(conn, passwordPacket); err != nil {
		return err
	}
	typ, payload, err = apiGatewayPGRead(conn)
	if err != nil {
		return err
	}
	if typ == 'E' {
		return errors.New("postgres authentication rejected")
	}
	if typ != 'R' || len(payload) != 4 || binary.BigEndian.Uint32(payload) != 0 {
		return fmt.Errorf("expected AuthenticationOk, got %q %x", typ, payload)
	}
	typ, _, err = apiGatewayPGRead(conn)
	if err != nil {
		return err
	}
	if typ != 'Z' {
		return fmt.Errorf("expected ReadyForQuery, got %q", typ)
	}
	return nil
}

func TestGatewayHandlerListStartStatusStop(t *testing.T) {
	e := newEnv(t)
	backend := startAPIGatewayEchoBackend(t)
	now := time.Now().UTC()
	const (
		validToken = "api-gateway-valid-token-secret"
		wrongToken = "api-gateway-wrong-token-secret"
	)
	verifier := cloudcompat.TokenVerifierFunc(func(_ context.Context, raw string) (cloudcompat.TokenClaims, error) {
		if raw == validToken {
			return cloudcompat.TokenClaims{
				Subject:   "api-msi-object",
				ObjectID:  "api-msi-object",
				TenantID:  e.ten.UID,
				Kind:      cloudcompat.TokenKindMSI,
				Audience:  []string{cloudcompat.AudienceSQL},
				ExpiresAt: now.Add(time.Hour),
				NotBefore: now.Add(-time.Minute),
				IssuedAt:  now.Add(-time.Minute),
			}, nil
		}
		return cloudcompat.TokenClaims{}, fmt.Errorf("leaky verifier rejected %s", raw)
	})
	manager, err := gatewayruntime.NewManager(gatewayruntime.ManagerConfig{
		TokenVerifier:         verifier,
		SQLRequiredPermission: string(rbac.ActionResourcesAction),
		ListenAddress:         "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	e.srv.AttachGatewayManager(manager)
	e.srv.RegisterGatewayRoutes()

	base := "/api/v1/gateways"
	if st, _, _ := e.do("GET", base, "", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list=%d", st)
	}
	if st, body, _ := e.do("GET", base, e.readerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("reader list=%d %v", st, body)
	}
	startBody := map[string]any{
		"resourceUid":      "pg-api",
		"protocol":         "postgresql",
		"backendAddress":   backend.Addr(),
		"listenAddress":    "127.0.0.1:0",
		"handshakeTimeout": "1s",
		"dialTimeout":      "1s",
		"idleTimeout":      "2s",
		"maxConnections":   4,
	}
	if st, body, _ := e.do("POST", base+"/pg-api/start", e.readerToken, startBody, nil); st != http.StatusForbidden {
		t.Fatalf("reader start=%d %v", st, body)
	}

	st, started, _ := e.do("POST", base, e.ownerToken, startBody, nil)
	if st != http.StatusOK || started["running"] != true || started["listenAddress"] == "" {
		t.Fatalf("owner start=%d %v", st, started)
	}
	rawStarted, _ := json.Marshal(started)
	if strings.Contains(string(rawStarted), validToken) || strings.Contains(string(rawStarted), wrongToken) {
		t.Fatalf("start response leaked token: %s", rawStarted)
	}
	listenAddress, _ := started["listenAddress"].(string)
	conn, err := net.DialTimeout("tcp", listenAddress, 2*time.Second)
	if err != nil {
		t.Fatalf("dial managed gateway: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := apiGatewayPGAuth(conn, "login", "appdb", validToken); err != nil {
		t.Fatalf("gateway auth through API manager: %v", err)
	}
	if err := apiGatewayWriteAll(conn, []byte("api!")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, 4)
	if _, err := io.ReadFull(conn, echo); err != nil || string(echo) != "api!" {
		t.Fatalf("echo=%q err=%v", echo, err)
	}

	refused, err := net.DialTimeout("tcp", listenAddress, 2*time.Second)
	if err != nil {
		t.Fatalf("dial refused case: %v", err)
	}
	t.Cleanup(func() { _ = refused.Close() })
	if err := apiGatewayPGAuth(refused, "login", "appdb", wrongToken); err == nil {
		t.Fatal("expected refused token to fail")
	} else if strings.Contains(err.Error(), wrongToken) {
		t.Fatalf("auth error leaked token: %v", err)
	}

	st, statusBody, _ := e.do("GET", base+"/pg-api", e.ownerToken, nil, nil)
	if st != http.StatusOK || statusBody["resourceUid"] != "pg-api" || statusBody["running"] != true {
		t.Fatalf("status=%d %v", st, statusBody)
	}
	if st, _, _ := e.do("GET", base+"/missing", e.ownerToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("missing status=%d", st)
	}
	if st, _, _ := e.do("POST", base+"/pg-api/start", e.ownerToken, map[string]any{
		"protocol":       "postgresql",
		"backendAddress": backend.Addr(),
		"listenAddress":  "127.0.0.1:0",
	}, nil); st != http.StatusConflict {
		t.Fatalf("duplicate start=%d", st)
	}
	if st, body, _ := e.do("POST", base+"/pg-api/stop", e.readerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("reader stop=%d %v", st, body)
	}
	st, stopped, _ := e.do("POST", base+"/pg-api/stop", e.ownerToken, nil, nil)
	if st != http.StatusOK || stopped["running"] != false {
		t.Fatalf("stop=%d %v", st, stopped)
	}
	if st, _, _ := e.do("POST", base+"/missing/stop", e.ownerToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("stop missing=%d", st)
	}

	// Start by config on the collection route, then stop by resource body and
	// DELETE alias.
	st, restart, _ := e.do("POST", base+"/pg-api/start", e.ownerToken, map[string]any{
		"protocol":       "postgresql",
		"backendAddress": backend.Addr(),
		"listenAddress":  "127.0.0.1:0",
	}, nil)
	if st != http.StatusOK || restart["running"] != true {
		t.Fatalf("restart=%d %v", st, restart)
	}
	st, delStopped, _ := e.do("DELETE", base+"/pg-api", e.ownerToken, nil, nil)
	if st != http.StatusOK || delStopped["running"] != false {
		t.Fatalf("delete stop=%d %v", st, delStopped)
	}
	st, second, _ := e.do("POST", base+"/start", e.ownerToken, map[string]any{
		"resourceUid":    "pg-config",
		"protocol":       "postgresql",
		"backendAddress": backend.Addr(),
		"listenAddress":  "127.0.0.1:0",
	}, nil)
	if st != http.StatusOK || second["resourceUid"] != "pg-config" || second["running"] != true {
		t.Fatalf("start by config=%d %v", st, second)
	}
	st, byBody, _ := e.do("POST", base+"/stop", e.ownerToken, map[string]any{"resourceUid": "pg-config"}, nil)
	if st != http.StatusOK || byBody["running"] != false {
		t.Fatalf("stop by body=%d %v", st, byBody)
	}
	if st, body, _ := e.do("POST", base+"/start", e.ownerToken, map[string]any{
		"resourceUid":    "bad",
		"protocol":       "memcached",
		"backendAddress": backend.Addr(),
	}, nil); st != http.StatusBadRequest || body["error"] == nil {
		t.Fatalf("invalid config=%d %v", st, body)
	}
}

func TestGatewayHandlerLazyDefaultManager(t *testing.T) {
	e := newEnv(t)
	e.srv.RegisterGatewayRoutes()
	st, body, _ := e.do("GET", "/api/v1/gateways", e.ownerToken, nil, nil)
	if st != http.StatusOK || body["gateways"] == nil {
		t.Fatalf("lazy manager list=%d %v", st, body)
	}
	if e.srv.GatewayManager() == nil {
		t.Fatal("GatewayManager returned nil")
	}
}

func TestValidateGatewayConfigRejectsPublicListenerAndLinkLocalBackend(t *testing.T) {
	valid := gatewayConfigRequest{Protocol: cloudcompat.GatewayProtocolPostgreSQL, BackendAddress: "127.0.0.1:5432", ListenAddress: "127.0.0.1:0"}
	if err := validateGatewayConfig(valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for _, req := range []gatewayConfigRequest{
		{Protocol: cloudcompat.GatewayProtocolPostgreSQL, BackendAddress: "127.0.0.1:5432", ListenAddress: "0.0.0.0:0"},
		{Protocol: cloudcompat.GatewayProtocolPostgreSQL, BackendAddress: "169.254.169.254:80", ListenAddress: "127.0.0.1:0"},
		{Protocol: cloudcompat.GatewayProtocolPostgreSQL, BackendAddress: "[fe80::1]:5432", ListenAddress: "127.0.0.1:0"},
	} {
		if err := validateGatewayConfig(req); err == nil {
			t.Fatalf("unsafe gateway config accepted: %+v", req)
		}
	}
}
