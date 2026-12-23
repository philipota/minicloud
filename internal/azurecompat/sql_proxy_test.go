package azurecompat

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/rbac"
)

type pgWireMessage struct {
	typ     byte
	payload []byte
}

func pgWriteStartup(conn net.Conn, user, database string) error {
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
	return writeFull(conn, packet)
}

func pgWriteSSLRequest(conn net.Conn) error {
	packet := []byte{0, 0, 0, 8, 0x04, 0xd2, 0x16, 0x2f}
	return writeFull(conn, packet)
}

func pgWritePassword(conn net.Conn, token string) error {
	payload := append([]byte(token), 0)
	packet := make([]byte, 5+len(payload))
	packet[0] = 'p'
	binary.BigEndian.PutUint32(packet[1:5], uint32(4+len(payload)))
	copy(packet[5:], payload)
	return writeFull(conn, packet)
}

func pgReadMessage(conn net.Conn) (pgWireMessage, error) {
	var header [5]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return pgWireMessage{}, err
	}
	length := int(binary.BigEndian.Uint32(header[1:]))
	if length < 4 || length > 1<<20 {
		return pgWireMessage{}, fmt.Errorf("invalid postgres message length %d", length)
	}
	payload := make([]byte, length-4)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return pgWireMessage{}, err
	}
	return pgWireMessage{typ: header[0], payload: payload}, nil
}

func pgErrorMessage(payload []byte) string {
	fields := make(map[byte]string)
	for pos := 0; pos < len(payload) && payload[pos] != 0; {
		field := payload[pos]
		pos++
		end := indexNUL(payload, pos)
		if end < 0 {
			break
		}
		fields[field] = string(payload[pos:end])
		pos = end + 1
	}
	code := fields['C']
	message := fields['M']
	if code == "" {
		code = "XX000"
	}
	if message == "" {
		message = "unknown error"
	}
	return code + ": " + message
}

func pgClientAuthenticate(conn net.Conn, user, database, token string) (string, error) {
	if err := pgWriteStartup(conn, user, database); err != nil {
		return "", err
	}
	msg, err := pgReadMessage(conn)
	if err != nil {
		return "", err
	}
	if msg.typ == 'E' {
		text := pgErrorMessage(msg.payload)
		return text, errors.New("postgres authentication rejected: " + text)
	}
	if msg.typ != 'R' || len(msg.payload) != 4 || binary.BigEndian.Uint32(msg.payload) != 3 {
		return "", fmt.Errorf("expected AuthenticationCleartextPassword, got type=%q payload=%x", msg.typ, msg.payload)
	}
	if err := pgWritePassword(conn, token); err != nil {
		return "", err
	}
	msg, err = pgReadMessage(conn)
	if err != nil {
		return "", err
	}
	if msg.typ == 'E' {
		text := pgErrorMessage(msg.payload)
		return text, errors.New("postgres authentication rejected: " + text)
	}
	if msg.typ != 'R' || len(msg.payload) != 4 || binary.BigEndian.Uint32(msg.payload) != 0 {
		return "", fmt.Errorf("expected AuthenticationOk, got type=%q payload=%x", msg.typ, msg.payload)
	}
	msg, err = pgReadMessage(conn)
	if err != nil {
		return "", err
	}
	if msg.typ != 'Z' {
		return "", fmt.Errorf("expected ReadyForQuery, got type=%q payload=%x", msg.typ, msg.payload)
	}
	return "", nil
}

func writeMySQLLenEncInt(dst []byte, value int) []byte {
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

func mariaDBClientAuthenticate(conn net.Conn, username, database, token string) (string, error) {
	greeting, seq, err := readMySQLPacket(conn, 1<<20)
	if err != nil {
		return "", err
	}
	if seq != 0 || len(greeting) == 0 || greeting[0] != 0x0a {
		return "", fmt.Errorf("invalid mariadb greeting seq=%d len=%d", seq, len(greeting))
	}
	capabilities := mysqlClientProtocol41 | mysqlClientSecureConnection | mysqlClientPluginAuth |
		mysqlClientConnectWithDB | mysqlClientPluginAuthLenencClientID
	response := make([]byte, 0, 128+len(token))
	var word [4]byte
	binary.LittleEndian.PutUint32(word[:], capabilities)
	response = append(response, word[:]...)
	binary.LittleEndian.PutUint32(word[:], 1<<24)
	response = append(response, word[:]...) // max packet size
	response = append(response, 0x21)       // utf8_general_ci
	response = append(response, make([]byte, 23)...)
	response = append(response, username...)
	response = append(response, 0)
	response = writeMySQLLenEncInt(response, len(token))
	response = append(response, token...)
	if database != "" {
		response = append(response, database...)
		response = append(response, 0)
	}
	response = append(response, mysqlClearPasswordPlugin...)
	response = append(response, 0)
	if err := writeMySQLPacket(conn, 1, response); err != nil {
		return "", err
	}
	reply, seq, err := readMySQLPacket(conn, 1<<20)
	if err != nil {
		return "", err
	}
	if seq != 2 || len(reply) == 0 {
		return "", fmt.Errorf("invalid mariadb auth reply seq=%d len=%d", seq, len(reply))
	}
	switch reply[0] {
	case 0x00:
		return "", nil
	case 0xff:
		message := "Access denied"
		if len(reply) >= 9 && reply[3] == '#' {
			message = string(reply[9:])
		} else if len(reply) > 3 {
			message = string(reply[3:])
		}
		return message, errors.New("mariadb authentication rejected: " + message)
	default:
		return "", fmt.Errorf("unexpected mariadb auth reply 0x%02x", reply[0])
	}
}

func startGatewaySQLHarness(t *testing.T, protocol GatewayProtocol, verifier TokenVerifier, now time.Time) (*gatewayHarness, *gatewayEchoBackend) {
	t.Helper()
	backend := startGatewayEchoBackend(t)
	sqlGateway, err := NewSQLTokenGateway(SQLTokenGatewayConfig{
		Verifier:           verifier,
		Now:                func() time.Time { return now },
		RequiredPermission: string(rbac.ActionResourcesAction),
	})
	if err != nil {
		t.Fatalf("NewSQLTokenGateway: %v", err)
	}
	gw, err := NewSQLStreamGateway(StreamGatewayConfig{
		Protocol:         protocol,
		ListenAddress:    "127.0.0.1:0",
		BackendAddress:   backend.Addr(),
		HandshakeTimeout: time.Second,
		DialTimeout:      time.Second,
		IdleTimeout:      2 * time.Second,
		Now:              func() time.Time { return now },
	}, sqlGateway)
	if err != nil {
		t.Fatalf("NewSQLStreamGateway: %v", err)
	}
	return startExistingGatewayHarness(t, gw), backend
}

func TestGatewaySQLPostgreSQLMSI(t *testing.T) {
	now := gatewayTestNow()
	const raw = "pg-msi-secret-token"
	claims := gatewayTestSQLClaims(now, TokenKindMSI, "msi-object-42", "", []string{AudienceSQL}, "")
	claims.Subject = "msi-object-42"
	h, backend := startGatewaySQLHarness(t, GatewayProtocolPostgreSQL, gatewayTestVerifier(map[string]TokenClaims{raw: claims}), now)

	conn := gatewayDial(t, h.addr)
	if err := pgWriteSSLRequest(conn); err != nil {
		t.Fatal(err)
	}
	var sslReply [1]byte
	if _, err := io.ReadFull(conn, sslReply[:]); err != nil {
		t.Fatalf("read SSL decline: %v", err)
	}
	if sslReply[0] != 'N' {
		t.Fatalf("SSL reply=%q want N", sslReply[0])
	}
	if message, err := pgClientAuthenticate(conn, "ignored-login", "appdb", raw); err != nil {
		t.Fatalf("postgres auth: %v (message=%q)", err, message)
	}
	if err := writeFull(conn, []byte("SELECT 1")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, len("SELECT 1"))
	if _, err := io.ReadFull(conn, echo); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(echo) != "SELECT 1" {
		t.Fatalf("echo=%q", echo)
	}
	if h.gw.Stats().Authenticated != 1 || h.gw.Stats().Failed != 0 || h.gw.Stats().Accepted != 1 {
		t.Fatalf("stats=%+v", h.gw.Stats())
	}
	if backend.Accepted() != 1 {
		t.Fatalf("backend accepts=%d", backend.Accepted())
	}
}

func TestGatewaySQLMariaDBSPN(t *testing.T) {
	now := gatewayTestNow()
	raw := "mariadb-spn-" + strings.Repeat("token-", 50)
	claims := gatewayTestSQLClaims(now, TokenKindServicePrincipal, "spn-object-7", "spn-client-7", nil, AudienceSQL+"/.default")
	claims.Subject = "spn-client-7"
	h, backend := startGatewaySQLHarness(t, GatewayProtocolMariaDB, gatewayTestVerifier(map[string]TokenClaims{raw: claims}), now)

	conn := gatewayDial(t, h.addr)
	if message, err := mariaDBClientAuthenticate(conn, "ignored-login", "appdb", raw); err != nil {
		t.Fatalf("mariadb auth: %v (message=%q)", err, message)
	}
	if err := writeFull(conn, []byte("SELECT 2")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, len("SELECT 2"))
	if _, err := io.ReadFull(conn, echo); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(echo) != "SELECT 2" {
		t.Fatalf("echo=%q", echo)
	}
	if h.gw.Stats().Authenticated != 1 || h.gw.Stats().Failed != 0 || h.gw.Stats().Accepted != 1 {
		t.Fatalf("stats=%+v", h.gw.Stats())
	}
	if backend.Accepted() != 1 {
		t.Fatalf("backend accepts=%d", backend.Accepted())
	}
}

func TestGatewaySQLRejectsInvalidAndExpiredTokens(t *testing.T) {
	now := gatewayTestNow()
	t.Run("postgresql invalid token from leaky verifier", func(t *testing.T) {
		const raw = "pg-invalid-secret-token"
		h, backend := startGatewaySQLHarness(t, GatewayProtocolPostgreSQL, gatewayTestVerifier(nil), now)
		conn := gatewayDial(t, h.addr)
		message, err := pgClientAuthenticate(conn, "user", "appdb", raw)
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

	t.Run("postgresql expired token", func(t *testing.T) {
		const raw = "pg-expired-secret-token"
		claims := gatewayTestSQLClaims(now, TokenKindMSI, "msi-expired", "", []string{AudienceSQL}, "")
		claims.ExpiresAt = now.Add(-time.Minute)
		h, backend := startGatewaySQLHarness(t, GatewayProtocolPostgreSQL, gatewayTestVerifier(map[string]TokenClaims{raw: claims}), now)
		conn := gatewayDial(t, h.addr)
		message, err := pgClientAuthenticate(conn, "user", "appdb", raw)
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

	t.Run("mariadb expired token", func(t *testing.T) {
		const raw = "mariadb-expired-secret-token"
		claims := gatewayTestSQLClaims(now, TokenKindServicePrincipal, "spn-expired", "spn-client", nil, AudienceSQL+"/.default")
		claims.ExpiresAt = now.Add(-time.Second)
		h, backend := startGatewaySQLHarness(t, GatewayProtocolMariaDB, gatewayTestVerifier(map[string]TokenClaims{raw: claims}), now)
		conn := gatewayDial(t, h.addr)
		message, err := mariaDBClientAuthenticate(conn, "user", "appdb", raw)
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
