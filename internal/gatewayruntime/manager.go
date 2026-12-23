// Package gatewayruntime wires the SQL/cache token gateways to network
// listeners. It is runtime plumbing only: each resource gets one managed
// azurecompat.StreamGateway with protocol, backend, authorizer, quotas,
// timeouts and an optional TLS listener.
package gatewayruntime

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/azurecompat"
)

// Manager lifecycle errors. None of these errors include token material or
// verifier diagnostics.
var (
	ErrResourceUIDRequired   = errors.New("gatewayruntime: resource uid is required")
	ErrGatewayNotFound       = errors.New("gatewayruntime: gateway not found")
	ErrGatewayAlreadyRunning = errors.New("gatewayruntime: gateway is already running")
	ErrManagerClosed         = errors.New("gatewayruntime: manager is closed")
	ErrShutdownTimeout       = errors.New("gatewayruntime: gateway did not stop in time")
)

// ManagerConfig holds defaults shared by the per-resource gateways. A
// per-resource GatewayConfig may override any of these values.
//
// Auth precedence for a resource is:
//  1. GatewayConfig.Authorizer (injected/test implementation),
//  2. GatewayConfig.SQLTokenGateway or CacheTokenGateway,
//  3. ManagerConfig.SQLTokenGateway or CacheTokenGateway,
//  4. SQL/cache token gateways built from ManagerConfig.TokenVerifier.
type ManagerConfig struct {
	// TokenVerifier is used to build SQL/cache token gateways when no
	// explicit token gateway or authorizer is supplied for a resource.
	TokenVerifier azurecompat.TokenVerifier
	// SQLTokenGateway and CacheTokenGateway are optional default token
	// gateways for PostgreSQL/MariaDB and Valkey resources.
	SQLTokenGateway   *azurecompat.SQLTokenGateway
	CacheTokenGateway *azurecompat.CacheTokenGateway
	// SQLRequiredPermission / CacheRequiredPermission tighten auto-built
	// token gateways. Empty accepts any permission allowed by the scope.
	SQLRequiredPermission   string
	CacheRequiredPermission string
	// ListenAddress is the default TCP listen address. A resource may still
	// provide its own ListenAddress or pre-bound Listener.
	ListenAddress string
	// TLSConfig, when non-nil, wraps each listener with TLS unless the
	// resource sets DisableTLS or its own TLSConfig (which can be a TLS
	// listener passed through Listener with DisableTLS).
	TLSConfig *tls.Config
	// Timeout and quota defaults forwarded to azurecompat.StreamGateway.
	HandshakeTimeout   time.Duration
	DialTimeout        time.Duration
	IdleTimeout        time.Duration
	MaxSessionDuration time.Duration
	MaxConnections     int
	// Now optionally overrides the clock used by token gateways and session
	// expiry.
	Now func() time.Time
	// DialContext optionally overrides backend dialing for all resources.
	DialContext func(ctx context.Context, network, address string) (net.Conn, error)
	// Context optionally bounds all managed gateways. Cancelling it stops
	// every listener.
	Context context.Context
}

// GatewayConfig configures or starts one per-resource StreamGateway.
type GatewayConfig struct {
	// ResourceUID identifies the resource whose gateway is managed.
	ResourceUID string
	// Protocol is postgresql, mariadb or valkey (with the azurecompat
	// aliases postgres/pg, mysql and redis accepted).
	Protocol azurecompat.GatewayProtocol
	// BackendAddress is the target database/cache address.
	BackendAddress string
	BackendNetwork string
	// ListenAddress or a pre-bound Listener identifies the client endpoint.
	ListenAddress string
	Listener      net.Listener
	// TLSConfig wraps the listener with TLS. When nil, ManagerConfig.TLSConfig
	// is used unless DisableTLS is true.
	TLSConfig  *tls.Config
	DisableTLS bool
	// Authorizer overrides token-gateway derivation and is intended for
	// tests/custom adapters.
	Authorizer azurecompat.GatewayAuthorizer
	// Handshake overrides the built-in protocol handshake.
	Handshake azurecompat.StreamHandshake
	// Token gateway overrides for this resource.
	SQLTokenGateway   *azurecompat.SQLTokenGateway
	CacheTokenGateway *azurecompat.CacheTokenGateway
	// Per-resource timeout, quota and clock overrides. Zero values inherit
	// from ManagerConfig (then azurecompat defaults).
	HandshakeTimeout   time.Duration
	DialTimeout        time.Duration
	IdleTimeout        time.Duration
	MaxSessionDuration time.Duration
	MaxConnections     int
	Now                func() time.Time
	DialContext        func(ctx context.Context, network, address string) (net.Conn, error)
}

// GatewayStatus is a sanitized point-in-time view of one managed gateway. It
// never contains authorizer configuration, credentials or token material.
type GatewayStatus struct {
	ResourceUID    string                            `json:"resourceUid"`
	Protocol       azurecompat.GatewayProtocol       `json:"protocol"`
	BackendAddress string                            `json:"backendAddress"`
	ListenAddress  string                            `json:"listenAddress"`
	Running        bool                              `json:"running"`
	TLS            bool                              `json:"tls"`
	StartedAt      time.Time                         `json:"startedAt,omitempty"`
	Stats          azurecompat.StreamGatewaySnapshot `json:"stats"`
}

type managedGateway struct {
	resourceUID    string
	protocol       azurecompat.GatewayProtocol
	backendAddress string
	tlsEnabled     bool
	startedAt      time.Time
	gateway        *azurecompat.StreamGateway

	mu       sync.Mutex
	running  bool
	serveErr error
	done     chan struct{}
}

func (e *managedGateway) snapshot() GatewayStatus {
	e.mu.Lock()
	running := e.running
	e.mu.Unlock()
	addr := ""
	if listenerAddr := e.gateway.Addr(); listenerAddr != nil {
		addr = listenerAddr.String()
	}
	return GatewayStatus{
		ResourceUID:    e.resourceUID,
		Protocol:       e.protocol,
		BackendAddress: e.backendAddress,
		ListenAddress:  addr,
		Running:        running,
		TLS:            e.tlsEnabled,
		StartedAt:      e.startedAt,
		Stats:          e.gateway.Stats(),
	}
}

// Manager owns one StreamGateway per resource UID.
type Manager struct {
	cfg ManagerConfig

	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	entries map[string]*managedGateway
	closed  bool
}

// NewManager validates cfg and returns a manager with no running gateways.
func NewManager(cfg ManagerConfig) (*Manager, error) {
	base := cfg.Context
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	return &Manager{
		cfg:     cfg,
		ctx:     ctx,
		cancel:  cancel,
		entries: make(map[string]*managedGateway),
	}, nil
}

// Start binds and serves a StreamGateway for cfg.ResourceUID. It returns once
// the listener is bound; auth/relay run in the background until Stop or
// Close.
func (m *Manager) Start(cfg GatewayConfig) (GatewayStatus, error) {
	uid := strings.TrimSpace(cfg.ResourceUID)
	if uid == "" {
		return GatewayStatus{}, ErrResourceUIDRequired
	}
	protocol, err := normalizeProtocol(cfg.Protocol)
	if err != nil {
		return GatewayStatus{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return GatewayStatus{}, ErrManagerClosed
	}
	if existing, ok := m.entries[uid]; ok {
		existing.mu.Lock()
		running := existing.running
		existing.mu.Unlock()
		if running {
			return GatewayStatus{}, ErrGatewayAlreadyRunning
		}
	}

	authorizer, err := m.authorizerFor(cfg, protocol)
	if err != nil {
		return GatewayStatus{}, err
	}

	listenAddress := strings.TrimSpace(cfg.ListenAddress)
	if listenAddress == "" {
		listenAddress = strings.TrimSpace(m.cfg.ListenAddress)
	}
	var tlsCfg *tls.Config
	if !cfg.DisableTLS {
		tlsCfg = cfg.TLSConfig
		if tlsCfg == nil {
			tlsCfg = m.cfg.TLSConfig
		}
	}

	var listener net.Listener
	var createdRaw net.Listener
	if tlsCfg != nil {
		if cfg.Listener != nil {
			listener = tls.NewListener(cfg.Listener, tlsCfg)
		} else {
			if listenAddress == "" {
				return GatewayStatus{}, azurecompat.ErrGatewayListenerMissing
			}
			raw, listenErr := net.Listen("tcp", listenAddress)
			if listenErr != nil {
				return GatewayStatus{}, listenErr
			}
			createdRaw = raw
			listener = tls.NewListener(raw, tlsCfg)
		}
	} else {
		listener = cfg.Listener
	}

	streamCfg := azurecompat.StreamGatewayConfig{
		Protocol:           protocol,
		Handshake:          cfg.Handshake,
		Authorizer:         authorizer,
		Listener:           listener,
		ListenAddress:      listenAddress,
		BackendAddress:     strings.TrimSpace(cfg.BackendAddress),
		BackendNetwork:     strings.TrimSpace(cfg.BackendNetwork),
		DialContext:        firstDialer(cfg.DialContext, m.cfg.DialContext),
		HandshakeTimeout:   firstDuration(cfg.HandshakeTimeout, m.cfg.HandshakeTimeout),
		DialTimeout:        firstDuration(cfg.DialTimeout, m.cfg.DialTimeout),
		IdleTimeout:        firstDuration(cfg.IdleTimeout, m.cfg.IdleTimeout),
		MaxSessionDuration: firstDuration(cfg.MaxSessionDuration, m.cfg.MaxSessionDuration),
		MaxConnections:     firstInt(cfg.MaxConnections, m.cfg.MaxConnections),
		Now:                firstClock(cfg.Now, m.cfg.Now),
	}
	gateway, err := azurecompat.NewStreamGateway(streamCfg)
	if err != nil {
		if createdRaw != nil {
			_ = createdRaw.Close()
		}
		return GatewayStatus{}, err
	}
	if _, err := gateway.Listen(); err != nil {
		_ = gateway.Close()
		return GatewayStatus{}, err
	}

	entry := &managedGateway{
		resourceUID:    uid,
		protocol:       protocol,
		backendAddress: streamCfg.BackendAddress,
		tlsEnabled:     tlsCfg != nil,
		startedAt:      time.Now().UTC(),
		gateway:        gateway,
		running:        true,
		done:           make(chan struct{}),
	}
	m.entries[uid] = entry
	go func() {
		defer close(entry.done)
		serveErr := gateway.Serve(m.ctx)
		entry.mu.Lock()
		entry.serveErr = serveErr
		entry.running = false
		entry.mu.Unlock()
	}()
	return entry.snapshot(), nil
}

func (m *Manager) authorizerFor(cfg GatewayConfig, protocol azurecompat.GatewayProtocol) (azurecompat.GatewayAuthorizer, error) {
	if cfg.Authorizer != nil {
		return cfg.Authorizer, nil
	}
	switch protocol {
	case azurecompat.GatewayProtocolPostgreSQL, azurecompat.GatewayProtocolMariaDB:
		gateway := cfg.SQLTokenGateway
		if gateway == nil {
			gateway = m.cfg.SQLTokenGateway
		}
		if gateway == nil {
			if m.cfg.TokenVerifier == nil {
				return nil, azurecompat.ErrTokenVerifierMissing
			}
			built, err := azurecompat.NewSQLTokenGateway(azurecompat.SQLTokenGatewayConfig{
				Verifier:           m.cfg.TokenVerifier,
				Now:                firstClock(cfg.Now, m.cfg.Now),
				RequiredPermission: m.cfg.SQLRequiredPermission,
			})
			if err != nil {
				return nil, err
			}
			gateway = built
		}
		return azurecompat.NewSQLGatewayAuthorizer(gateway), nil
	case azurecompat.GatewayProtocolValkey:
		gateway := cfg.CacheTokenGateway
		if gateway == nil {
			gateway = m.cfg.CacheTokenGateway
		}
		if gateway == nil {
			if m.cfg.TokenVerifier == nil {
				return nil, azurecompat.ErrTokenVerifierMissing
			}
			built, err := azurecompat.NewCacheTokenGateway(azurecompat.CacheTokenGatewayConfig{
				Verifier:           m.cfg.TokenVerifier,
				Now:                firstClock(cfg.Now, m.cfg.Now),
				RequiredPermission: m.cfg.CacheRequiredPermission,
			})
			if err != nil {
				return nil, err
			}
			gateway = built
		}
		return azurecompat.NewCacheGatewayAuthorizer(gateway), nil
	default:
		return nil, azurecompat.ErrGatewayProtocol
	}
}

// Stop closes the listener and active sessions for resourceUID and waits for
// its Serve goroutine to finish. Stopping an already stopped known resource is
// a no-op.
func (m *Manager) Stop(resourceUID string) error {
	uid := strings.TrimSpace(resourceUID)
	if uid == "" {
		return ErrResourceUIDRequired
	}
	m.mu.Lock()
	entry, ok := m.entries[uid]
	m.mu.Unlock()
	if !ok {
		return ErrGatewayNotFound
	}
	if err := entry.gateway.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		// The listener may already have been closed by Serve; keep stopping
		// and report only shutdown timeouts.
	}
	select {
	case <-entry.done:
	case <-time.After(5 * time.Second):
		return ErrShutdownTimeout
	}
	entry.mu.Lock()
	entry.running = false
	entry.mu.Unlock()
	return nil
}

// Status returns the sanitized status for resourceUID.
func (m *Manager) Status(resourceUID string) (GatewayStatus, bool) {
	uid := strings.TrimSpace(resourceUID)
	if uid == "" {
		return GatewayStatus{}, false
	}
	m.mu.Lock()
	entry, ok := m.entries[uid]
	m.mu.Unlock()
	if !ok {
		return GatewayStatus{}, false
	}
	return entry.snapshot(), true
}

// List returns every known managed gateway (running or stopped) sorted by
// resource UID.
func (m *Manager) List() []GatewayStatus {
	m.mu.Lock()
	entries := make([]*managedGateway, 0, len(m.entries))
	for _, entry := range m.entries {
		entries = append(entries, entry)
	}
	m.mu.Unlock()
	out := make([]GatewayStatus, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.snapshot())
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ResourceUID < out[j].ResourceUID
	})
	return out
}

// Close stops every managed gateway and rejects subsequent Start calls. It is
// safe to call multiple times.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	m.cancel()
	entries := make([]*managedGateway, 0, len(m.entries))
	for _, entry := range m.entries {
		entries = append(entries, entry)
	}
	m.mu.Unlock()

	var errs []error
	for _, entry := range entries {
		if err := entry.gateway.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			errs = append(errs, err)
		}
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for _, entry := range entries {
		select {
		case <-entry.done:
		case <-timer.C:
			errs = append(errs, ErrShutdownTimeout)
			return errors.Join(errs...)
		}
		entry.mu.Lock()
		entry.running = false
		entry.mu.Unlock()
	}
	return errors.Join(errs...)
}

func normalizeProtocol(protocol azurecompat.GatewayProtocol) (azurecompat.GatewayProtocol, error) {
	switch strings.ToLower(strings.TrimSpace(string(protocol))) {
	case "", "postgresql", "postgres", "pg":
		return azurecompat.GatewayProtocolPostgreSQL, nil
	case "mariadb", "mysql":
		return azurecompat.GatewayProtocolMariaDB, nil
	case "valkey", "redis":
		return azurecompat.GatewayProtocolValkey, nil
	default:
		return "", azurecompat.ErrGatewayProtocol
	}
}

func firstDuration(values ...time.Duration) time.Duration {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func firstInt(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func firstClock(values ...func() time.Time) func() time.Time {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func firstDialer(values ...func(context.Context, string, string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}
