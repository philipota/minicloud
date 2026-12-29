// Package edge models the public security edge in front of MiniCloud. The
// EdgeGateway abstraction keeps the control plane independent from a specific
// gateway implementation; Corvus is the first production adapter and Jetgate
// remains reserved for a later double-layer phase.
package edge

import (
	"context"
	"errors"
	"time"
)

const (
	AdapterCorvus   = "corvus"
	AdapterJetgate  = "jetgate"
	defaultRevision = "unknown"
)

var (
	ErrNotBootstrapped = errors.New("edge gateway not bootstrapped")
	ErrNotSupported    = errors.New("edge adapter not supported")
	ErrUnavailable     = errors.New("edge gateway unavailable")
)

// EdgeRoute is one public host routed through the edge to the internal
// MiniCloud ingress. Upstream is always the internal ingress, never a tenant
// supplied URL.
type EdgeRoute struct {
	Host        string        `json:"host"`
	TenantUID   string        `json:"tenantUid,omitempty"`
	ResourceUID string        `json:"resourceUid,omitempty"`
	Kind        string        `json:"kind"`
	Platform    bool          `json:"platform,omitempty"`
	Profile     string        `json:"profile"`
	Policy      EdgePolicy    `json:"policy"`
	RateLimit   EdgeRateLimit `json:"rateLimit"`

	UpstreamScheme string `json:"upstreamScheme"`
	UpstreamHost   string `json:"upstreamHost"`
	UpstreamPort   int    `json:"upstreamPort"`

	ACMEEmail string `json:"acmeEmail,omitempty"`
}

// EdgeRateLimit describes a per-host/per-tenant bucket pushed to the gateway.
type EdgeRateLimit struct {
	Name              string `json:"name"`
	RequestsPerMinute int    `json:"requestsPerMinute"`
	Burst             int    `json:"burst"`
	MaxConnections    int    `json:"maxConnections,omitempty"`
	StatusCode        int    `json:"statusCode,omitempty"`
	DryRun            bool   `json:"dryRun,omitempty"`
	TenantUID         string `json:"tenantUid,omitempty"`
	Host              string `json:"host"`
}

// EdgePolicy is the resolved security policy for a route. TLS, WAF and rate
// limiting are platform floors and cannot be disabled by a tenant.
type EdgePolicy struct {
	Profile                string                 `json:"profile"`
	TLSForced              bool                   `json:"tlsForced"`
	WAFEnabled             bool                   `json:"wafEnabled"`
	RequestsPerMinute      int                    `json:"requestsPerMinute"`
	Burst                  int                    `json:"burst"`
	MaxConnections         int                    `json:"maxConnections,omitempty"`
	MaxUploadMB            int                    `json:"maxUploadMb,omitempty"`
	BodyInspection         string                 `json:"bodyInspection"`
	BodyOversizePass       []string               `json:"bodyOversizePass,omitempty"`
	UnderAttack            string                 `json:"underAttack"`
	SecurityHeaders        string                 `json:"securityHeaders"`
	UpstreamTimeoutSeconds int                    `json:"upstreamTimeoutSeconds,omitempty"`
	WebSocket              bool                   `json:"websocket"`
	BypassPaths            []string               `json:"bypassPaths,omitempty"`
	ExploitExempt          []EdgeExploitExemption `json:"exploitExempt,omitempty"`
}

type EdgeExploitExemption struct {
	Category string `json:"category"`
	Path     string `json:"path,omitempty"`
}

// EdgeException is a gateway security exception generated from the desired
// state. It is always scoped to one host and to non-capacity checks (challenge,
// under-attack, body inspection), never to TLS, bans or rate limits.
type EdgeException struct {
	Name      string   `json:"name"`
	Reason    string   `json:"reason"`
	Host      string   `json:"host"`
	TenantUID string   `json:"tenantUid,omitempty"`
	Path      string   `json:"path"`
	Methods   []string `json:"methods,omitempty"`
	Skips     []string `json:"skips"`
}

// EdgeDesired is the complete desired public edge configuration derived from
// MiniCloud state.
type EdgeDesired struct {
	Routes              []EdgeRoute     `json:"routes"`
	Streams             []EdgeStream    `json:"streams,omitempty"`
	Exceptions          []EdgeException `json:"exceptions"`
	Rejected            []EdgeRejected  `json:"rejected,omitempty"`
	TrustedProxies      []string        `json:"trustedProxies,omitempty"`
	RealIPHeader        string          `json:"realIpHeader"`
	AutobanExempt       []string        `json:"autobanExempt"`
	AdminEmail          string          `json:"adminEmail,omitempty"`
	TLSProvider         string          `json:"tlsProvider,omitempty"`
	InternalUpstream    EdgeUpstream    `json:"internalUpstream"`
	InternalIngressHost string          `json:"internalIngressHost,omitempty"`
	InternalCAPEM       string          `json:"internalCaPem,omitempty"`
	Revision            string          `json:"revision"`
}

// EdgeRejected records a public resource quarantined during lenient
// reconciliation because its host/domain/edge override is invalid.
type EdgeRejected struct {
	ResourceUID string `json:"resourceUid"`
	TenantUID   string `json:"tenantUid,omitempty"`
	Host        string `json:"host,omitempty"`
	Reason      string `json:"reason"`
}

// EdgeStream is one public TCP stream forwarded by the edge.
// In Corvus termination mode TLS is true: Corvus terminates the public TLS
// session with the ACME certificate and forwards plaintext only to the
// same-pod bridge at ForwardHost:ForwardPort; BackendHost/BackendPort/
// BackendServerName describe the internal-CA TLS target used by that bridge.
// In MiniCloud termination mode TLS is false and the stream is a raw TCP
// passthrough to the MiniCloud public TLS listener.
type EdgeStream struct {
	Host              string `json:"host"`
	TenantUID         string `json:"tenantUid,omitempty"`
	ResourceUID       string `json:"resourceUid,omitempty"`
	IncomingPort      int    `json:"incomingPort"`
	ForwardHost       string `json:"forwardHost"`
	ForwardPort       int    `json:"forwardPort"`
	TLS               bool   `json:"tls"`
	BackendHost       string `json:"backendHost,omitempty"`
	BackendPort       int    `json:"backendPort,omitempty"`
	BackendServerName string `json:"backendServerName,omitempty"`
}

type EdgeUpstream struct {
	Scheme string `json:"scheme"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
}

// EdgeHealth is a sanitized health snapshot returned by an adapter.
type EdgeHealth struct {
	Provider          string            `json:"provider"`
	Available         bool              `json:"available"`
	SetupRequired     bool              `json:"setupRequired"`
	Version           string            `json:"version,omitempty"`
	ConfigVersion     string            `json:"configVersion,omitempty"`
	GatewayUp         *bool             `json:"gatewayUp,omitempty"`
	RedisUp           *bool             `json:"redisUp,omitempty"`
	Bans              int               `json:"bans"`
	UpstreamErrors    int               `json:"upstreamErrors"`
	Certificates      int               `json:"certificates"`
	CertificateErrors int               `json:"certificateErrors,omitempty"`
	DeploymentID      int64             `json:"deploymentId,omitempty"`
	Metrics           map[string]string `json:"metrics,omitempty"`
	CheckedAt         time.Time         `json:"checkedAt"`
}

type EdgeBootstrapResult struct {
	Provider       string `json:"provider"`
	Created        bool   `json:"created"`
	TokenVerified  bool   `json:"tokenVerified"`
	APITokenStored bool   `json:"apiTokenStored"`
}

type EdgeSyncResult struct {
	Provider       string `json:"provider"`
	Revision       string `json:"revision"`
	Routes         int    `json:"routes"`
	Streams        int    `json:"streams,omitempty"`
	RateLimits     int    `json:"rateLimits"`
	Exceptions     int    `json:"exceptions"`
	DeploymentID   int64  `json:"deploymentId,omitempty"`
	RollbackUsed   bool   `json:"rollbackUsed,omitempty"`
	RollbackTarget int64  `json:"rollbackTarget,omitempty"`
}

// EdgeGateway is the implementation-neutral adapter contract.
type EdgeGateway interface {
	Provider() string
	Bootstrap(ctx context.Context) (EdgeBootstrapResult, error)
	Sync(ctx context.Context, desired EdgeDesired) (EdgeSyncResult, error)
	Health(ctx context.Context) (EdgeHealth, error)
	Rollback(ctx context.Context, versionID int64) error
}

// EdgeChain orders one or more gateways from public ingress to the internal
// MiniCloud ingress. Phase 1 contains only Corvus; Jetgate may be prepended
// later without changing the desired state model.
type EdgeChain struct {
	Gateways []EdgeGateway
}

func (c EdgeChain) Bootstrap(ctx context.Context) ([]EdgeBootstrapResult, error) {
	var out []EdgeBootstrapResult
	for _, gw := range c.Gateways {
		if gw == nil {
			continue
		}
		res, err := gw.Bootstrap(ctx)
		if err != nil {
			return out, err
		}
		out = append(out, res)
	}
	return out, nil
}

func (c EdgeChain) Sync(ctx context.Context, desired EdgeDesired) ([]EdgeSyncResult, error) {
	var out []EdgeSyncResult
	for _, gw := range c.Gateways {
		if gw == nil {
			continue
		}
		res, err := gw.Sync(ctx, desired)
		if err != nil {
			return out, err
		}
		out = append(out, res)
	}
	return out, nil
}

func (c EdgeChain) Health(ctx context.Context) ([]EdgeHealth, error) {
	var out []EdgeHealth
	for _, gw := range c.Gateways {
		if gw == nil {
			continue
		}
		res, err := gw.Health(ctx)
		if err != nil {
			return out, err
		}
		out = append(out, res)
	}
	return out, nil
}
