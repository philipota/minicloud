package azurecompat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func gatewayTestNow() time.Time {
	return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
}

func gatewayTestSQLClaims(now time.Time, kind, objectID, clientID string, audience []string, scope string) TokenClaims {
	return TokenClaims{
		Subject:   firstNonEmpty(clientID, objectID),
		ClientID:  clientID,
		ObjectID:  objectID,
		TenantID:  "tenant-1",
		Kind:      kind,
		Audience:  audience,
		Scope:     scope,
		ExpiresAt: now.Add(time.Hour),
		NotBefore: now.Add(-time.Minute),
		IssuedAt:  now.Add(-time.Minute),
		TokenID:   "gateway-jti",
	}
}

func gatewayTestCacheClaims(now time.Time, kind, objectID, clientID string, audience []string, scope string) TokenClaims {
	return TokenClaims{
		Subject:   firstNonEmpty(clientID, objectID),
		ClientID:  clientID,
		ObjectID:  objectID,
		TenantID:  "tenant-1",
		Kind:      kind,
		Audience:  audience,
		Scope:     scope,
		ExpiresAt: now.Add(time.Hour),
		NotBefore: now.Add(-time.Minute),
		IssuedAt:  now.Add(-time.Minute),
		TokenID:   "gateway-cache-jti",
	}
}

func gatewayTestVerifier(tokens map[string]TokenClaims) TokenVerifier {
	return TokenVerifierFunc(func(_ context.Context, raw string) (TokenClaims, error) {
		claims, ok := tokens[raw]
		if !ok {
			// Deliberately echo the token to prove the gateway/token layers never
			// surface verifier diagnostics containing token material.
			return TokenClaims{}, fmt.Errorf("unknown token %s", raw)
		}
		return claims, nil
	})
}

type gatewayEchoBackend struct {
	listener net.Listener
	accepts  atomic.Int64
	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	wg       sync.WaitGroup
	once     sync.Once
}

func startGatewayEchoBackend(t *testing.T) *gatewayEchoBackend {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &gatewayEchoBackend{listener: listener, conns: make(map[net.Conn]struct{})}
	go b.acceptLoop()
	t.Cleanup(b.Close)
	return b
}

func (b *gatewayEchoBackend) Addr() string { return b.listener.Addr().String() }

func (b *gatewayEchoBackend) Accepted() int64 { return b.accepts.Load() }

func (b *gatewayEchoBackend) acceptLoop() {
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

func (b *gatewayEchoBackend) Close() {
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

type gatewayHarness struct {
	gw     *StreamGateway
	addr   string
	cancel context.CancelFunc
	done   chan error
	once   sync.Once
	err    error
}

func startGatewayHarness(t *testing.T, cfg StreamGatewayConfig) *gatewayHarness {
	t.Helper()
	if cfg.Listener == nil && cfg.ListenAddress == "" {
		cfg.ListenAddress = "127.0.0.1:0"
	}
	gw, err := NewStreamGateway(cfg)
	if err != nil {
		t.Fatalf("NewStreamGateway: %v", err)
	}
	return startExistingGatewayHarness(t, gw)
}

func startExistingGatewayHarness(t *testing.T, gw *StreamGateway) *gatewayHarness {
	t.Helper()
	addr, err := gw.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &gatewayHarness{gw: gw, addr: addr.String(), cancel: cancel, done: make(chan error, 1)}
	go func() { h.done <- gw.Serve(ctx) }()
	t.Cleanup(func() {
		if err := h.stop(t); err != nil {
			t.Errorf("gateway Serve returned error: %v", err)
		}
	})
	return h
}

func (h *gatewayHarness) stop(t *testing.T) error {
	t.Helper()
	h.once.Do(func() {
		h.cancel()
		_ = h.gw.Close()
		select {
		case h.err = <-h.done:
		case <-time.After(2 * time.Second):
			h.err = errors.New("gateway Serve did not stop")
		}
	})
	return h.err
}

func gatewayDial(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial gateway: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func waitGatewayCondition(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}

func gatewayReadLine(conn net.Conn) (string, error) {
	buf := make([]byte, 0, 32)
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
	return "", errors.New("line too long")
}

func gatewayLineHandshake() StreamHandshake {
	return StreamHandshakeFunc(func(ctx context.Context, conn net.Conn, auth GatewayAuthorizer) (GatewaySession, error) {
		line, err := gatewayReadLine(conn)
		if err != nil {
			return GatewaySession{}, ErrGatewayHandshake
		}
		parts := strings.SplitN(line, " ", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			_ = writeFull(conn, []byte("DENIED\n"))
			return GatewaySession{}, ErrGatewayMalformed
		}
		session, err := authorizeGatewayCredential(ctx, auth, GatewayCredential{
			Username: parts[0],
			Token:    parts[1],
		})
		if err != nil {
			_ = writeFull(conn, []byte("DENIED\n"))
			return GatewaySession{}, err
		}
		if err := writeFull(conn, []byte("OK\n")); err != nil {
			return GatewaySession{}, ErrGatewayHandshake
		}
		return session, nil
	})
}

func gatewayLineAuthenticate(t *testing.T, conn net.Conn, username, token string) {
	t.Helper()
	if err := writeFull(conn, []byte(username+" "+token+"\n")); err != nil {
		t.Fatalf("write auth line: %v", err)
	}
	line, err := gatewayReadLine(conn)
	if err != nil {
		t.Fatalf("read auth response: %v", err)
	}
	if line != "OK" {
		t.Fatalf("unexpected auth response %q", line)
	}
}

func TestGatewayHandshakeTimeout(t *testing.T) {
	backend := startGatewayEchoBackend(t)
	var authCalls atomic.Int64
	h := startGatewayHarness(t, StreamGatewayConfig{
		Protocol:         GatewayProtocolPostgreSQL,
		BackendAddress:   backend.Addr(),
		HandshakeTimeout: 60 * time.Millisecond,
		DialTimeout:      time.Second,
		IdleTimeout:      time.Second,
		Authorizer: GatewayAuthorizerFunc(func(context.Context, GatewayCredential) (GatewaySession, error) {
			authCalls.Add(1)
			return GatewaySession{Username: "unused", ExpiresAt: time.Now().Add(time.Hour)}, nil
		}),
	})

	conn := gatewayDial(t, h.addr)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	start := time.Now()
	var one [1]byte
	_, err := conn.Read(one[:])
	if err == nil {
		t.Fatal("expected handshake timeout to close connection")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("handshake timeout took too long: %s", elapsed)
	}
	waitGatewayCondition(t, time.Second, func() bool {
		return h.gw.Stats().Failed == 1
	})
	if authCalls.Load() != 0 {
		t.Fatalf("authorizer called %d times without credential", authCalls.Load())
	}
	if backend.Accepted() != 0 {
		t.Fatalf("backend dialed %d times after handshake timeout", backend.Accepted())
	}
	if h.gw.Stats().Authenticated != 0 || h.gw.Stats().Accepted != 1 {
		t.Fatalf("unexpected stats: %+v", h.gw.Stats())
	}
}

func TestGatewayIdleTimeout(t *testing.T) {
	backend := startGatewayEchoBackend(t)
	h := startGatewayHarness(t, StreamGatewayConfig{
		Handshake:        gatewayLineHandshake(),
		BackendAddress:   backend.Addr(),
		HandshakeTimeout: time.Second,
		DialTimeout:      time.Second,
		IdleTimeout:      80 * time.Millisecond,
		Authorizer: GatewayAuthorizerFunc(func(_ context.Context, cred GatewayCredential) (GatewaySession, error) {
			if cred.Token != "idle-secret-token" {
				return GatewaySession{}, ErrTokenInvalid
			}
			return GatewaySession{Username: "idle-user", ExpiresAt: time.Now().Add(time.Hour)}, nil
		}),
	})

	conn := gatewayDial(t, h.addr)
	gatewayLineAuthenticate(t, conn, "idle-user", "idle-secret-token")
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	start := time.Now()
	var one [1]byte
	_, err := conn.Read(one[:])
	if err == nil {
		t.Fatal("expected idle timeout to close connection")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("idle timeout took too long: %s", elapsed)
	}
	waitGatewayCondition(t, time.Second, func() bool {
		return h.gw.Stats().Authenticated == 1 && h.gw.Stats().Active == 0
	})
}

func TestGatewaySessionExpiryClosesActiveConnection(t *testing.T) {
	backend := startGatewayEchoBackend(t)
	expires := time.Now().Add(90 * time.Millisecond)
	h := startGatewayHarness(t, StreamGatewayConfig{
		Handshake:        gatewayLineHandshake(),
		BackendAddress:   backend.Addr(),
		HandshakeTimeout: time.Second,
		DialTimeout:      time.Second,
		IdleTimeout:      5 * time.Second,
		Authorizer: GatewayAuthorizerFunc(func(_ context.Context, cred GatewayCredential) (GatewaySession, error) {
			if cred.Token != "expiring-secret-token" {
				return GatewaySession{}, ErrTokenInvalid
			}
			return GatewaySession{
				Username:  "expiring-user",
				ExpiresAt: expires,
				Principal: TokenIdentity{Kind: TokenKindMSI, PrincipalID: "expiring-principal", ExpiresAt: expires},
			}, nil
		}),
	})

	conn := gatewayDial(t, h.addr)
	gatewayLineAuthenticate(t, conn, "expiring-user", "expiring-secret-token")
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	start := time.Now()
	var one [1]byte
	_, err := conn.Read(one[:])
	if err == nil {
		t.Fatal("expected session expiry to close connection")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("session expiry took too long: %s", elapsed)
	}
	waitGatewayCondition(t, time.Second, func() bool {
		return h.gw.Stats().Authenticated == 1 && h.gw.Stats().Active == 0
	})
}

func TestGatewayConnectionQuota(t *testing.T) {
	backend := startGatewayEchoBackend(t)
	h := startGatewayHarness(t, StreamGatewayConfig{
		Handshake:        gatewayLineHandshake(),
		BackendAddress:   backend.Addr(),
		HandshakeTimeout: time.Second,
		DialTimeout:      time.Second,
		IdleTimeout:      2 * time.Second,
		MaxConnections:   1,
		Authorizer: GatewayAuthorizerFunc(func(_ context.Context, cred GatewayCredential) (GatewaySession, error) {
			if cred.Token != "quota-secret-token" {
				return GatewaySession{}, ErrTokenInvalid
			}
			return GatewaySession{Username: "quota-user", ExpiresAt: time.Now().Add(time.Hour)}, nil
		}),
	})

	first := gatewayDial(t, h.addr)
	gatewayLineAuthenticate(t, first, "quota-user", "quota-secret-token")
	if err := writeFull(first, []byte("one")); err != nil {
		t.Fatalf("write first payload: %v", err)
	}
	echo := make([]byte, 3)
	if _, err := io.ReadFull(first, echo); err != nil {
		t.Fatalf("read first echo: %v", err)
	}
	if string(echo) != "one" {
		t.Fatalf("first echo=%q", echo)
	}

	second := gatewayDial(t, h.addr)
	_ = second.SetReadDeadline(time.Now().Add(time.Second))
	_, _ = second.Write([]byte("quota-user quota-secret-token\n"))
	var one [1]byte
	if _, err := second.Read(one[:]); err == nil {
		t.Fatal("expected quota-rejected connection to be closed")
	}
	waitGatewayCondition(t, time.Second, func() bool {
		return h.gw.Stats().Rejected >= 1
	})
	if backend.Accepted() != 1 {
		t.Fatalf("quota rejected connection reached backend: accepts=%d", backend.Accepted())
	}

	if err := writeFull(first, []byte("two")); err != nil {
		t.Fatalf("write first payload after quota rejection: %v", err)
	}
	if _, err := io.ReadFull(first, echo); err != nil {
		t.Fatalf("read first echo after quota rejection: %v", err)
	}
	if string(echo) != "two" {
		t.Fatalf("first echo after rejection=%q", echo)
	}
}

func TestGatewayCloseStopsActiveSessionsAndServe(t *testing.T) {
	backend := startGatewayEchoBackend(t)
	h := startGatewayHarness(t, StreamGatewayConfig{
		Handshake:        gatewayLineHandshake(),
		BackendAddress:   backend.Addr(),
		HandshakeTimeout: time.Second,
		DialTimeout:      time.Second,
		IdleTimeout:      5 * time.Second,
		Authorizer: GatewayAuthorizerFunc(func(_ context.Context, _ GatewayCredential) (GatewaySession, error) {
			return GatewaySession{Username: "close-user", ExpiresAt: time.Now().Add(time.Hour)}, nil
		}),
	})

	conn := gatewayDial(t, h.addr)
	gatewayLineAuthenticate(t, conn, "close-user", "close-secret-token")
	if err := writeFull(conn, []byte("still-open")); err != nil {
		t.Fatalf("write payload: %v", err)
	}
	buf := make([]byte, len("still-open"))
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read echo: %v", err)
	}

	if err := h.gw.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Close: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	var one [1]byte
	if _, err := conn.Read(one[:]); err == nil {
		t.Fatal("expected active client connection to close")
	}
	if err := h.stop(t); err != nil {
		t.Fatalf("Serve returned error after Close: %v", err)
	}
	if h.gw.Stats().Active != 0 {
		t.Fatalf("active sessions after close: %d", h.gw.Stats().Active)
	}
}

func TestGatewayCustomHandshakeAndAuthorizerOnNetPipe(t *testing.T) {
	const credValue = "pipe-credValue-token"
	client, server := net.Pipe()
	defer client.Close()

	type result struct {
		session GatewaySession
		err     error
	}
	done := make(chan result, 1)
	go func() {
		defer server.Close()
		handshake := StreamHandshakeFunc(func(ctx context.Context, conn net.Conn, auth GatewayAuthorizer) (GatewaySession, error) {
			line, err := gatewayReadLine(conn)
			if err != nil {
				return GatewaySession{}, ErrGatewayHandshake
			}
			parts := strings.SplitN(line, " ", 2)
			if len(parts) != 2 {
				return GatewaySession{}, ErrGatewayMalformed
			}
			session, err := authorizeGatewayCredential(ctx, auth, GatewayCredential{
				Protocol: GatewayProtocolPostgreSQL,
				Username: parts[0],
				Token:    parts[1],
			})
			if err != nil {
				_ = writeFull(conn, []byte("DENIED\n"))
				return GatewaySession{}, err
			}
			if err := writeFull(conn, []byte("WELCOME "+session.Username+"\n")); err != nil {
				return GatewaySession{}, ErrGatewayHandshake
			}
			return session, nil
		})
		authorizer := GatewayAuthorizerFunc(func(_ context.Context, cred GatewayCredential) (GatewaySession, error) {
			if cred.Token != credValue || cred.Username != "alice" {
				return GatewaySession{}, ErrTokenPrincipal
			}
			expires := time.Now().Add(time.Hour)
			return GatewaySession{
				Protocol:  cred.Protocol,
				Username:  "gateway-alice",
				Principal: TokenIdentity{Kind: TokenKindServicePrincipal, PrincipalID: "spn-alice", ExpiresAt: expires},
				ExpiresAt: expires,
			}, nil
		})
		session, err := handshake.Handshake(context.Background(), server, authorizer)
		done <- result{session: session, err: err}
	}()

	if err := writeFull(client, []byte("alice "+credValue+"\n")); err != nil {
		t.Fatal(err)
	}
	line, err := gatewayReadLine(client)
	if err != nil {
		t.Fatal(err)
	}
	if line != "WELCOME gateway-alice" {
		t.Fatalf("response=%q", line)
	}
	if strings.Contains(line, credValue) {
		t.Fatal("handshake response leaked token")
	}
	res := <-done
	if res.err != nil {
		t.Fatalf("Handshake: %v", res.err)
	}
	if res.session.Username != "gateway-alice" || res.session.Principal.PrincipalID != "spn-alice" {
		t.Fatalf("session=%+v", res.session)
	}
}

func TestGatewayNoSecretLeakInErrorsAndResponses(t *testing.T) {
	const credValue = "super-credValue-token-value"
	cred := GatewayCredential{
		Protocol: GatewayProtocolPostgreSQL,
		Username: "user",
		Token:    credValue,
		Database: "db",
	}
	for _, text := range []string{cred.String(), cred.GoString(), fmt.Sprintf("%#v", cred), fmt.Sprintf("%v", cred)} {
		if strings.Contains(text, credValue) {
			t.Fatalf("credential formatting leaked token: %q", text)
		}
	}
	session := GatewaySession{
		Protocol:  GatewayProtocolPostgreSQL,
		Engine:    "postgresql",
		Username:  "gateway-user",
		Principal: TokenIdentity{Kind: TokenKindMSI, PrincipalID: "object-1"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	for _, text := range []string{session.String(), session.GoString(), fmt.Sprintf("%#v", session)} {
		if strings.Contains(text, credValue) {
			t.Fatalf("session formatting leaked token: %q", text)
		}
	}

	client, server := net.Pipe()
	done := make(chan error, 1)
	go func() {
		defer server.Close()
		_, err := PostgreSQLHandshake{}.Handshake(context.Background(), server, GatewayAuthorizerFunc(func(_ context.Context, cred GatewayCredential) (GatewaySession, error) {
			return GatewaySession{}, fmt.Errorf("leaky authorizer rejected %s", cred.Token)
		}))
		done <- err
	}()

	if err := pgWriteStartup(client, "leak-user", "appdb"); err != nil {
		t.Fatal(err)
	}
	msg, err := pgReadMessage(client)
	if err != nil {
		t.Fatal(err)
	}
	if msg.typ != 'R' || len(msg.payload) != 4 || binaryBigEndianUint32(msg.payload) != 3 {
		t.Fatalf("expected cleartext password request, got %q %x", msg.typ, msg.payload)
	}
	if err := pgWritePassword(client, credValue); err != nil {
		t.Fatal(err)
	}
	response, readErr := io.ReadAll(client)
	if readErr != nil {
		t.Fatalf("read response: %v", readErr)
	}
	_ = client.Close()
	handshakeErr := <-done
	if !errors.Is(handshakeErr, ErrGatewayAuthentication) {
		t.Fatalf("handshake error=%v want ErrGatewayAuthentication", handshakeErr)
	}
	if strings.Contains(handshakeErr.Error(), credValue) {
		t.Fatalf("handshake error leaked token: %q", handshakeErr.Error())
	}
	if strings.Contains(string(response), credValue) {
		t.Fatalf("protocol response leaked token: %q", response)
	}

	// Also exercise a real token gateway with a leaky verifier through the
	// PostgreSQL wire handshake.
	now := gatewayTestNow()
	verifier := TokenVerifierFunc(func(_ context.Context, raw string) (TokenClaims, error) {
		return TokenClaims{}, errors.New("verifier echoed " + raw)
	})
	sqlGateway, err := NewSQLTokenGateway(SQLTokenGatewayConfig{Verifier: verifier, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	leakyClient, leakyServer := net.Pipe()
	leakyDone := make(chan error, 1)
	go func() {
		defer leakyServer.Close()
		_, err := PostgreSQLHandshake{}.Handshake(context.Background(), leakyServer, NewSQLGatewayAuthorizer(sqlGateway))
		leakyDone <- err
	}()
	if err := pgWriteStartup(leakyClient, "leak-user", "appdb"); err != nil {
		t.Fatal(err)
	}
	if _, err := pgReadMessage(leakyClient); err != nil {
		t.Fatal(err)
	}
	if err := pgWritePassword(leakyClient, credValue); err != nil {
		t.Fatal(err)
	}
	leakyResponse, readErr := io.ReadAll(leakyClient)
	if readErr != nil {
		t.Fatal(readErr)
	}
	_ = leakyClient.Close()
	leakyErr := <-leakyDone
	if leakyErr == nil {
		t.Fatal("expected leaky verifier to be rejected")
	}
	if strings.Contains(leakyErr.Error(), credValue) || strings.Contains(string(leakyResponse), credValue) {
		t.Fatalf("token leaked: err=%q response=%q", leakyErr, leakyResponse)
	}
}

func binaryBigEndianUint32(data []byte) uint32 {
	return uint32(data[0])<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3])
}

func TestGatewayRequiredConfigValidation(t *testing.T) {
	if _, err := NewStreamGateway(StreamGatewayConfig{BackendAddress: "127.0.0.1:1"}); !errors.Is(err, ErrGatewayAuthorizerMissing) {
		t.Fatalf("missing authorizer error=%v", err)
	}
	_, err := NewStreamGateway(StreamGatewayConfig{
		Protocol:       GatewayProtocol("unknown"),
		BackendAddress: "127.0.0.1:1",
		Authorizer:     GatewayAuthorizerFunc(func(context.Context, GatewayCredential) (GatewaySession, error) { return GatewaySession{}, nil }),
	})
	if !errors.Is(err, ErrGatewayProtocol) {
		t.Fatalf("unknown protocol error=%v", err)
	}
	_, err = NewStreamGateway(StreamGatewayConfig{
		Authorizer: GatewayAuthorizerFunc(func(context.Context, GatewayCredential) (GatewaySession, error) { return GatewaySession{}, nil }),
	})
	if !errors.Is(err, ErrGatewayBackendMissing) {
		t.Fatalf("missing backend error=%v", err)
	}
	_, err = NewSQLStreamGateway(StreamGatewayConfig{BackendAddress: "127.0.0.1:1"}, nil)
	if !errors.Is(err, ErrTokenVerifierMissing) {
		t.Fatalf("nil SQL gateway error=%v", err)
	}
	_, err = NewCacheStreamGateway(StreamGatewayConfig{BackendAddress: "127.0.0.1:1"}, nil)
	if !errors.Is(err, ErrTokenVerifierMissing) {
		t.Fatalf("nil cache gateway error=%v", err)
	}
}
