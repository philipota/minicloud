package edge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/projection"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/store"
)

const (
	SettingEdgeRuntime          = "edge/runtime"
	SettingEdgeSync             = "edge/sync"
	SettingEdgeStatus           = "edge/status"
	SettingEdgeAlerts           = "edge/alerts"
	SettingEdgeActivity         = "edge/activity"
	SettingEdgeProjectionTenant = "edge/projection-tenant"
)

type ManagerConfig struct {
	Store                   *store.Store
	Secrets                 SecretStore
	Runtime                 cloudruntime.Runtime
	Adapter                 EdgeGateway
	Audit                   *audit.Logger
	PublicURL               string
	AdminURL                string
	AdminEmail              string
	ACMEEmail               string
	Image                   string
	InternalDomain          string
	InternalIngressListen   string
	PublicIngressHTTPListen string
	PublicMQTTTLSListen     string
	TLSProvider             string
	InternalCAPEM           []byte
	HTTPPort                int
	HTTPSPort               int
	MQTTTLSPort             int
	ChatC2SPublicPort       int
	ChatC2SForwardPort      int
	ChatBridgePort          int
	ChatTURNForwardPort     int
	TrustedProxies          []string
	StateDir                string
	BackupRetention         int
	HTTPClient              *http.Client
	AlertClient             *http.Client
	AlertMinInterval        time.Duration
	Now                     func() time.Time
}

type RuntimeState struct {
	Provider    string    `json:"provider"`
	ResourceUID string    `json:"resourceUid"`
	Image       string    `json:"image,omitempty"`
	Deployed    bool      `json:"deployed"`
	Running     bool      `json:"running"`
	Skipped     bool      `json:"skipped,omitempty"`
	CheckedAt   time.Time `json:"checkedAt"`
}

type BootstrapOutcome struct {
	Runtime  RuntimeState          `json:"runtime"`
	Gateways []EdgeBootstrapResult `json:"gateways"`
}

type SyncOutcome struct {
	Runtime RuntimeState   `json:"runtime"`
	Desired EdgeDesired    `json:"desired"`
	Result  EdgeSyncResult `json:"result"`
}

type edgeAlertState struct {
	Active        bool      `json:"active"`
	LastStatus    string    `json:"lastStatus,omitempty"`
	LastReason    string    `json:"lastReason,omitempty"`
	LastAttemptAt time.Time `json:"lastAttemptAt,omitempty"`
	LastSuccess   bool      `json:"lastSuccess"`
	LastError     string    `json:"lastError,omitempty"`
}

type EdgeStatus struct {
	EdgeHealth
	Runtime      RuntimeState `json:"runtime"`
	Error        string       `json:"error,omitempty"`
	SyncStatus   string       `json:"syncStatus,omitempty"`
	SyncError    string       `json:"syncError,omitempty"`
	SyncRevision string       `json:"syncRevision,omitempty"`
	SyncAt       *time.Time   `json:"syncAt,omitempty"`
}

type runtimeSetting struct {
	Fingerprint string    `json:"fingerprint"`
	ResourceUID string    `json:"resourceUid"`
	Image       string    `json:"image,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type syncSetting struct {
	Provider     string    `json:"provider"`
	Revision     string    `json:"revision"`
	Routes       int       `json:"routes"`
	Exceptions   int       `json:"exceptions"`
	Rejected     int       `json:"rejected,omitempty"`
	Status       string    `json:"status,omitempty"`
	Error        string    `json:"error,omitempty"`
	DeploymentID int64     `json:"deploymentId,omitempty"`
	SyncedAt     time.Time `json:"syncedAt"`
}

// EdgeActivity stores lightweight last-attempt timestamps separately from the
// state-change settings so frequent health/sync ticks do not rewrite
// edge/status or edge/sync when nothing changed.
type EdgeActivity struct {
	HealthCheckedAt time.Time `json:"healthCheckedAt,omitempty"`
	SyncAttemptedAt time.Time `json:"syncAttemptedAt,omitempty"`
	SyncSucceededAt time.Time `json:"syncSucceededAt,omitempty"`
	SyncRevision    string    `json:"syncRevision,omitempty"`
}

func ReadEdgeActivity(ctx context.Context, st *store.Store) (EdgeActivity, bool) {
	if st == nil {
		return EdgeActivity{}, false
	}
	raw, err := st.GetSetting(ctx, SettingEdgeActivity)
	if err != nil {
		return EdgeActivity{}, false
	}
	var activity EdgeActivity
	if json.Unmarshal(raw.Value, &activity) != nil {
		return EdgeActivity{}, false
	}
	return activity, true
}

type Manager struct {
	cfg         ManagerConfig
	adapter     EdgeGateway
	chain       EdgeChain
	ingressHost string
	ingressPort int
	pki         *pki.Manager
}

func NewManager(cfg ManagerConfig) (*Manager, error) {
	if cfg.Store == nil {
		return nil, errors.New("edge: store requis")
	}
	if cfg.Secrets == nil {
		return nil, errors.New("edge: secret store requis")
	}
	if cfg.Runtime == nil {
		return nil, errors.New("edge: runtime requis")
	}
	if strings.TrimSpace(cfg.Image) == "" {
		cfg.Image = DefaultCorvusImage
	}
	if !DefaultCorvusImagePinned(cfg.Image) {
		return nil, fmt.Errorf("edge: image Corvus non épinglée: %q", cfg.Image)
	}
	if err := cloudruntime.ValidateImageRef(cfg.Image); err != nil {
		return nil, fmt.Errorf("edge: %w", err)
	}
	if strings.TrimSpace(cfg.AdminEmail) == "" {
		cfg.AdminEmail = "edge@minicloud.local"
	}
	listen := strings.TrimSpace(cfg.InternalIngressListen)
	if listen == "" {
		listen = DefaultInternalIngressHTTPSListen
	}
	host, portText, err := net.SplitHostPort(listen)
	if err != nil {
		return nil, fmt.Errorf("edge: ingress interne invalide %q: %w", listen, err)
	}
	port := outputPort(portText)
	if port <= 0 || port > 65535 || port == 80 || port == 443 {
		return nil, fmt.Errorf("edge: port ingress interne invalide %q", listen)
	}
	if ip := net.ParseIP(strings.TrimSpace(host)); ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("edge: ingress interne doit être loopback, reçu %q", host)
	}
	tlsProvider, err := NormalizeTLSTermination(cfg.TLSProvider)
	if err != nil {
		return nil, fmt.Errorf("edge: %w", err)
	}
	cfg.TLSProvider = tlsProvider
	if strings.TrimSpace(cfg.PublicIngressHTTPListen) == "" {
		cfg.PublicIngressHTTPListen = DefaultInternalIngressListen
	}
	if err := ValidateInternalIngressListen(cfg.PublicIngressHTTPListen); err != nil {
		return nil, fmt.Errorf("edge: %w", err)
	}
	if strings.TrimSpace(cfg.PublicMQTTTLSListen) == "" {
		cfg.PublicMQTTTLSListen = DefaultPublicMQTTTLSListen
	}
	if err := ValidateInternalIngressListen(cfg.PublicMQTTTLSListen); err != nil {
		return nil, fmt.Errorf("edge: %w", err)
	}
	if cfg.HTTPPort == 0 {
		cfg.HTTPPort = DefaultCorvusHTTPPort
	}
	if cfg.HTTPSPort == 0 {
		cfg.HTTPSPort = DefaultCorvusHTTPSPort
	}
	if cfg.MQTTTLSPort == 0 {
		cfg.MQTTTLSPort = DefaultCorvusMQTTTLSHostPort
	}
	if cfg.ChatC2SForwardPort < 0 || cfg.ChatC2SForwardPort > 65535 {
		return nil, fmt.Errorf("edge: port c2s interne Chat invalide: %d", cfg.ChatC2SForwardPort)
	}
	if cfg.ChatC2SForwardPort > 0 && cfg.ChatC2SPublicPort == 0 {
		cfg.ChatC2SPublicPort = DefaultCorvusXMPPTLSHostPort
	}
	if cfg.ChatBridgePort < 0 || cfg.ChatBridgePort > 65535 {
		return nil, fmt.Errorf("edge: port bridge XMPP invalide: %d", cfg.ChatBridgePort)
	}
	if cfg.ChatC2SForwardPort > 0 && cfg.ChatBridgePort == 0 {
		cfg.ChatBridgePort = DefaultCorvusXMPPBridgePort
	}
	if cfg.ChatC2SPublicPort < 0 || cfg.ChatC2SPublicPort > 65535 {
		return nil, fmt.Errorf("edge: port public c2s Chat invalide: %d", cfg.ChatC2SPublicPort)
	}
	if cfg.ChatTURNForwardPort < 0 || cfg.ChatTURNForwardPort > 65535 {
		return nil, fmt.Errorf("edge: port TURN interne Chat invalide: %d", cfg.ChatTURNForwardPort)
	}
	if cfg.ChatTURNForwardPort > 0 && (cfg.HTTPPort == DefaultCorvusTURNSTLSHostPort ||
		cfg.HTTPSPort == DefaultCorvusTURNSTLSHostPort || cfg.MQTTTLSPort == DefaultCorvusTURNSTLSHostPort) {
		return nil, fmt.Errorf("edge: port TURN public en conflit avec un autre port public")
	}
	if cfg.HTTPPort < 1024 || cfg.HTTPPort > 65535 || cfg.HTTPSPort < 1024 || cfg.HTTPSPort > 65535 || cfg.MQTTTLSPort < 1024 || cfg.MQTTTLSPort > 65535 {
		return nil, fmt.Errorf("edge: ports publics invalides (http=%d https=%d mqtt-tls=%d); ports >= 1024 requis", cfg.HTTPPort, cfg.HTTPSPort, cfg.MQTTTLSPort)
	}
	if cfg.ChatC2SPublicPort > 0 && (cfg.ChatC2SPublicPort < 1024 || cfg.ChatC2SPublicPort > 65535 || cfg.ChatC2SPublicPort == cfg.HTTPPort || cfg.ChatC2SPublicPort == cfg.HTTPSPort || cfg.ChatC2SPublicPort == cfg.MQTTTLSPort) {
		return nil, fmt.Errorf("edge: port public c2s Chat invalide ou en conflit: %d", cfg.ChatC2SPublicPort)
	}
	if cfg.HTTPPort == cfg.HTTPSPort || cfg.MQTTTLSPort == cfg.HTTPPort || cfg.MQTTTLSPort == cfg.HTTPSPort {
		return nil, fmt.Errorf("edge: ports publics HTTP/HTTPS/MQTT TLS identiques ou en collision (http=%d https=%d mqtt-tls=%d)", cfg.HTTPPort, cfg.HTTPSPort, cfg.MQTTTLSPort)
	}
	for name, candidate := range map[string]int{"http": cfg.HTTPPort, "https": cfg.HTTPSPort, "mqtt-tls": cfg.MQTTTLSPort} {
		if candidate == 9443 || candidate == 9200 || candidate == port {
			return nil, fmt.Errorf("edge: port public %s %d en conflit avec admin/health/ingress interne", name, candidate)
		}
	}
	var pkiMgr *pki.Manager
	if strings.TrimSpace(cfg.StateDir) != "" {
		if loaded, perr := pki.NewManager(cfg.StateDir); perr == nil {
			pkiMgr = loaded
			if len(bytes.TrimSpace(cfg.InternalCAPEM)) == 0 {
				if bundle, berr := pkiMgr.TrustBundlePEM(); berr == nil {
					cfg.InternalCAPEM = bundle
				}
			}
		}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.AlertMinInterval <= 0 {
		cfg.AlertMinInterval = 30 * time.Minute
	}
	if cfg.AlertClient == nil {
		cfg.AlertClient = &http.Client{Timeout: 10 * time.Second}
	}
	adapter := cfg.Adapter
	if adapter == nil {
		adminURL := strings.TrimSpace(cfg.AdminURL)
		if adminURL == "" {
			adminURL = "https://" + CorvusAdminListen
		}
		adapter, err = NewCorvusAdapter(CorvusConfig{
			BaseURL: adminURL, AdminEmail: cfg.AdminEmail, SecretStore: cfg.Secrets, HTTPClient: cfg.HTTPClient,
		})
		if err != nil {
			return nil, err
		}
	}
	chain := EdgeChain{Gateways: []EdgeGateway{adapter}}
	return &Manager{cfg: cfg, adapter: adapter, chain: chain, ingressHost: host, ingressPort: port, pki: pkiMgr}, nil
}

func (m *Manager) audit(ctx context.Context, action, result string, details map[string]any) {
	if m == nil || m.cfg.Audit == nil {
		return
	}
	_ = m.cfg.Audit.Record(ctx, domain.AuditEvent{
		ActorUID: "system", Action: action, TargetUID: CorvusResourceUID, TargetKind: "edge", Result: result, Details: details,
	})
}

func (m *Manager) now() time.Time {
	if m != nil && m.cfg.Now != nil {
		return m.cfg.Now().UTC()
	}
	return time.Now().UTC()
}

func runtimeFingerprint(spec cloudruntime.ServiceSpec, setupToken string) string {
	raw, _ := json.Marshal(spec)
	h := sha256.New()
	_, _ = h.Write(raw)
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(setupToken))
	return hex.EncodeToString(h.Sum(nil))
}

// edgeTenantUID resolves a stable tenant UID for the platform-edge Corvus
// projection identity. The Corvus bootstrap secrets are tenant-agnostic (stored
// under an empty tenant scope), but a managed identity needs a real tenant for
// the token endpoint route.
//
// The chosen tenant UID is persisted in a setting and reused on every call, so
// deleting the first tenant never silently rebinds the Corvus identity to a
// different tenant: the persisted tenant is only replaced when it no longer
// exists, and the replacement is chosen deterministically (lowest UID). An empty
// UID (with no error) means no tenant exists yet and the projection identity is
// deferred, leaving the caller to skip projection rather than emit a spec that
// would fail the secret-sync sidecar.
func (m *Manager) edgeTenantUID(ctx context.Context) (string, error) {
	if m == nil || m.cfg.Store == nil {
		return "", nil
	}
	// Reuse the persisted selection while the tenant still exists.
	if raw, err := m.cfg.Store.GetSetting(ctx, SettingEdgeProjectionTenant); err == nil {
		var sel struct {
			TenantUID string `json:"tenantUid"`
		}
		if json.Unmarshal(raw.Value, &sel) == nil && strings.TrimSpace(sel.TenantUID) != "" {
			if _, terr := m.cfg.Store.GetTenant(ctx, sel.TenantUID); terr == nil {
				return sel.TenantUID, nil
			}
		}
	}
	tenants, err := m.cfg.Store.ListTenants(ctx)
	if err != nil {
		return "", err
	}
	if len(tenants) == 0 {
		return "", nil
	}
	// Deterministic selection (lowest UID) independent of tenant name ordering.
	sel := tenants[0]
	for _, t := range tenants[1:] {
		if t.UID < sel.UID {
			sel = t
		}
	}
	_ = m.saveSetting(ctx, SettingEdgeProjectionTenant, struct {
		TenantUID string `json:"tenantUid"`
	}{TenantUID: sel.UID})
	return sel.UID, nil
}

func (m *Manager) loadRuntimeSetting(ctx context.Context) (runtimeSetting, bool, error) {
	raw, err := m.cfg.Store.GetSetting(ctx, SettingEdgeRuntime)
	if errors.Is(err, store.ErrNotFound) {
		return runtimeSetting{}, false, nil
	}
	if err != nil {
		return runtimeSetting{}, false, err
	}
	var setting runtimeSetting
	if err := json.Unmarshal(raw.Value, &setting); err != nil {
		return setting, false, nil
	}
	return setting, true, nil
}

func (m *Manager) saveSetting(ctx context.Context, section string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return m.cfg.Store.SaveSetting(ctx, domain.Setting{Section: section, Value: raw, UpdatedBy: "edge"})
}

func (m *Manager) updateActivity(ctx context.Context, mutate func(*EdgeActivity)) {
	if m == nil || m.cfg.Store == nil || mutate == nil {
		return
	}
	activity, _ := ReadEdgeActivity(ctx, m.cfg.Store)
	mutate(&activity)
	_ = m.saveSetting(ctx, SettingEdgeActivity, activity)
}

func (m *Manager) recordSyncAttempt(ctx context.Context, at time.Time, succeeded bool, revision string) {
	m.updateActivity(ctx, func(activity *EdgeActivity) {
		activity.SyncAttemptedAt = at
		if succeeded {
			activity.SyncSucceededAt = at
			activity.SyncRevision = revision
		}
	})
}

func edgeStatusChanged(previous, current EdgeStatus) bool {
	normalize := func(s EdgeStatus) EdgeStatus {
		s.CheckedAt = time.Time{}
		s.Runtime.CheckedAt = time.Time{}
		s.SyncAt = nil
		return s
	}
	return !reflect.DeepEqual(normalize(previous), normalize(current))
}

// persistEdgeStatus writes edge/status only when its meaningful state changed.
// Last health attempts are tracked in edge/activity instead.
func (m *Manager) persistEdgeStatus(ctx context.Context, status EdgeStatus) (bool, error) {
	previous := EdgeStatus{}
	hasPrevious := false
	if raw, err := m.cfg.Store.GetSetting(ctx, SettingEdgeStatus); err == nil {
		hasPrevious = json.Unmarshal(raw.Value, &previous) == nil
	}
	changed := !hasPrevious || edgeStatusChanged(previous, status)
	if !changed {
		return false, nil
	}
	return true, m.saveSetting(ctx, SettingEdgeStatus, status)
}

// EnsureRuntime creates the hardened Corvus workload when needed and leaves it
// untouched when the desired fingerprint matches and the workload is running.
func (m *Manager) EnsureRuntime(ctx context.Context) (RuntimeState, error) {
	state := RuntimeState{Provider: AdapterCorvus, ResourceUID: CorvusResourceUID, Image: m.cfg.Image, CheckedAt: m.now()}
	setupToken, err := ensureEdgeSecret(ctx, m.cfg.Secrets, SecretRefCorvusSetupToken, 32)
	if err != nil {
		return state, err
	}
	if _, err := ensureEdgeSecret(ctx, m.cfg.Secrets, SecretRefCorvusAdminPassword, 32); err != nil {
		return state, err
	}
	var bridge, xmppBridge *CorvusMQTTBridgeConfig
	if m.cfg.TLSProvider == TLSTerminationCorvus {
		desired, derr := m.Desired(ctx)
		if derr != nil {
			return state, fmt.Errorf("edge: état désiré: %w", derr)
		}
		for _, stream := range desired.Streams {
			if !stream.TLS || strings.TrimSpace(stream.BackendHost) == "" || stream.BackendPort <= 0 {
				continue
			}
			config := &CorvusMQTTBridgeConfig{
				TargetHost: strings.TrimSpace(stream.BackendHost),
				TargetPort: stream.BackendPort,
				ServerName: strings.TrimSpace(stream.BackendServerName),
			}
			if stream.IncomingPort == DefaultCorvusXMPPTLSContainerPort {
				xmppBridge = config
			} else if bridge == nil {
				bridge = config
			}
		}
	}
	xmppClientPort := 0
	if m.cfg.TLSProvider == TLSTerminationCorvus && m.cfg.ChatC2SForwardPort > 0 {
		xmppClientPort = m.cfg.ChatC2SPublicPort
		if xmppClientPort == 0 {
			xmppClientPort = DefaultCorvusXMPPTLSHostPort
		}
	}
	turnClientPort := 0
	if m.cfg.TLSProvider == TLSTerminationCorvus && m.cfg.ChatTURNForwardPort > 0 {
		turnClientPort = DefaultCorvusTURNSTLSHostPort
	}
	spec := CorvusContainerSpec(CorvusRuntimeConfig{
		SetupToken: setupToken, Image: m.cfg.Image,
		HTTPPort: m.cfg.HTTPPort, HTTPSPort: m.cfg.HTTPSPort,
		MQTTTLSPort: m.cfg.MQTTTLSPort, XMPPClientPort: xmppClientPort, TURNClientPort: turnClientPort, TLSProvider: m.cfg.TLSProvider,
		MQTTBridge: bridge, XMPPBridge: xmppBridge,
	})
	if len(spec.SecretBindings) > 0 && m.cfg.Store != nil {
		tenantUID, terr := m.edgeTenantUID(ctx)
		if terr != nil {
			return state, terr
		}
		if tenantUID != "" {
			proj, perr := projection.EnsureIdentity(ctx, projection.Config{
				Store:        m.cfg.Store,
				StateDir:     m.cfg.StateDir,
				PublicURL:    m.cfg.PublicURL,
				TenantUID:    tenantUID,
				ResourceUID:  CorvusResourceUID,
				ResourceName: "MiniCloud Edge Corvus",
				AllowedRefs:  []string{SecretRefCorvusSetupToken},
			})
			if perr != nil {
				return state, fmt.Errorf("edge: identité de projection Corvus: %w", perr)
			}
			spec.SecretProjection = &proj
		}
	}
	fingerprint := runtimeFingerprint(spec, setupToken)
	existing, hasExisting, err := m.loadRuntimeSetting(ctx)
	if err != nil {
		return state, err
	}
	if hasExisting && existing.Fingerprint == fingerprint {
		obs, observeErr := m.cfg.Runtime.Observe(ctx, CorvusResourceUID)
		if observeErr == nil && obs.Running {
			state.Deployed = true
			state.Running = true
			state.Skipped = true
			return state, nil
		}
	}
	obs, err := m.cfg.Runtime.Ensure(ctx, spec)
	if err != nil {
		m.audit(ctx, "edge.runtime.deploy", "Failed", map[string]any{"image": m.cfg.Image, "error": "runtime ensure failed"})
		return state, fmt.Errorf("edge: déploiement runtime Corvus: %w", err)
	}
	state.Deployed = true
	state.Running = obs.Running
	if err := m.saveSetting(ctx, SettingEdgeRuntime, runtimeSetting{
		Fingerprint: fingerprint, ResourceUID: CorvusResourceUID, Image: m.cfg.Image, UpdatedAt: m.now(),
	}); err != nil {
		return state, err
	}
	m.audit(ctx, "edge.runtime.deploy", "Succeeded", map[string]any{"image": m.cfg.Image, "resourceUid": CorvusResourceUID})
	return state, nil
}

func (m *Manager) Bootstrap(ctx context.Context) (BootstrapOutcome, error) {
	outcome := BootstrapOutcome{}
	runtimeState, err := m.EnsureRuntime(ctx)
	if err != nil {
		return outcome, err
	}
	outcome.Runtime = runtimeState
	if _, exists, keyErr := readEdgeSecret(ctx, m.cfg.Secrets, SecretRefCorvusBackupKey); keyErr != nil {
		return outcome, keyErr
	} else if !exists {
		if m.hasBackups() {
			return outcome, errors.New("edge: clé de sauvegarde absente du KeyVault avec archives existantes")
		}
		if _, err := ensureEdgeSecret(ctx, m.cfg.Secrets, SecretRefCorvusBackupKey, 32); err != nil {
			return outcome, err
		}
	}
	results, err := m.chain.Bootstrap(ctx)
	if err != nil {
		m.audit(ctx, "edge.bootstrap", "Failed", map[string]any{"error": "gateway bootstrap failed"})
		return outcome, err
	}
	outcome.Gateways = results
	changed := runtimeState.Deployed && !runtimeState.Skipped
	for _, result := range results {
		if result.Created || result.APITokenStored {
			changed = true
		}
	}
	if changed {
		m.audit(ctx, "edge.bootstrap", "Succeeded", map[string]any{"gateways": len(results)})
	}
	return outcome, nil
}

func (m *Manager) Desired(ctx context.Context) (EdgeDesired, error) {
	upstreamHost := m.ingressHost
	if provider, ok := m.cfg.Runtime.(cloudruntime.HostLoopbackProvider); ok {
		if mapped := strings.TrimSpace(provider.HostLoopbackHost()); mapped != "" {
			upstreamHost = mapped
		}
	}
	streamBridgeHost := ""
	if provider, ok := m.cfg.Runtime.(cloudruntime.PodHostProvider); ok {
		streamBridgeHost = strings.TrimSpace(provider.PodHost(CorvusResourceUID))
	}
	internalCAPEM := m.cfg.InternalCAPEM
	if m.pki != nil {
		if bundle, berr := m.pki.TrustBundlePEM(); berr == nil {
			internalCAPEM = bundle
		}
	}
	return desiredFromStore(ctx, m.cfg.Store, DesiredOptions{
		PublicURL: m.cfg.PublicURL, InternalDomain: m.cfg.InternalDomain,
		InternalUpstreamHost: upstreamHost, InternalUpstreamPort: m.ingressPort,
		TLSProvider: m.cfg.TLSProvider, InternalCAPEM: internalCAPEM,
		StreamBridgeHost: streamBridgeHost, StreamBridgePort: DefaultCorvusMQTTBridgePort,
		ChatC2SForwardPort:      m.cfg.ChatC2SForwardPort,
		ChatBridgePort:          m.cfg.ChatBridgePort,
		ChatTURNForwardPort:     m.cfg.ChatTURNForwardPort,
		PublicIngressHTTPPort:   outputPort(configPort(m.cfg.PublicIngressHTTPListen)),
		PublicIngressHTTPSPort:  m.ingressPort,
		PublicMQTTTLSListenPort: outputPort(configPort(m.cfg.PublicMQTTTLSListen)),
		ACMEEmail:               m.cfg.ACMEEmail, TrustedProxies: m.cfg.TrustedProxies,
		PlatformAdminEmail: m.cfg.AdminEmail,
	}, true)
}

func configPort(listen string) string {
	_, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return ""
	}
	return port
}

func (m *Manager) persistSyncSetting(ctx context.Context, next syncSetting) (bool, error) {
	prev := syncSetting{}
	exists := false
	if raw, err := m.cfg.Store.GetSetting(ctx, SettingEdgeSync); err == nil {
		exists = json.Unmarshal(raw.Value, &prev) == nil
	}
	if exists && prev.Provider == next.Provider && prev.Revision == next.Revision && prev.Routes == next.Routes &&
		prev.Exceptions == next.Exceptions && prev.Rejected == next.Rejected && prev.Status == next.Status &&
		prev.Error == next.Error && prev.DeploymentID == next.DeploymentID {
		return false, nil
	}
	if err := m.saveSetting(ctx, SettingEdgeSync, next); err != nil {
		return false, err
	}
	return true, nil
}

func (m *Manager) Sync(ctx context.Context) (SyncOutcome, error) {
	outcome := SyncOutcome{}
	runtimeState, err := m.EnsureRuntime(ctx)
	if err != nil {
		return outcome, err
	}
	outcome.Runtime = runtimeState
	desired, err := m.Desired(ctx)
	if err != nil {
		now := m.now()
		if changed, perr := m.persistSyncSetting(ctx, syncSetting{Provider: AdapterCorvus, Status: "Failed", Error: sanitizeCorvusMessage(err.Error()), SyncedAt: now}); perr == nil && changed {
			m.audit(ctx, "edge.sync", "Failed", map[string]any{"error": "desired state invalid"})
		}
		m.recordSyncAttempt(ctx, now, false, "")
		return outcome, err
	}
	outcome.Desired = desired
	results, err := m.chain.Sync(ctx, desired)
	if errors.Is(err, ErrNotBootstrapped) {
		if _, berr := m.Bootstrap(ctx); berr != nil {
			now := m.now()
			if changed, perr := m.persistSyncSetting(ctx, syncSetting{Provider: AdapterCorvus, Revision: desired.Revision, Routes: len(desired.Routes), Exceptions: len(desired.Exceptions), Rejected: len(desired.Rejected), Status: "Failed", Error: sanitizeCorvusMessage(berr.Error()), SyncedAt: now}); perr == nil && changed {
				m.audit(ctx, "edge.sync", "Failed", map[string]any{"revision": desired.Revision, "routes": len(desired.Routes), "rejected": len(desired.Rejected)})
			}
			m.recordSyncAttempt(ctx, now, false, "")
			return outcome, berr
		}
		results, err = m.chain.Sync(ctx, desired)
	}
	if err != nil {
		now := m.now()
		if changed, perr := m.persistSyncSetting(ctx, syncSetting{
			Provider: AdapterCorvus, Revision: desired.Revision, Routes: len(desired.Routes),
			Exceptions: len(desired.Exceptions), Rejected: len(desired.Rejected),
			Status: "Failed", Error: sanitizeCorvusMessage(err.Error()), SyncedAt: now,
		}); perr == nil && changed {
			m.audit(ctx, "edge.sync", "Failed", map[string]any{"revision": desired.Revision, "routes": len(desired.Routes), "rejected": len(desired.Rejected)})
		}
		m.recordSyncAttempt(ctx, now, false, "")
		return outcome, err
	}
	if len(results) == 0 {
		m.recordSyncAttempt(ctx, m.now(), false, "")
		return outcome, errors.New("edge: aucun gateway dans la chaîne")
	}
	outcome.Result = results[0]
	now := m.now()
	changed, err := m.persistSyncSetting(ctx, syncSetting{
		Provider: outcome.Result.Provider, Revision: desired.Revision, Routes: len(desired.Routes),
		Exceptions: len(desired.Exceptions), Rejected: len(desired.Rejected),
		Status: "Succeeded", DeploymentID: outcome.Result.DeploymentID, SyncedAt: now,
	})
	if err != nil {
		return outcome, err
	}
	m.recordSyncAttempt(ctx, now, true, desired.Revision)
	if changed {
		m.audit(ctx, "edge.sync", "Succeeded", map[string]any{
			"revision": desired.Revision, "routes": len(desired.Routes), "rejected": len(desired.Rejected), "deploymentId": outcome.Result.DeploymentID,
		})
	}
	return outcome, nil
}
func (m *Manager) runtimeSnapshot(ctx context.Context) RuntimeState {
	state := RuntimeState{Provider: AdapterCorvus, ResourceUID: CorvusResourceUID, Image: m.cfg.Image, CheckedAt: m.now()}
	obs, err := m.cfg.Runtime.Observe(ctx, CorvusResourceUID)
	if err == nil {
		state.Running = obs.Running
		state.Deployed = obs.Running
	}
	return state
}

func edgeUnhealthyReason(status EdgeStatus) string {
	switch {
	case status.Error != "":
		return "health_error"
	case status.SetupRequired:
		return "setup_required"
	case !status.Available:
		return "unavailable"
	case !status.Runtime.Running:
		return "runtime_stopped"
	case strings.EqualFold(strings.TrimSpace(status.SyncStatus), "Failed"):
		return "sync_failed"
	default:
		return ""
	}
}

func (m *Manager) alertWebhookURL(ctx context.Context) (string, bool) {
	raw, err := m.cfg.Store.GetSetting(ctx, "notifications")
	if err != nil {
		return "", false
	}
	var cfg struct {
		URL     string `json:"url"`
		Enabled bool   `json:"enabled"`
	}
	if json.Unmarshal(raw.Value, &cfg) != nil || !cfg.Enabled {
		return "", false
	}
	parsed, err := url.Parse(strings.TrimSpace(cfg.URL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return "", false
	}
	return parsed.String(), true
}

func (m *Manager) sendEdgeAlert(ctx context.Context, target string, payload map[string]any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.cfg.AlertClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook status %d", resp.StatusCode)
	}
	return nil
}

// evaluateAlert sends one webhook alert on unhealthy transition (with a
// cooldown), and one recovery notification when healthy again.
func (m *Manager) evaluateAlert(ctx context.Context, status EdgeStatus) {
	target, ok := m.alertWebhookURL(ctx)
	if !ok {
		return
	}
	state := edgeAlertState{}
	if raw, err := m.cfg.Store.GetSetting(ctx, SettingEdgeAlerts); err == nil {
		_ = json.Unmarshal(raw.Value, &state)
	}
	reason := edgeUnhealthyReason(status)
	now := m.now()
	if reason == "" {
		if !state.Active {
			return
		}
		if state.LastStatus == "recovery_failed" && now.Sub(state.LastAttemptAt) < m.cfg.AlertMinInterval {
			return
		}
		payload := map[string]any{
			"type": "edge.health", "status": "recovered", "provider": status.Provider,
			"version": status.Version, "available": status.Available,
		}
		err := m.sendEdgeAlert(ctx, target, payload)
		state.LastAttemptAt = now
		state.LastSuccess = err == nil
		state.LastError = ""
		if err == nil {
			state.Active = false
			state.LastStatus = "recovered"
			state.LastReason = ""
		} else {
			state.LastStatus = "recovery_failed"
			state.LastError = sanitizeCorvusMessage(err.Error())
		}
		_ = m.saveSetting(ctx, SettingEdgeAlerts, state)
		result := "Succeeded"
		if err != nil {
			result = "Failed"
		}
		m.audit(ctx, "edge.alert", result, map[string]any{"status": "recovered", "reason": "healthy"})
		return
	}
	if state.Active && state.LastReason == reason && now.Sub(state.LastAttemptAt) < m.cfg.AlertMinInterval {
		return
	}
	payload := map[string]any{
		"type": "edge.health", "status": "alert", "provider": status.Provider,
		"version": status.Version, "reason": reason, "available": status.Available,
		"setupRequired": status.SetupRequired, "runtimeRunning": status.Runtime.Running,
		"syncStatus": status.SyncStatus,
	}
	if detail := sanitizeCorvusMessage(status.Error); detail != "" {
		payload["error"] = detail
	}
	if detail := sanitizeCorvusMessage(status.SyncError); detail != "" {
		payload["syncError"] = detail
	}
	err := m.sendEdgeAlert(ctx, target, payload)
	state.Active = true
	state.LastStatus = "alert"
	state.LastReason = reason
	state.LastAttemptAt = now
	state.LastSuccess = err == nil
	state.LastError = ""
	if err != nil {
		state.LastError = sanitizeCorvusMessage(err.Error())
	}
	_ = m.saveSetting(ctx, SettingEdgeAlerts, state)
	result := "Succeeded"
	if err != nil {
		result = "Failed"
	}
	m.audit(ctx, "edge.alert", result, map[string]any{"status": "alert", "reason": reason})
}

func (m *Manager) Health(ctx context.Context) (EdgeHealth, error) {
	status := EdgeStatus{Runtime: m.runtimeSnapshot(ctx)}
	activity, hasActivity := ReadEdgeActivity(ctx, m.cfg.Store)
	if raw, err := m.cfg.Store.GetSetting(ctx, SettingEdgeSync); err == nil {
		var saved syncSetting
		if json.Unmarshal(raw.Value, &saved) == nil {
			status.SyncStatus = saved.Status
			status.SyncError = sanitizeCorvusMessage(saved.Error)
			status.SyncRevision = saved.Revision
			if !saved.SyncedAt.IsZero() {
				at := saved.SyncedAt
				status.SyncAt = &at
			}
		}
	}
	if hasActivity && !activity.SyncSucceededAt.IsZero() {
		if status.SyncAt == nil || activity.SyncSucceededAt.After(*status.SyncAt) {
			at := activity.SyncSucceededAt
			status.SyncAt = &at
		}
	}
	now := m.now()
	results, err := m.chain.Health(ctx)
	if err != nil {
		status.Provider = AdapterCorvus
		status.Available = false
		status.Error = sanitizeCorvusMessage(err.Error())
		status.CheckedAt = now
		changed, _ := m.persistEdgeStatus(ctx, status)
		m.updateActivity(ctx, func(activity *EdgeActivity) { activity.HealthCheckedAt = now })
		m.evaluateAlert(ctx, status)
		if changed {
			m.audit(ctx, "edge.health", "Failed", map[string]any{"error": status.Error})
		}
		return status.EdgeHealth, err
	}
	if len(results) == 0 {
		err := errors.New("edge: aucun gateway dans la chaîne")
		status.Provider = AdapterCorvus
		status.Error = err.Error()
		status.CheckedAt = now
		_, _ = m.persistEdgeStatus(ctx, status)
		m.updateActivity(ctx, func(activity *EdgeActivity) { activity.HealthCheckedAt = now })
		return status.EdgeHealth, err
	}
	status.EdgeHealth = results[0]
	if status.CheckedAt.IsZero() {
		status.CheckedAt = now
	}
	changed, err := m.persistEdgeStatus(ctx, status)
	if err != nil {
		return status.EdgeHealth, err
	}
	m.updateActivity(ctx, func(activity *EdgeActivity) { activity.HealthCheckedAt = now })
	m.evaluateAlert(ctx, status)
	if changed {
		m.audit(ctx, "edge.health", "Succeeded", map[string]any{"available": status.Available, "bans": status.Bans})
	}
	return status.EdgeHealth, nil
}
