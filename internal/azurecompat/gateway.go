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
	"time"
)

// Gateway network errors. Authentication errors returned to clients or
// surfaced by the gateway never contain raw tokens, passwords or verifier
// diagnostics.
var (
	ErrGatewayProtocol          = errors.New("azurecompat: unsupported gateway protocol")
	ErrGatewayAuthorizerMissing = errors.New("azurecompat: gateway authorizer is not configured")
	ErrGatewayBackendMissing    = errors.New("azurecompat: gateway backend is not configured")
	ErrGatewayListenerMissing   = errors.New("azurecompat: gateway listen address is not configured")
	ErrGatewayAlreadyServing    = errors.New("azurecompat: gateway is already serving")
	ErrGatewayClosed            = errors.New("azurecompat: gateway is closed")
	ErrGatewayHandshake         = errors.New("azurecompat: gateway handshake failed")
	ErrGatewayMalformed         = errors.New("azurecompat: malformed gateway handshake message")
	ErrGatewayAuthentication    = errors.New("azurecompat: gateway authentication failed")
	ErrGatewayConnectionQuota   = errors.New("azurecompat: gateway connection quota exceeded")
)

// GatewayProtocol identifies the wire protocol exposed by a StreamGateway.
type GatewayProtocol string

const (
	GatewayProtocolPostgreSQL GatewayProtocol = "postgresql"
	GatewayProtocolMariaDB    GatewayProtocol = "mariadb"
	GatewayProtocolValkey     GatewayProtocol = "valkey"
)

func normalizeGatewayProtocol(protocol GatewayProtocol) (GatewayProtocol, error) {
	switch strings.ToLower(strings.TrimSpace(string(protocol))) {
	case "", "postgresql", "postgres", "pg":
		return GatewayProtocolPostgreSQL, nil
	case "mariadb", "mysql":
		return GatewayProtocolMariaDB, nil
	case "valkey", "redis":
		return GatewayProtocolValkey, nil
	default:
		return "", ErrGatewayProtocol
	}
}

// GatewayCredential is the credential extracted from a client protocol
// handshake. Token carries the raw MSI/SPN token or password and is never
// included in String/GoString output or protocol error responses.
type GatewayCredential struct {
	Protocol   GatewayProtocol
	Username   string
	Token      string
	Database   string
	Permission string
}

// String returns a representation without token material.
func (c GatewayCredential) String() string {
	return fmt.Sprintf("azurecompat.GatewayCredential{protocol=%q, username=%q, database=%q, token=<redacted>}",
		c.Protocol, c.Username, c.Database)
}

// GoString returns a representation without token material.
func (c GatewayCredential) GoString() string { return c.String() }

// GatewaySession is the sanitized result of a successful token authorization.
// It never contains the raw token or password.
type GatewaySession struct {
	Protocol  GatewayProtocol
	Engine    string
	Username  string
	Database  string
	Role      string
	Principal TokenIdentity
	ExpiresAt time.Time
}

// String returns a representation without token material.
func (s GatewaySession) String() string {
	return fmt.Sprintf("azurecompat.GatewaySession{protocol=%q, engine=%q, username=%q, database=%q, role=%q, principal=%s, expiresAt=%s}",
		s.Protocol, s.Engine, s.Username, s.Database, s.Role, s.Principal.String(), s.ExpiresAt.Format(time.RFC3339))
}

// GoString returns a representation without token material.
func (s GatewaySession) GoString() string { return s.String() }

// GatewayAuthorizer validates a protocol credential against the existing
// SQL/cache token gateways (or a test/injected implementation).
type GatewayAuthorizer interface {
	Authorize(ctx context.Context, cred GatewayCredential) (GatewaySession, error)
}

// GatewayAuthorizerFunc adapts a function to GatewayAuthorizer.
type GatewayAuthorizerFunc func(ctx context.Context, cred GatewayCredential) (GatewaySession, error)

// Authorize implements GatewayAuthorizer.
func (f GatewayAuthorizerFunc) Authorize(ctx context.Context, cred GatewayCredential) (GatewaySession, error) {
	if f == nil {
		return GatewaySession{}, ErrGatewayAuthorizerMissing
	}
	return f(ctx, cred)
}

// StreamHandshake performs the minimal client-facing authentication handshake
// for a wire protocol. Implementations call auth.Authorize with the credential
// extracted from the client, and only write a protocol success response after
// authorization succeeds. Built-in handshakes are PostgreSQLHandshake,
// MariaDBHandshake and ValkeyHandshake.
type StreamHandshake interface {
	Handshake(ctx context.Context, conn net.Conn, auth GatewayAuthorizer) (GatewaySession, error)
}

// StreamHandshakeFunc adapts a function to StreamHandshake.
type StreamHandshakeFunc func(ctx context.Context, conn net.Conn, auth GatewayAuthorizer) (GatewaySession, error)

// Handshake implements StreamHandshake.
func (f StreamHandshakeFunc) Handshake(ctx context.Context, conn net.Conn, auth GatewayAuthorizer) (GatewaySession, error) {
	if f == nil {
		return GatewaySession{}, ErrGatewayHandshake
	}
	return f(ctx, conn, auth)
}

// HandshakeForProtocol returns the built-in minimal handshake for protocol.
func HandshakeForProtocol(protocol GatewayProtocol) (StreamHandshake, error) {
	normalized, err := normalizeGatewayProtocol(protocol)
	if err != nil {
		return nil, err
	}
	switch normalized {
	case GatewayProtocolPostgreSQL:
		return PostgreSQLHandshake{}, nil
	case GatewayProtocolMariaDB:
		return MariaDBHandshake{}, nil
	case GatewayProtocolValkey:
		return ValkeyHandshake{}, nil
	default:
		return nil, ErrGatewayProtocol
	}
}

// StreamGatewayConfig configures a StreamGateway. Only Authorizer is required;
// Listener/ListenAddress and BackendAddress (or DialContext) must identify the
// client and backend endpoints.
type StreamGatewayConfig struct {
	// Protocol selects the default handshake and the protocol passed to the
	// authorizer. It defaults to PostgreSQL when empty.
	Protocol GatewayProtocol
	// Handshake overrides the built-in protocol handshake. It is injectable for
	// tests and custom protocol adapters.
	Handshake StreamHandshake
	// Authorizer validates extracted credentials using the existing MSI/SPN
	// SQL/cache token gateways or a custom implementation. It is required.
	Authorizer GatewayAuthorizer
	// Listener is an optional pre-bound client listener. When nil,
	// ListenAddress is used by Listen/Serve.
	Listener net.Listener
	// ListenAddress is the TCP address used when Listener is nil.
	ListenAddress string
	// BackendAddress is the target backend address. Required unless DialContext
	// is set.
	BackendAddress string
	// BackendNetwork defaults to "tcp".
	BackendNetwork string
	// DialContext optionally overrides backend dialing.
	DialContext func(ctx context.Context, network, address string) (net.Conn, error)
	// HandshakeTimeout bounds client authentication; defaults to 10s.
	HandshakeTimeout time.Duration
	// DialTimeout bounds backend dialing; defaults to 10s.
	DialTimeout time.Duration
	// IdleTimeout bounds inactivity in each relay direction; defaults to 5m.
	IdleTimeout time.Duration
	// MaxSessionDuration optionally caps an authenticated session independently
	// of the token expiry. The token expiry is always enforced when present.
	MaxSessionDuration time.Duration
	// MaxConnections bounds concurrent clients including handshake and relay
	// sessions. Values <= 0 default to 256.
	MaxConnections int
	// Now defaults to time.Now and is used to evaluate token/session expiry.
	Now func() time.Time
}

// StreamGatewaySnapshot is a point-in-time view of gateway activity.
type StreamGatewaySnapshot struct {
	Accepted      uint64
	Rejected      uint64
	Authenticated uint64
	Failed        uint64
	Active        int64
}

// StreamGateway listens for SQL/cache client connections, performs a minimal
// protocol authentication handshake backed by a token gateway, and only then
// dials and relays to the backend. The backend is expected to trust the
// gateway (or be a plain service used behind the gateway) because the relay is
// a raw byte stream after the client handshake completes.
type StreamGateway struct {
	cfg       StreamGatewayConfig
	protocol  GatewayProtocol
	handshake StreamHandshake

	quota chan struct{}

	mu       sync.Mutex
	listener net.Listener
	active   map[*gatewayConn]struct{}
	closed   bool
	closedCh chan struct{}
	serving  bool
	wg       sync.WaitGroup

	accepted      atomic.Uint64
	rejected      atomic.Uint64
	authenticated atomic.Uint64
	failed        atomic.Uint64
	activeCount   atomic.Int64
}

// NewStreamGateway validates cfg and constructs a network gateway.
func NewStreamGateway(cfg StreamGatewayConfig) (*StreamGateway, error) {
	protocol, err := normalizeGatewayProtocol(cfg.Protocol)
	if err != nil {
		return nil, err
	}
	cfg.Protocol = protocol
	if cfg.Authorizer == nil {
		return nil, ErrGatewayAuthorizerMissing
	}
	if cfg.DialContext == nil && strings.TrimSpace(cfg.BackendAddress) == "" {
		return nil, ErrGatewayBackendMissing
	}
	if strings.TrimSpace(cfg.BackendNetwork) == "" {
		cfg.BackendNetwork = "tcp"
	}
	if cfg.Handshake == nil {
		cfg.Handshake, err = HandshakeForProtocol(protocol)
		if err != nil {
			return nil, err
		}
	}
	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = 10 * time.Second
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 10 * time.Second
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 5 * time.Minute
	}
	if cfg.MaxConnections <= 0 {
		cfg.MaxConnections = 256
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &StreamGateway{
		cfg:       cfg,
		protocol:  protocol,
		handshake: cfg.Handshake,
		quota:     make(chan struct{}, cfg.MaxConnections),
		active:    make(map[*gatewayConn]struct{}),
		closedCh:  make(chan struct{}),
	}, nil
}

// Listen binds the configured address if necessary and returns the client
// listening address.
func (g *StreamGateway) Listen() (net.Addr, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, ErrGatewayClosed
	}
	if g.listener != nil {
		return g.listener.Addr(), nil
	}
	if g.cfg.Listener != nil {
		g.listener = g.cfg.Listener
		return g.listener.Addr(), nil
	}
	if strings.TrimSpace(g.cfg.ListenAddress) == "" {
		return nil, ErrGatewayListenerMissing
	}
	listener, err := net.Listen("tcp", g.cfg.ListenAddress)
	if err != nil {
		return nil, err
	}
	g.listener = listener
	return listener.Addr(), nil
}

// Addr returns the listening address or nil when the gateway is not listening.
func (g *StreamGateway) Addr() net.Addr {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.listener == nil {
		return nil
	}
	return g.listener.Addr()
}

// Stats returns a snapshot of gateway counters.
func (g *StreamGateway) Stats() StreamGatewaySnapshot {
	return StreamGatewaySnapshot{
		Accepted:      g.accepted.Load(),
		Rejected:      g.rejected.Load(),
		Authenticated: g.authenticated.Load(),
		Failed:        g.failed.Load(),
		Active:        g.activeCount.Load(),
	}
}

// Serve accepts clients until ctx is cancelled or Close is called. It waits
// for active connection handlers to finish before returning.
func (g *StreamGateway) Serve(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := g.Listen(); err != nil {
		return err
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return ErrGatewayClosed
	}
	if g.serving {
		g.mu.Unlock()
		return ErrGatewayAlreadyServing
	}
	g.serving = true
	listener := g.listener
	g.mu.Unlock()

	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = g.Close()
		case <-stopWatch:
		}
	}()

	var serveErr error
	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || g.isClosed() || ctx.Err() != nil {
				break
			}
			serveErr = err
			break
		}
		if !g.tryAcquireQuota() {
			g.rejected.Add(1)
			_ = conn.Close()
			continue
		}
		client := &gatewayConn{Conn: conn}
		g.mu.Lock()
		if g.closed {
			g.mu.Unlock()
			g.releaseQuota()
			g.rejected.Add(1)
			_ = client.Close()
			continue
		}
		g.active[client] = struct{}{}
		g.accepted.Add(1)
		g.wg.Add(1)
		g.mu.Unlock()

		go func() {
			defer g.wg.Done()
			defer g.releaseQuota()
			defer g.untrackConn(client)
			defer g.activeCount.Add(-1)
			g.activeCount.Add(1)
			g.handleConn(ctx, client)
		}()
	}
	close(stopWatch)
	_ = g.Close()
	g.wg.Wait()

	g.mu.Lock()
	g.serving = false
	g.mu.Unlock()
	return serveErr
}

// Close stops accepting new clients and closes all active client/backend
// connections. It is safe to call multiple times.
func (g *StreamGateway) Close() error {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return nil
	}
	g.closed = true
	close(g.closedCh)
	listener := g.listener
	conns := make([]*gatewayConn, 0, len(g.active))
	for conn := range g.active {
		conns = append(conns, conn)
	}
	g.mu.Unlock()

	var closeErr error
	if listener != nil {
		closeErr = listener.Close()
	}
	for _, conn := range conns {
		_ = conn.Close()
	}
	return closeErr
}

func (g *StreamGateway) isClosed() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.closed
}

func (g *StreamGateway) tryAcquireQuota() bool {
	select {
	case g.quota <- struct{}{}:
		return true
	default:
		return false
	}
}

func (g *StreamGateway) releaseQuota() {
	select {
	case <-g.quota:
	default:
	}
}

func (g *StreamGateway) trackConn(conn net.Conn) (*gatewayConn, bool) {
	wrapped := &gatewayConn{Conn: conn}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, false
	}
	g.active[wrapped] = struct{}{}
	return wrapped, true
}

func (g *StreamGateway) untrackConn(conn *gatewayConn) {
	if conn == nil {
		return
	}
	g.mu.Lock()
	delete(g.active, conn)
	g.mu.Unlock()
	_ = conn.Close()
}

func (g *StreamGateway) handleConn(parent context.Context, client *gatewayConn) {
	sessionCtx, cancelSession := context.WithCancel(parent)
	defer cancelSession()
	go func() {
		select {
		case <-g.closedCh:
			cancelSession()
		case <-sessionCtx.Done():
		}
	}()

	handshakeCtx, cancelHandshake := context.WithTimeout(sessionCtx, g.cfg.HandshakeTimeout)
	defer cancelHandshake()
	_ = client.SetDeadline(time.Now().Add(g.cfg.HandshakeTimeout))

	authorizer := GatewayAuthorizerFunc(func(ctx context.Context, cred GatewayCredential) (GatewaySession, error) {
		if strings.TrimSpace(string(cred.Protocol)) == "" {
			cred.Protocol = g.protocol
		}
		return g.cfg.Authorizer.Authorize(ctx, cred)
	})
	session, err := g.handshake.Handshake(handshakeCtx, client, authorizer)
	if err != nil {
		g.failed.Add(1)
		return
	}
	_ = client.SetDeadline(time.Time{})
	if !session.ExpiresAt.IsZero() && !g.cfg.Now().Before(session.ExpiresAt) {
		g.failed.Add(1)
		return
	}
	g.authenticated.Add(1)

	dialCtx, cancelDial := context.WithTimeout(sessionCtx, g.cfg.DialTimeout)
	upstreamRaw, err := g.dial(dialCtx)
	cancelDial()
	if err != nil {
		g.failed.Add(1)
		return
	}
	upstream, ok := g.trackConn(upstreamRaw)
	if !ok {
		_ = upstreamRaw.Close()
		return
	}
	defer g.untrackConn(upstream)
	_ = client.SetDeadline(time.Time{})
	_ = upstream.SetDeadline(time.Time{})
	g.relaySession(client, upstream, session)
}

func (g *StreamGateway) dial(ctx context.Context) (net.Conn, error) {
	if g.cfg.DialContext != nil {
		return g.cfg.DialContext(ctx, g.cfg.BackendNetwork, g.cfg.BackendAddress)
	}
	var dialer net.Dialer
	return dialer.DialContext(ctx, g.cfg.BackendNetwork, g.cfg.BackendAddress)
}

func (g *StreamGateway) relaySession(client, upstream *gatewayConn, session GatewaySession) {
	idle := g.cfg.IdleTimeout
	sessionDeadline := time.Time{}
	if g.cfg.MaxSessionDuration > 0 {
		sessionDeadline = g.cfg.Now().Add(g.cfg.MaxSessionDuration)
	}
	if !session.ExpiresAt.IsZero() {
		if sessionDeadline.IsZero() || session.ExpiresAt.Before(sessionDeadline) {
			sessionDeadline = session.ExpiresAt
		}
	}
	if !sessionDeadline.IsZero() {
		remaining := sessionDeadline.Sub(g.cfg.Now())
		if remaining <= 0 {
			return
		}
		timer := time.AfterFunc(remaining, func() {
			_ = client.Close()
			_ = upstream.Close()
		})
		defer timer.Stop()
	}

	results := make(chan error, 2)
	go func() {
		err := proxyCopy(upstream, client, idle)
		if err == nil {
			closeWrite(upstream)
		}
		results <- err
	}()
	go func() {
		err := proxyCopy(client, upstream, idle)
		if err == nil {
			closeWrite(client)
		}
		results <- err
	}()

	firstErr := <-results
	if firstErr != nil {
		_ = client.Close()
		_ = upstream.Close()
	}
	<-results
}

func proxyCopy(dst, src net.Conn, idle time.Duration) error {
	buf := make([]byte, 32*1024)
	for {
		if idle > 0 {
			_ = src.SetReadDeadline(time.Now().Add(idle))
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			if idle > 0 {
				_ = dst.SetWriteDeadline(time.Now().Add(idle))
			}
			if err := writeFull(dst, buf[:n]); err != nil {
				return err
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

func closeWrite(conn net.Conn) {
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

func writeFull(conn net.Conn, data []byte) error {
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

type gatewayConn struct {
	net.Conn
	closeOnce sync.Once
	closeErr  error
}

func (c *gatewayConn) Close() error {
	c.closeOnce.Do(func() {
		c.closeErr = c.Conn.Close()
	})
	return c.closeErr
}

func (c *gatewayConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

func sanitizeGatewayAuthError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{
		ErrTokenMissing, ErrTokenInvalid, ErrTokenExpired, ErrTokenNotYetValid,
		ErrTokenAudience, ErrTokenScope, ErrTokenKind, ErrTokenPrincipal,
		ErrTokenVerifierMissing, ErrSQLUnsupportedEngine, ErrCacheEngineUnsupported,
		ErrGatewayAuthentication, ErrGatewayProtocol, ErrGatewayAuthorizerMissing,
	} {
		if errors.Is(err, sentinel) {
			return sentinel
		}
	}
	return ErrGatewayAuthentication
}

func authorizeGatewayCredential(ctx context.Context, auth GatewayAuthorizer, cred GatewayCredential) (GatewaySession, error) {
	if auth == nil {
		return GatewaySession{}, ErrGatewayAuthorizerMissing
	}
	session, err := auth.Authorize(ctx, cred)
	if err != nil {
		return GatewaySession{}, sanitizeGatewayAuthError(err)
	}
	return session, nil
}
