package cloudcompat

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
)

const gatewayHandshakeMaxBytes = 64 * 1024

// NewSQLGatewayAuthorizer adapts an existing SQLTokenGateway (MSI/SPN token
// validation and scope conversion) to the network gateway authorizer.
func NewSQLGatewayAuthorizer(gateway *SQLTokenGateway) GatewayAuthorizer {
	return GatewayAuthorizerFunc(func(ctx context.Context, cred GatewayCredential) (GatewaySession, error) {
		if gateway == nil {
			return GatewaySession{}, ErrTokenVerifierMissing
		}
		engine := SQLEngine("")
		protocol := GatewayProtocol("")
		if strings.TrimSpace(string(cred.Protocol)) != "" {
			normalized, err := normalizeGatewayProtocol(cred.Protocol)
			if err != nil {
				return GatewaySession{}, err
			}
			protocol = normalized
			switch normalized {
			case GatewayProtocolPostgreSQL:
				engine = SQLEnginePostgreSQL
			case GatewayProtocolMariaDB:
				engine = SQLEngineMariaDB
			default:
				return GatewaySession{}, ErrSQLUnsupportedEngine
			}
		}
		sqlCred, err := gateway.Authenticate(ctx, SQLAuthRequest{
			Engine:     engine,
			Username:   cred.Username,
			Token:      cred.Token,
			Database:   cred.Database,
			Permission: cred.Permission,
		})
		if err != nil {
			return GatewaySession{}, err
		}
		if protocol == "" {
			switch sqlCred.Engine {
			case SQLEngineMariaDB:
				protocol = GatewayProtocolMariaDB
			default:
				protocol = GatewayProtocolPostgreSQL
			}
		}
		return GatewaySession{
			Protocol:  protocol,
			Engine:    string(sqlCred.Engine),
			Username:  sqlCred.Username,
			Database:  sqlCred.Database,
			Principal: sqlCred.Principal,
			ExpiresAt: sqlCred.ExpiresAt,
		}, nil
	})
}

// NewSQLStreamGateway creates a StreamGateway backed by an existing
// SQLTokenGateway. If cfg.Authorizer is nil it is derived from tokens.
func NewSQLStreamGateway(cfg StreamGatewayConfig, tokens *SQLTokenGateway) (*StreamGateway, error) {
	if tokens == nil {
		return nil, ErrTokenVerifierMissing
	}
	if cfg.Authorizer == nil {
		cfg.Authorizer = NewSQLGatewayAuthorizer(tokens)
	}
	return NewStreamGateway(cfg)
}

func setHandshakeConnDeadline(ctx context.Context, conn net.Conn) {
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
}

// PostgreSQLHandshake implements the minimal PostgreSQL v3 startup and
// cleartext-password authentication exchange needed to extract an MSI/SPN
// token from a SQL client. It sends AuthenticationCleartextPassword,
// validates the supplied password as a token, then sends AuthenticationOk and
// ReadyForQuery before the gateway relays the connection.
type PostgreSQLHandshake struct {
	// MaxBytes bounds the startup/message size. <= 0 defaults to 64 KiB.
	MaxBytes int
}

// Handshake implements StreamHandshake.
func (h PostgreSQLHandshake) Handshake(ctx context.Context, conn net.Conn, auth GatewayAuthorizer) (GatewaySession, error) {
	maxBytes := h.MaxBytes
	if maxBytes <= 0 {
		maxBytes = gatewayHandshakeMaxBytes
	}
	setHandshakeConnDeadline(ctx, conn)

	params, err := readPostgreSQLStartup(conn, maxBytes)
	if err != nil {
		return GatewaySession{}, err
	}
	if err := writeFull(conn, []byte{'R', 0, 0, 0, 8, 0, 0, 0, 3}); err != nil {
		return GatewaySession{}, ErrGatewayHandshake
	}

	var header [5]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return GatewaySession{}, ErrGatewayHandshake
	}
	if header[0] != 'p' {
		return GatewaySession{}, ErrGatewayMalformed
	}
	length := int(binary.BigEndian.Uint32(header[1:]))
	if length < 5 || length > maxBytes {
		return GatewaySession{}, ErrGatewayMalformed
	}
	payload := make([]byte, length-4)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return GatewaySession{}, ErrGatewayHandshake
	}
	token := strings.TrimRight(string(payload), "\x00")
	cred := GatewayCredential{
		Protocol: GatewayProtocolPostgreSQL,
		Username: params["user"],
		Token:    token,
		Database: params["database"],
	}
	session, err := authorizeGatewayCredential(ctx, auth, cred)
	if err != nil {
		_ = writeFull(conn, postgreSQLErrorResponse("28P01", "password authentication failed"))
		return GatewaySession{}, err
	}
	if err := writeFull(conn, []byte{'R', 0, 0, 0, 8, 0, 0, 0, 0}); err != nil {
		return GatewaySession{}, ErrGatewayHandshake
	}
	if err := writeFull(conn, []byte{'Z', 0, 0, 0, 5, 'I'}); err != nil {
		return GatewaySession{}, ErrGatewayHandshake
	}
	return session, nil
}

func readPostgreSQLStartup(conn net.Conn, maxBytes int) (map[string]string, error) {
	for {
		var lengthBuf [4]byte
		if _, err := io.ReadFull(conn, lengthBuf[:]); err != nil {
			return nil, ErrGatewayHandshake
		}
		length := int(binary.BigEndian.Uint32(lengthBuf[:]))
		if length < 8 || length > maxBytes {
			return nil, ErrGatewayMalformed
		}
		payload := make([]byte, length-4)
		if _, err := io.ReadFull(conn, payload); err != nil {
			return nil, ErrGatewayHandshake
		}
		code := binary.BigEndian.Uint32(payload[:4])
		switch code {
		case 80877103, 80877104: // SSLRequest / GSSENCRequest: decline and retry.
			if err := writeFull(conn, []byte{'N'}); err != nil {
				return nil, ErrGatewayHandshake
			}
			continue
		case 196608: // protocol 3.0
			params := make(map[string]string, 4)
			pos := 4
			for pos < len(payload) {
				if payload[pos] == 0 {
					return params, nil
				}
				keyEnd := indexNUL(payload, pos)
				if keyEnd < 0 {
					return nil, ErrGatewayMalformed
				}
				key := string(payload[pos:keyEnd])
				pos = keyEnd + 1
				if pos > len(payload) {
					return nil, ErrGatewayMalformed
				}
				valueEnd := indexNUL(payload, pos)
				if valueEnd < 0 {
					return nil, ErrGatewayMalformed
				}
				value := string(payload[pos:valueEnd])
				pos = valueEnd + 1
				if len(params) >= 64 {
					return nil, ErrGatewayMalformed
				}
				params[strings.ToLower(key)] = value
			}
			return params, nil
		default:
			return nil, ErrGatewayMalformed
		}
	}
}

func indexNUL(data []byte, start int) int {
	for i := start; i < len(data); i++ {
		if data[i] == 0 {
			return i
		}
	}
	return -1
}

func postgreSQLErrorResponse(code, message string) []byte {
	body := make([]byte, 0, 64)
	addField := func(field byte, value string) {
		body = append(body, field)
		body = append(body, value...)
		body = append(body, 0)
	}
	addField('S', "FATAL")
	addField('V', "FATAL")
	addField('C', code)
	addField('M', message)
	body = append(body, 0)
	packet := make([]byte, 5+len(body))
	packet[0] = 'E'
	binary.BigEndian.PutUint32(packet[1:5], uint32(4+len(body)))
	copy(packet[5:], body)
	return packet
}

// MariaDBHandshake implements the minimal MariaDB/MySQL protocol-41
// authentication exchange using mysql_clear_password so the client token can
// be verified by Cache/SQL token gateways. It sends the server greeting,
// parses HandshakeResponse41, validates username/token/database, then sends an
// OK (or generic ERR) packet before relaying.
type MariaDBHandshake struct {
	// MaxBytes bounds the client handshake response size. <= 0 defaults to
	// 64 KiB.
	MaxBytes int
}

const (
	mysqlClientProtocol41               = uint32(0x00000200)
	mysqlClientSecureConnection         = uint32(0x00008000)
	mysqlClientPluginAuth               = uint32(0x00080000)
	mysqlClientConnectWithDB            = uint32(0x00000008)
	mysqlClientPluginAuthLenencClientID = uint32(0x00200000)
	mysqlClearPasswordPlugin            = "mysql_clear_password"
)

// Handshake implements StreamHandshake.
func (h MariaDBHandshake) Handshake(ctx context.Context, conn net.Conn, auth GatewayAuthorizer) (GatewaySession, error) {
	maxBytes := h.MaxBytes
	if maxBytes <= 0 {
		maxBytes = gatewayHandshakeMaxBytes
	}
	setHandshakeConnDeadline(ctx, conn)

	if err := writeMySQLPacket(conn, 0, mariaDBGreeting()); err != nil {
		return GatewaySession{}, ErrGatewayHandshake
	}
	payload, _, err := readMySQLPacket(conn, maxBytes)
	if err != nil {
		return GatewaySession{}, err
	}
	cred, err := parseMariaDBHandshakeResponse(payload)
	if err != nil {
		return GatewaySession{}, err
	}
	session, err := authorizeGatewayCredential(ctx, auth, cred)
	if err != nil {
		_ = writeMySQLPacket(conn, 2, mariaDBErrorPacket(1045, "28000", "Access denied"))
		return GatewaySession{}, err
	}
	if err := writeMySQLPacket(conn, 2, []byte{0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00}); err != nil {
		return GatewaySession{}, ErrGatewayHandshake
	}
	return session, nil
}

func mariaDBGreeting() []byte {
	capabilities := mysqlClientProtocol41 | mysqlClientSecureConnection | mysqlClientPluginAuth |
		mysqlClientConnectWithDB | mysqlClientPluginAuthLenencClientID
	payload := make([]byte, 0, 128)
	payload = append(payload, 0x0a)
	payload = append(payload, "5.5.5-10.11.0-MariaDB"...)
	payload = append(payload, 0)
	payload = append(payload, 1, 0, 0, 0) // connection id
	payload = append(payload, "12345678"...)
	payload = append(payload, 0) // filler
	payload = append(payload, byte(capabilities), byte(capabilities>>8))
	payload = append(payload, 0x21) // utf8_general_ci
	payload = append(payload, 0x02, 0x00)
	payload = append(payload, byte(capabilities>>16), byte(capabilities>>24))
	payload = append(payload, 21) // auth plugin data len
	payload = append(payload, make([]byte, 10)...)
	payload = append(payload, "abcdefghijkl"...)
	payload = append(payload, 0)
	payload = append(payload, mysqlClearPasswordPlugin...)
	payload = append(payload, 0)
	return payload
}

func parseMariaDBHandshakeResponse(payload []byte) (GatewayCredential, error) {
	if len(payload) < 32 {
		return GatewayCredential{}, ErrGatewayMalformed
	}
	capabilities := binary.LittleEndian.Uint32(payload[0:4])
	pos := 32
	username, next, ok := readNULString(payload, pos)
	if !ok {
		return GatewayCredential{}, ErrGatewayMalformed
	}
	pos = next

	var authResponse []byte
	switch {
	case capabilities&mysqlClientPluginAuthLenencClientID != 0:
		length, nextPos, ok := readMySQLLenEncInt(payload, pos)
		if !ok || length > uint64(len(payload)-nextPos) {
			return GatewayCredential{}, ErrGatewayMalformed
		}
		pos = nextPos
		authResponse = payload[pos : pos+int(length)]
		pos += int(length)
	case capabilities&mysqlClientSecureConnection != 0:
		if pos >= len(payload) {
			return GatewayCredential{}, ErrGatewayMalformed
		}
		length := int(payload[pos])
		pos++
		if length > len(payload)-pos {
			return GatewayCredential{}, ErrGatewayMalformed
		}
		authResponse = payload[pos : pos+length]
		pos += length
	default:
		value, nextPos, ok := readNULString(payload, pos)
		if !ok {
			return GatewayCredential{}, ErrGatewayMalformed
		}
		authResponse = []byte(value)
		pos = nextPos
	}

	database := ""
	if capabilities&mysqlClientConnectWithDB != 0 && pos < len(payload) {
		value, nextPos, ok := readNULString(payload, pos)
		if !ok {
			return GatewayCredential{}, ErrGatewayMalformed
		}
		database = value
		pos = nextPos
	}
	_ = pos
	token := strings.TrimRight(string(authResponse), "\x00")
	return GatewayCredential{
		Protocol: GatewayProtocolMariaDB,
		Username: username,
		Token:    token,
		Database: database,
	}, nil
}

func readNULString(data []byte, start int) (string, int, bool) {
	if start > len(data) {
		return "", start, false
	}
	end := indexNUL(data, start)
	if end < 0 {
		return "", start, false
	}
	return string(data[start:end]), end + 1, true
}

func readMySQLLenEncInt(data []byte, pos int) (uint64, int, bool) {
	if pos >= len(data) {
		return 0, pos, false
	}
	first := data[pos]
	pos++
	switch {
	case first < 0xfb:
		return uint64(first), pos, true
	case first == 0xfc:
		if pos+2 > len(data) {
			return 0, pos, false
		}
		return uint64(binary.LittleEndian.Uint16(data[pos : pos+2])), pos + 2, true
	case first == 0xfd:
		if pos+3 > len(data) {
			return 0, pos, false
		}
		v := uint64(data[pos]) | uint64(data[pos+1])<<8 | uint64(data[pos+2])<<16
		return v, pos + 3, true
	case first == 0xfe:
		if pos+8 > len(data) {
			return 0, pos, false
		}
		return binary.LittleEndian.Uint64(data[pos : pos+8]), pos + 8, true
	default:
		return 0, pos, false
	}
}

func readMySQLPacket(conn net.Conn, maxBytes int) ([]byte, byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return nil, 0, ErrGatewayHandshake
	}
	length := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
	if length <= 0 || length > maxBytes {
		return nil, header[3], ErrGatewayMalformed
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, header[3], ErrGatewayHandshake
	}
	return payload, header[3], nil
}

func writeMySQLPacket(conn net.Conn, seq byte, payload []byte) error {
	if len(payload) > 0xffffff {
		return ErrGatewayMalformed
	}
	header := [4]byte{byte(len(payload)), byte(len(payload) >> 8), byte(len(payload) >> 16), seq}
	if err := writeFull(conn, header[:]); err != nil {
		return err
	}
	return writeFull(conn, payload)
}

func mariaDBErrorPacket(code uint16, sqlState, message string) []byte {
	payload := make([]byte, 0, 1+2+1+5+len(message))
	payload = append(payload, 0xff)
	payload = append(payload, byte(code), byte(code>>8))
	payload = append(payload, '#')
	payload = append(payload, sqlState...)
	payload = append(payload, message...)
	return payload
}

var _ StreamHandshake = PostgreSQLHandshake{}
var _ StreamHandshake = MariaDBHandshake{}
