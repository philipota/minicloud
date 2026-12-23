package azurecompat

import (
	"context"
	"io"
	"net"
	"strconv"
	"strings"
)

// NewCacheGatewayAuthorizer adapts an existing CacheTokenGateway (MSI/SPN
// token validation and scope conversion) to the network gateway authorizer.
func NewCacheGatewayAuthorizer(gateway *CacheTokenGateway) GatewayAuthorizer {
	return GatewayAuthorizerFunc(func(ctx context.Context, cred GatewayCredential) (GatewaySession, error) {
		if gateway == nil {
			return GatewaySession{}, ErrTokenVerifierMissing
		}
		engine := CacheEngine("")
		protocol := GatewayProtocol("")
		if strings.TrimSpace(string(cred.Protocol)) != "" {
			normalized, err := normalizeGatewayProtocol(cred.Protocol)
			if err != nil {
				return GatewaySession{}, err
			}
			if normalized != GatewayProtocolValkey {
				return GatewaySession{}, ErrCacheEngineUnsupported
			}
			protocol = normalized
			engine = CacheEngineValkey
		}
		cacheCred, err := gateway.Authenticate(ctx, CacheAuthRequest{
			Engine:     engine,
			Username:   cred.Username,
			Password:   cred.Token,
			Token:      cred.Token,
			Permission: cred.Permission,
		})
		if err != nil {
			return GatewaySession{}, err
		}
		if protocol == "" {
			protocol = GatewayProtocolValkey
		}
		return GatewaySession{
			Protocol:  protocol,
			Engine:    string(cacheCred.Engine),
			Username:  cacheCred.Username,
			Role:      cacheCred.Role,
			Principal: cacheCred.Principal,
			ExpiresAt: cacheCred.ExpiresAt,
		}, nil
	})
}

// NewCacheStreamGateway creates a StreamGateway backed by an existing
// CacheTokenGateway. If cfg.Authorizer is nil it is derived from tokens.
func NewCacheStreamGateway(cfg StreamGatewayConfig, tokens *CacheTokenGateway) (*StreamGateway, error) {
	if tokens == nil {
		return nil, ErrTokenVerifierMissing
	}
	if strings.TrimSpace(string(cfg.Protocol)) == "" {
		cfg.Protocol = GatewayProtocolValkey
	}
	if cfg.Authorizer == nil {
		cfg.Authorizer = NewCacheGatewayAuthorizer(tokens)
	}
	return NewStreamGateway(cfg)
}

// ValkeyHandshake implements the minimal RESP AUTH/HELLO exchange needed to
// extract a cache MSI/SPN token from a Valkey client. It only reads the
// authentication command (without buffering application bytes), verifies the
// credential, and writes +OK (AUTH) or a minimal RESP3 map (HELLO) before the
// gateway relays the connection.
type ValkeyHandshake struct {
	// MaxBytes bounds the authentication command size. <= 0 defaults to 64 KiB.
	MaxBytes int
}

// Handshake implements StreamHandshake.
func (h ValkeyHandshake) Handshake(ctx context.Context, conn net.Conn, auth GatewayAuthorizer) (GatewaySession, error) {
	maxBytes := h.MaxBytes
	if maxBytes <= 0 {
		maxBytes = gatewayHandshakeMaxBytes
	}
	setHandshakeConnDeadline(ctx, conn)

	args, err := readValkeyCommand(conn, maxBytes)
	if err != nil {
		if errorsIsMalformed(err) {
			_ = writeFull(conn, []byte("-ERR Protocol error\r\n"))
		}
		return GatewaySession{}, err
	}
	if len(args) == 0 {
		_ = writeFull(conn, []byte("-ERR empty command\r\n"))
		return GatewaySession{}, ErrGatewayMalformed
	}
	command := strings.ToUpper(args[0])
	cred := GatewayCredential{Protocol: GatewayProtocolValkey}
	reply := []byte("+OK\r\n")
	switch command {
	case "AUTH":
		switch len(args) {
		case 2:
			cred.Token = args[1]
		case 3:
			cred.Username = args[1]
			cred.Token = args[2]
		default:
			_ = writeFull(conn, []byte("-ERR wrong number of arguments for 'auth' command\r\n"))
			return GatewaySession{}, ErrGatewayMalformed
		}
	case "HELLO":
		usable := false
		for i := 2; i < len(args); {
			if strings.EqualFold(args[i], "AUTH") {
				if i+2 >= len(args) {
					_ = writeFull(conn, []byte("-ERR syntax error\r\n"))
					return GatewaySession{}, ErrGatewayMalformed
				}
				cred.Username = args[i+1]
				cred.Token = args[i+2]
				usable = true
				i += 3
				continue
			}
			if strings.EqualFold(args[i], "SETNAME") {
				i += 2
				continue
			}
			i++
		}
		if !usable {
			_ = writeFull(conn, []byte("-NOAUTH Authentication required.\r\n"))
			return GatewaySession{}, ErrGatewayAuthentication
		}
		reply = []byte("%5\r\n$6\r\nserver\r\n$6\r\nvalkey\r\n$7\r\nversion\r\n$5\r\n7.2.0\r\n$5\r\nproto\r\n:3\r\n$2\r\nid\r\n:1\r\n$4\r\nmode\r\n$10\r\nstandalone\r\n")
	default:
		_ = writeFull(conn, []byte("-NOAUTH Authentication required.\r\n"))
		return GatewaySession{}, ErrGatewayAuthentication
	}

	session, err := authorizeGatewayCredential(ctx, auth, cred)
	if err != nil {
		_ = writeFull(conn, []byte("-WRONGPASS invalid username-password pair or user is disabled.\r\n"))
		return GatewaySession{}, err
	}
	if err := writeFull(conn, reply); err != nil {
		return GatewaySession{}, ErrGatewayHandshake
	}
	return session, nil
}

func errorsIsMalformed(err error) bool {
	return err == ErrGatewayMalformed
}

func readValkeyCommand(conn net.Conn, maxBytes int) ([]string, error) {
	var first [1]byte
	if _, err := io.ReadFull(conn, first[:]); err != nil {
		return nil, ErrGatewayHandshake
	}
	if first[0] != '*' {
		line, err := readRESPLine(conn, []byte{first[0]}, maxBytes)
		if err != nil {
			return nil, err
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			return nil, ErrGatewayMalformed
		}
		return fields, nil
	}
	line, err := readRESPLine(conn, []byte{'*'}, maxBytes)
	if err != nil {
		return nil, err
	}
	count, err := strconv.Atoi(line[1:])
	if err != nil || count <= 0 || count > 8 {
		return nil, ErrGatewayMalformed
	}
	total := len(line) + 2
	args := make([]string, 0, count)
	for i := 0; i < count; i++ {
		var prefix [1]byte
		if _, err := io.ReadFull(conn, prefix[:]); err != nil {
			return nil, ErrGatewayHandshake
		}
		if prefix[0] != '$' {
			return nil, ErrGatewayMalformed
		}
		lengthLine, err := readRESPLine(conn, []byte{'$'}, maxBytes)
		if err != nil {
			return nil, err
		}
		length, err := strconv.Atoi(lengthLine[1:])
		if err != nil || length < 0 || length > maxBytes-total {
			return nil, ErrGatewayMalformed
		}
		value := make([]byte, length)
		if _, err := io.ReadFull(conn, value); err != nil {
			return nil, ErrGatewayHandshake
		}
		var crlf [2]byte
		if _, err := io.ReadFull(conn, crlf[:]); err != nil {
			return nil, ErrGatewayHandshake
		}
		if crlf[0] != '\r' || crlf[1] != '\n' {
			return nil, ErrGatewayMalformed
		}
		total += len(lengthLine) + 2 + length + 2
		if total > maxBytes {
			return nil, ErrGatewayMalformed
		}
		args = append(args, string(value))
	}
	return args, nil
}

func readRESPLine(conn net.Conn, prefix []byte, maxBytes int) (string, error) {
	buf := make([]byte, 0, 64)
	buf = append(buf, prefix...)
	if len(buf) > maxBytes {
		return "", ErrGatewayMalformed
	}
	var prev byte
	for {
		var b [1]byte
		if _, err := io.ReadFull(conn, b[:]); err != nil {
			return "", ErrGatewayHandshake
		}
		if b[0] == '\n' {
			if len(buf) == 0 || prev != '\r' {
				return "", ErrGatewayMalformed
			}
			return string(buf[:len(buf)-1]), nil
		}
		buf = append(buf, b[0])
		prev = b[0]
		if len(buf) > maxBytes {
			return "", ErrGatewayMalformed
		}
	}
}

var _ StreamHandshake = ValkeyHandshake{}
