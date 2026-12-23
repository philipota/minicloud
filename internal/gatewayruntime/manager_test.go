package gatewayruntime_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/gatewayruntime"
	"github.com/philipota/minicloud/internal/rbac"
)

type testEchoBackend struct {
	listener net.Listener
	accepts  atomic.Int64
	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	wg       sync.WaitGroup
	once     sync.Once
}

func startTestEchoBackend(t *testing.T) *testEchoBackend {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &testEchoBackend{listener: listener, conns: make(map[net.Conn]struct{})}
	go b.acceptLoop()
	t.Cleanup(b.Close)
	return b
}

func (b *testEchoBackend) Addr() string    { return b.listener.Addr().String() }
func (b *testEchoBackend) Accepted() int64 { return b.accepts.Load() }

func (b *testEchoBackend) acceptLoop() {
	for {
		conn, err := b.listener.Accept()
		if err != nil {
			return
		}
		b.accepts.Add(1)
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
}

func (b *testEchoBackend) Close() {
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

func testVerifier(tokens map[string]azurecompat.TokenClaims) azurecompat.TokenVerifier {
	return azurecompat.TokenVerifierFunc(func(_ context.Context, raw string) (azurecompat.TokenClaims, error) {
		claims, ok := tokens[raw]
		if !ok {
			return azurecompat.TokenClaims{}, fmt.Errorf("leaky verifier rejected %s", raw)
		}
		return claims, nil
	})
}

func sqlTestClaims(objectID string, expires time.Time) azurecompat.TokenClaims {
	return azurecompat.TokenClaims{
		Subject:   objectID,
		ObjectID:  objectID,
		TenantID:  "tenant-1",
		Kind:      azurecompat.TokenKindMSI,
		Audience:  []string{azurecompat.AudienceSQL},
		ExpiresAt: expires,
		NotBefore: expires.Add(-2 * time.Hour),
		IssuedAt:  expires.Add(-2 * time.Hour),
	}
}

func cacheTestClaims(objectID string, expires time.Time) azurecompat.TokenClaims {
	return azurecompat.TokenClaims{
		Subject:   objectID,
		ObjectID:  objectID,
		TenantID:  "tenant-1",
		Kind:      azurecompat.TokenKindMSI,
		Audience:  []string{azurecompat.AudienceCache},
		ExpiresAt: expires,
		NotBefore: expires.Add(-2 * time.Hour),
		IssuedAt:  expires.Add(-2 * time.Hour),
	}
}

func writeAll(conn net.Conn, data []byte) error {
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

func dialTestGateway(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial gateway %s: %v", addr, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func waitForGateway(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("gateway condition not met")
}

type pgMessage struct {
	typ     byte
	payload []byte
}

func writePGStartup(conn net.Conn, user, database string) error {
	body := make([]byte, 0, 96)
	var version [4]byte
	binary.BigEndian.PutUint32(version[:], 196608)
	body = append(body, version[:]...)
	body = append(body, "user\x00"...)
	body = append(body, user...)
	body = append(body, 0)
	if database != "" {
		body = append(body, "database\x00"...)
		body = append(body, database...)
		body = append(body, 0)
	}
	body = append(body, 0)
	packet := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(packet[:4], uint32(4+len(body)))
	copy(packet[4:], body)
	return writeAll(conn, packet)
}

func writePGPassword(conn net.Conn, token string) error {
	payload := append([]byte(token), 0)
	packet := make([]byte, 5+len(payload))
	packet[0] = 'p'
	binary.BigEndian.PutUint32(packet[1:5], uint32(4+len(payload)))
	copy(packet[5:], payload)
	return writeAll(conn, packet)
}

func readPGMessage(conn net.Conn) (pgMessage, error) {
	var header [5]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return pgMessage{}, err
	}
	length := int(binary.BigEndian.Uint32(header[1:]))
	if length < 4 || length > 1<<20 {
		return pgMessage{}, fmt.Errorf("invalid postgres message length %d", length)
	}
	payload := make([]byte, length-4)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return pgMessage{}, err
	}
	return pgMessage{typ: header[0], payload: payload}, nil
}

func pgErrorText(payload []byte) string {
	text := "postgres authentication failed"
	for pos := 0; pos < len(payload) && payload[pos] != 0; {
		field := payload[pos]
		pos++
		end := -1
		for i := pos; i < len(payload); i++ {
			if payload[i] == 0 {
				end = i
				break
			}
		}
		if end < 0 {
			break
		}
		if field == 'M' {
			text = string(payload[pos:end])
		}
		pos = end + 1
	}
	return text
}

func pgClientAuth(conn net.Conn, user, database, token string) error {
	if err := writePGStartup(conn, user, database); err != nil {
		return err
	}
	msg, err := readPGMessage(conn)
	if err != nil {
		return err
	}
	if msg.typ == 'E' {
		return errors.New(pgErrorText(msg.payload))
	}
	if msg.typ != 'R' || len(msg.payload) != 4 || binary.BigEndian.Uint32(msg.payload) != 3 {
		return fmt.Errorf("expected AuthenticationCleartextPassword, got %q %x", msg.typ, msg.payload)
	}
	if err := writePGPassword(conn, token); err != nil {
		return err
	}
	msg, err = readPGMessage(conn)
	if err != nil {
		return err
	}
	if msg.typ == 'E' {
		return errors.New(pgErrorText(msg.payload))
	}
	if msg.typ != 'R' || len(msg.payload) != 4 || binary.BigEndian.Uint32(msg.payload) != 0 {
		return fmt.Errorf("expected AuthenticationOk, got %q %x", msg.typ, msg.payload)
	}
	msg, err = readPGMessage(conn)
	if err != nil {
		return err
	}
	if msg.typ != 'Z' {
		return fmt.Errorf("expected ReadyForQuery, got %q %x", msg.typ, msg.payload)
	}
	return nil
}

const (
	testMySQLClientProtocol41               = uint32(0x00000200)
	testMySQLClientSecureConnection         = uint32(0x00008000)
	testMySQLClientPluginAuth               = uint32(0x00080000)
	testMySQLClientConnectWithDB            = uint32(0x00000008)
	testMySQLClientPluginAuthLenencClientID = uint32(0x00200000)
)

func readMySQLPacket(conn net.Conn) ([]byte, byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return nil, 0, err
	}
	length := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
	if length <= 0 || length > 1<<20 {
		return nil, header[3], fmt.Errorf("invalid mysql packet length %d", length)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, header[3], err
	}
	return payload, header[3], nil
}

func writeMySQLPacket(conn net.Conn, seq byte, payload []byte) error {
	header := [4]byte{byte(len(payload)), byte(len(payload) >> 8), byte(len(payload) >> 16), seq}
	if err := writeAll(conn, header[:]); err != nil {
		return err
	}
	return writeAll(conn, payload)
}

func appendMySQLLenEncInt(dst []byte, value int) []byte {
	switch {
	case value < 251:
		return append(dst, byte(value))
	case value < 1<<16:
		return append(dst, 0xfc, byte(value), byte(value>>8))
	case value < 1<<24:
		return append(dst, 0xfd, byte(value), byte(value>>8), byte(value>>16))
	default:
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], uint64(value))
		return append(append(dst, 0xfe), buf[:]...)
	}
}

func mariaClientAuth(conn net.Conn, username, database, token string) error {
	greeting, seq, err := readMySQLPacket(conn)
	if err != nil {
		return err
	}
	if seq != 0 || len(greeting) == 0 || greeting[0] != 0x0a {
		return fmt.Errorf("invalid mariadb greeting seq=%d len=%d", seq, len(greeting))
	}
	capabilities := testMySQLClientProtocol41 | testMySQLClientSecureConnection | testMySQLClientPluginAuth |
		testMySQLClientConnectWithDB | testMySQLClientPluginAuthLenencClientID
	response := make([]byte, 0, 128+len(token))
	var word [4]byte
	binary.LittleEndian.PutUint32(word[:], capabilities)
	response = append(response, word[:]...)
	binary.LittleEndian.PutUint32(word[:], 1<<24)
	response = append(response, word[:]...)
	response = append(response, 0x21)
	response = append(response, make([]byte, 23)...)
	response = append(response, username...)
	response = append(response, 0)
	response = appendMySQLLenEncInt(response, len(token))
	response = append(response, token...)
	if database != "" {
		response = append(response, database...)
		response = append(response, 0)
	}
	response = append(response, "mysql_clear_password"...)
	response = append(response, 0)
	if err := writeMySQLPacket(conn, 1, response); err != nil {
		return err
	}
	reply, seq, err := readMySQLPacket(conn)
	if err != nil {
		return err
	}
	if seq != 2 || len(reply) == 0 {
		return fmt.Errorf("invalid mariadb auth reply seq=%d len=%d", seq, len(reply))
	}
	switch reply[0] {
	case 0x00:
		return nil
	case 0xff:
		message := "Access denied"
		if len(reply) >= 9 && reply[3] == '#' {
			message = string(reply[9:])
		} else if len(reply) > 3 {
			message = string(reply[3:])
		}
		return errors.New(message)
	default:
		return fmt.Errorf("unexpected mariadb auth reply 0x%02x", reply[0])
	}
}

func writeValkeyCommand(conn net.Conn, args ...string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(arg), arg)
	}
	return writeAll(conn, []byte(b.String()))
}

func readValkeyLine(conn net.Conn) (string, error) {
	buf := make([]byte, 0, 64)
	var one [1]byte
	for len(buf) < 4096 {
		if _, err := io.ReadFull(conn, one[:]); err != nil {
			return "", err
		}
		if one[0] == '\n' {
			if len(buf) > 0 && buf[len(buf)-1] == '\r' {
				buf = buf[:len(buf)-1]
			}
			return string(buf), nil
		}
		buf = append(buf, one[0])
	}
	return "", errors.New("valkey line too long")
}

func valkeyClientAuth(conn net.Conn, username, token string) error {
	args := []string{"AUTH", token}
	if username != "" {
		args = []string{"AUTH", username, token}
	}
	if err := writeValkeyCommand(conn, args...); err != nil {
		return err
	}
	line, err := readValkeyLine(conn)
	if err != nil {
		return err
	}
	if line == "+OK" {
		return nil
	}
	return errors.New(strings.TrimPrefix(line, "-"))
}

func TestGatewayManagerPostgreSQLAuthRefusalExpiryAndStop(t *testing.T) {
	backend := startTestEchoBackend(t)
	now := time.Now().UTC()
	const (
		validToken   = "pg-valid-token-secret"
		wrongToken   = "pg-wrong-token-secret"
		expiredToken = "pg-expired-token-secret"
	)
	verifier := testVerifier(map[string]azurecompat.TokenClaims{
		validToken:   sqlTestClaims("msi-pg-object", now.Add(time.Hour)),
		expiredToken: sqlTestClaims("msi-pg-expired", now.Add(-time.Minute)),
	})
	sqlGateway, err := azurecompat.NewSQLTokenGateway(azurecompat.SQLTokenGatewayConfig{
		Verifier:           verifier,
		RequiredPermission: string(rbac.ActionResourcesAction),
	})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := gatewayruntime.NewManager(gatewayruntime.ManagerConfig{
		SQLTokenGateway: sqlGateway,
		ListenAddress:   "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })

	cfg := gatewayruntime.GatewayConfig{
		ResourceUID:      "pg-1",
		Protocol:         azurecompat.GatewayProtocolPostgreSQL,
		BackendAddress:   backend.Addr(),
		HandshakeTimeout: time.Second,
		DialTimeout:      time.Second,
		IdleTimeout:      5 * time.Second,
		MaxConnections:   4,
	}
	status, err := manager.Start(cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !status.Running || status.ListenAddress == "" || status.Protocol != azurecompat.GatewayProtocolPostgreSQL || status.TLS {
		t.Fatalf("status=%+v", status)
	}
	if _, err := manager.Start(cfg); !errors.Is(err, gatewayruntime.ErrGatewayAlreadyRunning) {
		t.Fatalf("duplicate Start err=%v", err)
	}

	accepted := dialTestGateway(t, status.ListenAddress)
	if err := pgClientAuth(accepted, "login", "appdb", validToken); err != nil {
		t.Fatalf("valid auth: %v", err)
	}
	if err := writeAll(accepted, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, 4)
	if _, err := io.ReadFull(accepted, echo); err != nil || string(echo) != "ping" {
		t.Fatalf("echo=%q err=%v", echo, err)
	}
	waitForGateway(t, func() bool {
		st, ok := manager.Status("pg-1")
		return ok && st.Stats.Authenticated == 1 && st.Stats.Accepted == 1 && st.Stats.Active == 1
	})
	if backend.Accepted() != 1 {
		t.Fatalf("backend accepts=%d", backend.Accepted())
	}

	for _, tc := range []struct {
		name       string
		credential string
	}{
		{name: "wrong", credential: wrongToken},
		{name: "expired", credential: expiredToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := dialTestGateway(t, status.ListenAddress)
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			err := pgClientAuth(conn, "login", "appdb", tc.credential)
			if err == nil {
				t.Fatalf("expected %s token rejection", tc.name)
			}
			if strings.Contains(err.Error(), tc.credential) {
				t.Fatalf("auth error leaked token: %v", err)
			}
		})
	}
	waitForGateway(t, func() bool {
		st, _ := manager.Status("pg-1")
		return st.Stats.Failed == 2 && st.Stats.Authenticated == 1
	})
	if backend.Accepted() != 1 {
		t.Fatalf("rejected connections reached backend: accepts=%d", backend.Accepted())
	}

	list := manager.List()
	if len(list) != 1 || list[0].ResourceUID != "pg-1" || !list[0].Running {
		t.Fatalf("list=%+v", list)
	}
	rawStatus, _ := json.Marshal(list)
	for _, token := range []string{validToken, wrongToken, expiredToken} {
		if strings.Contains(string(rawStatus), token) {
			t.Fatalf("status leaked token %q: %s", token, rawStatus)
		}
	}

	if err := manager.Stop("pg-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	_ = accepted.SetReadDeadline(time.Now().Add(time.Second))
	var one [1]byte
	if _, err := accepted.Read(one[:]); err == nil {
		t.Fatal("expected active connection to close on Stop")
	}
	st, ok := manager.Status("pg-1")
	if !ok || st.Running || st.Stats.Active != 0 {
		t.Fatalf("status after Stop=%+v ok=%v", st, ok)
	}
	if _, err := net.DialTimeout("tcp", status.ListenAddress, 200*time.Millisecond); err == nil {
		t.Fatal("stopped gateway still accepts connections")
	}
	if err := manager.Stop("pg-1"); err != nil {
		t.Fatalf("idempotent Stop: %v", err)
	}
	if err := manager.Stop("missing"); !errors.Is(err, gatewayruntime.ErrGatewayNotFound) {
		t.Fatalf("unknown Stop err=%v", err)
	}
	if _, err := manager.Start(cfg); err != nil {
		t.Fatalf("restart after Stop: %v", err)
	}
}

func TestGatewayManagerMariaDBValkeyAndManagerClose(t *testing.T) {
	backend := startTestEchoBackend(t)
	now := time.Now().UTC()
	const (
		mariaToken = "maria-msi-token-secret"
		cacheToken = "valkey-msi-token-secret"
		wrongCache = "valkey-wrong-token-secret"
	)
	verifier := testVerifier(map[string]azurecompat.TokenClaims{
		mariaToken: sqlTestClaims("msi-maria-object", now.Add(time.Hour)),
		cacheToken: cacheTestClaims("msi-cache-object", now.Add(time.Hour)),
	})
	cacheGateway, err := azurecompat.NewCacheTokenGateway(azurecompat.CacheTokenGatewayConfig{
		Verifier:           verifier,
		RequiredPermission: string(rbac.ActionResourcesRead),
	})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := gatewayruntime.NewManager(gatewayruntime.ManagerConfig{
		TokenVerifier:         verifier,
		SQLRequiredPermission: string(rbac.ActionResourcesAction),
		CacheTokenGateway:     cacheGateway,
		ListenAddress:         "127.0.0.1:0",
		HandshakeTimeout:      time.Second,
		DialTimeout:           time.Second,
		IdleTimeout:           5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })

	mariaStatus, err := manager.Start(gatewayruntime.GatewayConfig{
		ResourceUID:    "maria-1",
		Protocol:       azurecompat.GatewayProtocolMariaDB,
		BackendAddress: backend.Addr(),
	})
	if err != nil {
		t.Fatalf("start mariadb: %v", err)
	}
	valkeyStatus, err := manager.Start(gatewayruntime.GatewayConfig{
		ResourceUID:    "valkey-1",
		Protocol:       azurecompat.GatewayProtocolValkey,
		BackendAddress: backend.Addr(),
	})
	if err != nil {
		t.Fatalf("start valkey: %v", err)
	}

	mariaConn := dialTestGateway(t, mariaStatus.ListenAddress)
	if err := mariaClientAuth(mariaConn, "login", "appdb", mariaToken); err != nil {
		t.Fatalf("mariadb auth: %v", err)
	}
	if err := writeAll(mariaConn, []byte("mari")); err != nil {
		t.Fatal(err)
	}
	mariaEcho := make([]byte, 4)
	if _, err := io.ReadFull(mariaConn, mariaEcho); err != nil || string(mariaEcho) != "mari" {
		t.Fatalf("mariadb echo=%q err=%v", mariaEcho, err)
	}

	valkeyConn := dialTestGateway(t, valkeyStatus.ListenAddress)
	if err := valkeyClientAuth(valkeyConn, "", cacheToken); err != nil {
		t.Fatalf("valkey auth: %v", err)
	}
	if err := writeAll(valkeyConn, []byte("PING")); err != nil {
		t.Fatal(err)
	}
	valkeyEcho := make([]byte, 4)
	if _, err := io.ReadFull(valkeyConn, valkeyEcho); err != nil || string(valkeyEcho) != "PING" {
		t.Fatalf("valkey echo=%q err=%v", valkeyEcho, err)
	}

	refusedConn := dialTestGateway(t, valkeyStatus.ListenAddress)
	_ = refusedConn.SetDeadline(time.Now().Add(2 * time.Second))
	if err := valkeyClientAuth(refusedConn, "", wrongCache); err == nil {
		t.Fatal("expected valkey auth rejection")
	} else if strings.Contains(err.Error(), wrongCache) {
		t.Fatalf("valkey rejection leaked token: %v", err)
	}

	list := manager.List()
	if len(list) != 2 || list[0].ResourceUID != "maria-1" || list[1].ResourceUID != "valkey-1" {
		t.Fatalf("sorted list=%+v", list)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	for _, uid := range []string{"maria-1", "valkey-1"} {
		st, ok := manager.Status(uid)
		if !ok || st.Running {
			t.Fatalf("status after Close %s=%+v ok=%v", uid, st, ok)
		}
	}
	if _, err := manager.Start(gatewayruntime.GatewayConfig{
		ResourceUID:    "after-close",
		Protocol:       azurecompat.GatewayProtocolPostgreSQL,
		BackendAddress: backend.Addr(),
	}); !errors.Is(err, gatewayruntime.ErrManagerClosed) {
		t.Fatalf("Start after Close err=%v", err)
	}
}

func TestGatewayManagerSessionExpiryAndConnectionQuota(t *testing.T) {
	t.Run("credValue expiry closes active session", func(t *testing.T) {
		backend := startTestEchoBackend(t)
		now := time.Now().UTC()
		const credValue = "pg-expiring-session-secret"
		verifier := testVerifier(map[string]azurecompat.TokenClaims{
			credValue: sqlTestClaims("msi-expiring", now.Add(300*time.Millisecond)),
		})
		manager, err := gatewayruntime.NewManager(gatewayruntime.ManagerConfig{
			TokenVerifier:         verifier,
			SQLRequiredPermission: string(rbac.ActionResourcesAction),
			ListenAddress:         "127.0.0.1:0",
			HandshakeTimeout:      time.Second,
			DialTimeout:           time.Second,
			IdleTimeout:           5 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = manager.Close() })
		status, err := manager.Start(gatewayruntime.GatewayConfig{
			ResourceUID:    "expiring",
			Protocol:       azurecompat.GatewayProtocolPostgreSQL,
			BackendAddress: backend.Addr(),
		})
		if err != nil {
			t.Fatal(err)
		}
		conn := dialTestGateway(t, status.ListenAddress)
		if err := pgClientAuth(conn, "login", "appdb", credValue); err != nil {
			t.Fatalf("auth: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		start := time.Now()
		var one [1]byte
		if _, err := conn.Read(one[:]); err == nil {
			t.Fatal("expected session to close at credValue expiry")
		}
		if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
			t.Fatalf("session expiry took too long: %s", elapsed)
		}
		waitForGateway(t, func() bool {
			st, _ := manager.Status("expiring")
			return st.Stats.Authenticated == 1 && st.Stats.Active == 0
		})
	})

	t.Run("max connections quota", func(t *testing.T) {
		backend := startTestEchoBackend(t)
		now := time.Now().UTC()
		const credValue = "pg-quota-credValue-secret"
		verifier := testVerifier(map[string]azurecompat.TokenClaims{
			credValue: sqlTestClaims("msi-quota", now.Add(time.Hour)),
		})
		manager, err := gatewayruntime.NewManager(gatewayruntime.ManagerConfig{
			TokenVerifier:         verifier,
			SQLRequiredPermission: string(rbac.ActionResourcesAction),
			ListenAddress:         "127.0.0.1:0",
			MaxConnections:        1,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = manager.Close() })
		status, err := manager.Start(gatewayruntime.GatewayConfig{
			ResourceUID:      "quota",
			Protocol:         azurecompat.GatewayProtocolPostgreSQL,
			BackendAddress:   backend.Addr(),
			HandshakeTimeout: time.Second,
			DialTimeout:      time.Second,
			IdleTimeout:      2 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		first := dialTestGateway(t, status.ListenAddress)
		if err := pgClientAuth(first, "login", "appdb", credValue); err != nil {
			t.Fatalf("first auth: %v", err)
		}
		if err := writeAll(first, []byte("one")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 3)
		if _, err := io.ReadFull(first, buf); err != nil || string(buf) != "one" {
			t.Fatalf("first echo=%q err=%v", buf, err)
		}

		second := dialTestGateway(t, status.ListenAddress)
		_ = second.SetDeadline(time.Now().Add(2 * time.Second))
		if err := pgClientAuth(second, "login", "appdb", credValue); err == nil {
			t.Fatal("expected quota rejection")
		}
		waitForGateway(t, func() bool {
			st, _ := manager.Status("quota")
			return st.Stats.Rejected >= 1
		})
		if backend.Accepted() != 1 {
			t.Fatalf("quota rejected connection reached backend: accepts=%d", backend.Accepted())
		}
		if err := writeAll(first, []byte("two")); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(first, buf); err != nil || string(buf) != "two" {
			t.Fatalf("first echo after quota=%q err=%v", buf, err)
		}
	})
}

func testTLSConfig(t *testing.T) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{
			Certificate: [][]byte{der},
			PrivateKey:  key,
		}},
	}
}

func TestGatewayManagerTLSListenerAndNoTokenLeak(t *testing.T) {
	backend := startTestEchoBackend(t)
	now := time.Now().UTC()
	const (
		validToken = "tls-valid-token-secret"
		wrongToken = "tls-wrong-token-secret"
	)
	verifier := testVerifier(map[string]azurecompat.TokenClaims{
		validToken: sqlTestClaims("msi-tls-object", now.Add(time.Hour)),
	})
	tlsCfg := testTLSConfig(t)
	manager, err := gatewayruntime.NewManager(gatewayruntime.ManagerConfig{
		TokenVerifier:         verifier,
		SQLRequiredPermission: string(rbac.ActionResourcesAction),
		ListenAddress:         "127.0.0.1:0",
		TLSConfig:             tlsCfg,
		HandshakeTimeout:      time.Second,
		DialTimeout:           time.Second,
		IdleTimeout:           2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })

	status, err := manager.Start(gatewayruntime.GatewayConfig{
		ResourceUID:    "pg-tls",
		Protocol:       azurecompat.GatewayProtocolPostgreSQL,
		BackendAddress: backend.Addr(),
	})
	if err != nil {
		t.Fatalf("start tls: %v", err)
	}
	if !status.TLS {
		t.Fatalf("expected TLS status: %+v", status)
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", status.ListenAddress, &tls.Config{
		InsecureSkipVerify: true, // self-signed test certificate
		MinVersion:         tls.VersionTLS12,
	})
	if err != nil {
		t.Fatalf("tls dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := pgClientAuth(conn, "login", "appdb", validToken); err != nil {
		t.Fatalf("tls auth: %v", err)
	}
	if err := writeAll(conn, []byte("tsok")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, 4)
	if _, err := io.ReadFull(conn, echo); err != nil || string(echo) != "tsok" {
		t.Fatalf("tls echo=%q err=%v", echo, err)
	}

	badConn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", status.ListenAddress, &tls.Config{
		InsecureSkipVerify: true, // self-signed test certificate
		MinVersion:         tls.VersionTLS12,
	})
	if err != nil {
		t.Fatalf("tls dial rejected: %v", err)
	}
	t.Cleanup(func() { _ = badConn.Close() })
	_ = badConn.SetDeadline(time.Now().Add(2 * time.Second))
	if err := pgClientAuth(badConn, "login", "appdb", wrongToken); err == nil {
		t.Fatal("expected TLS auth rejection")
	} else if strings.Contains(err.Error(), wrongToken) {
		t.Fatalf("TLS rejection leaked token: %v", err)
	}
	raw, _ := json.Marshal(manager.List())
	if strings.Contains(string(raw), validToken) || strings.Contains(string(raw), wrongToken) {
		t.Fatalf("manager status leaked token: %s", raw)
	}

	// A resource can explicitly disable the manager-wide TLS default.
	plain, err := manager.Start(gatewayruntime.GatewayConfig{
		ResourceUID:    "pg-plain",
		Protocol:       azurecompat.GatewayProtocolPostgreSQL,
		BackendAddress: backend.Addr(),
		DisableTLS:     true,
	})
	if err != nil {
		t.Fatalf("start plaintext: %v", err)
	}
	if plain.TLS {
		t.Fatalf("expected plaintext status: %+v", plain)
	}
	plainConn := dialTestGateway(t, plain.ListenAddress)
	if err := pgClientAuth(plainConn, "login", "appdb", validToken); err != nil {
		t.Fatalf("plaintext auth with TLSManager: %v", err)
	}
}

func TestGatewayManagerValidationErrors(t *testing.T) {
	manager, err := gatewayruntime.NewManager(gatewayruntime.ManagerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })

	if _, err := manager.Start(gatewayruntime.GatewayConfig{}); !errors.Is(err, gatewayruntime.ErrResourceUIDRequired) {
		t.Fatalf("empty uid err=%v", err)
	}
	if _, err := manager.Start(gatewayruntime.GatewayConfig{
		ResourceUID:    "bad-protocol",
		Protocol:       azurecompat.GatewayProtocol("memcached"),
		BackendAddress: "127.0.0.1:1",
	}); !errors.Is(err, azurecompat.ErrGatewayProtocol) {
		t.Fatalf("bad protocol err=%v", err)
	}
	if _, err := manager.Start(gatewayruntime.GatewayConfig{
		ResourceUID:    "no-auth",
		Protocol:       azurecompat.GatewayProtocolValkey,
		BackendAddress: "127.0.0.1:1",
	}); !errors.Is(err, azurecompat.ErrTokenVerifierMissing) {
		t.Fatalf("missing token gateway err=%v", err)
	}
	authorizer := azurecompat.GatewayAuthorizerFunc(func(context.Context, azurecompat.GatewayCredential) (azurecompat.GatewaySession, error) {
		return azurecompat.GatewaySession{}, azurecompat.ErrGatewayAuthentication
	})
	if _, err := manager.Start(gatewayruntime.GatewayConfig{
		ResourceUID:   "no-backend",
		Protocol:      azurecompat.GatewayProtocolPostgreSQL,
		ListenAddress: "127.0.0.1:0",
		Authorizer:    authorizer,
	}); !errors.Is(err, azurecompat.ErrGatewayBackendMissing) {
		t.Fatalf("missing backend err=%v", err)
	}
}
