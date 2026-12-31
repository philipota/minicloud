package vpnbackend

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	"github.com/philipota/minicloud/internal/providers"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/version"
)

const (
	// PlatformBackendContainerPort is the pod-local plaintext API port. It is
	// published on host loopback only through the pod TLS sidecar.
	PlatformBackendContainerPort = 18090
	// PlatformBackendHostPort is the host loopback port consumed by the
	// MiniCloud VPN adapter.
	PlatformBackendHostPort = 18090
	// PlatformWireGuardPort is the public UDP WireGuard port.
	PlatformWireGuardPort = 51820
	// PlatformSidecarBinaryPath is the shared minicloud-sidecar mount point.
	PlatformSidecarBinaryPath = "/usr/local/bin/minicloud-sidecar"
	// PlatformSecretRef stores the backend bearer token in the platform secret store.
	PlatformSecretRef = "secret://platform/vpn/backend-token"
)

// PlatformEmbeddedEnabled reports whether minicloudd should deploy and own the
// shared VPN backend pod itself instead of using an external backend URL.
func PlatformEmbeddedEnabled() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("MINICLOUD_VPN_EMBEDDED")))
	return raw == "1" || raw == "true" || raw == "yes" || raw == "on"
}

var platformUIDRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// PlatformSecretStore is the subset of the control-plane secret service used
// for the embedded VPN backend bearer token.
type PlatformSecretStore interface {
	Put(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error)
	Reveal(ctx context.Context, tenantUID, ref string) ([]byte, error)
	Rotate(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error)
	Delete(ctx context.Context, tenantUID, ref string) error
}

// PlatformConfig configures the standardized platform VPN pod.
type PlatformConfig struct {
	Runtime     cloudruntime.Runtime
	Secrets     PlatformSecretStore
	StateDir    string
	ResourceUID string
	Image       string
}

// PlatformResult describes the deployed platform VPN pod to the control plane.
type PlatformResult struct {
	ResourceUID string
	PodName     string
	BackendURL  string
	CAFile      string
	BearerToken string `json:"-"`
	Deployed    bool
	Skipped     bool
	Running     bool
}

type platformState struct {
	ResourceUID string `json:"resourceUid"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// PlatformManager ensures the shared VPN backend runs as a standard MiniCloud
// pod with MSI and TLS sidecars and a stable UUID-based name.
type PlatformManager struct {
	cfg PlatformConfig
	mu  sync.Mutex
}

func NewPlatformManager(cfg PlatformConfig) (*PlatformManager, error) {
	if cfg.Runtime == nil {
		return nil, errors.New("vpnbackend: runtime requis")
	}
	if cfg.Secrets == nil {
		return nil, errors.New("vpnbackend: secret store requis")
	}
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("vpnbackend: state dir requis")
	}
	if cfg.ResourceUID != "" && !platformUIDRE.MatchString(strings.ToLower(strings.TrimSpace(cfg.ResourceUID))) {
		return nil, errors.New("vpnbackend: identifiant de ressource VPN invalide")
	}
	if cfg.Image == "" {
		cfg.Image = images.WGEasy15
	}
	return &PlatformManager{cfg: cfg}, nil
}

func (m *PlatformManager) statePath() string {
	return filepath.Join(m.cfg.StateDir, "platform-vpn.json")
}

func (m *PlatformManager) loadState() (platformState, bool, error) {
	raw, err := os.ReadFile(m.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return platformState{}, false, nil
	}
	if err != nil {
		return platformState{}, false, err
	}
	var state platformState
	if err := json.Unmarshal(raw, &state); err != nil {
		return platformState{}, false, errors.New("vpnbackend: état plateforme invalide")
	}
	if state.ResourceUID != "" && !platformUIDRE.MatchString(strings.ToLower(state.ResourceUID)) {
		return platformState{}, false, errors.New("vpnbackend: identifiant de ressource VPN persisté invalide")
	}
	return state, true, nil
}

func (m *PlatformManager) saveState(state platformState) error {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return errors.New("vpnbackend: sérialisation état plateforme impossible")
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(m.cfg.StateDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(m.cfg.StateDir, ".platform-vpn-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(name)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, m.statePath()); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func ensurePlatformSecret(ctx context.Context, secrets PlatformSecretStore, ref string, nBytes int) (string, error) {
	raw, err := secrets.Reveal(ctx, "", ref)
	if err == nil && len(raw) > 0 {
		return string(raw), nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("vpnbackend: génération du jeton backend impossible")
	}
	value := hex.EncodeToString(buf)
	if _, err := secrets.Put(ctx, "", "platform/vpn", ref, []byte(value)); err != nil {
		if errors.Is(err, store.ErrConflict) {
			raw, rerr := secrets.Reveal(ctx, "", ref)
			if rerr != nil {
				return "", rerr
			}
			return string(raw), nil
		}
		return "", err
	}
	return value, nil
}

// PlatformContainerSpec returns the hardened standard pod spec for the shared
// VPN backend. The app container runs the sidecar binary as its entrypoint,
// the dormant MSI sidecar is disabled (no managed identity or file projection),
// the TLS sidecar terminates internal-CA TLS on the loopback API port, and UDP
// WireGuard is published directly.
func PlatformContainerSpec(uid, token string, cfg PlatformConfig) cloudruntime.ServiceSpec {
	image := strings.TrimSpace(cfg.Image)
	if image == "" {
		image = images.WGEasy15
	}
	return cloudruntime.ServiceSpec{
		ResourceUID:        uid,
		Name:               "MiniCloud VPN backend",
		Tenant:             "global",
		ServiceType:        "saas",
		Service:            "vpn",
		Instance:           "backend",
		Image:              image,
		Command:            []string{PlatformSidecarBinaryPath, "vpn-backend"},
		MountSidecarBinary: PlatformSidecarBinaryPath,
		// The embedded VPN pod is env-only (bearer token) and carries neither a
		// managed identity nor file projection, so the pod-local MSI sidecar
		// would be dormant; disable it.
		DisableIdentitySidecar: true,
		Env: map[string]string{
			"VPN_BACKEND_LISTEN":      fmt.Sprintf("127.0.0.1:%d", PlatformBackendContainerPort),
			"VPN_DATA_DIR":            "/data",
			"VPN_WG_INTERFACE":        "wg0",
			"VPN_WG_LISTEN_PORT":      fmt.Sprintf("%d", PlatformWireGuardPort),
			"VPN_WG_ADDRESS":          "10.8.0.1/24",
			"VPN_WG_PRIVATE_KEY_FILE": "/data/wg-private.key",
			"VPN_WG_IPTABLES":         "iptables-nft",
			"VPN_WG_NAT":              "true",
		},
		SecretEnv: map[string]string{"VPN_BACKEND_TOKEN": token},
		Ports: []cloudruntime.Port{
			{
				Name: "wireguard", ContainerPort: PlatformWireGuardPort,
				HostPort: PlatformWireGuardPort, Protocol: "udp", BindAddress: "0.0.0.0", NoTLS: true,
			},
			{
				Name: "api", ContainerPort: PlatformBackendContainerPort,
				HostPort: PlatformBackendHostPort, Protocol: "tcp", BindAddress: "127.0.0.1",
			},
		},
		Volumes:       []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		Capabilities:  []string{"CAP_NET_ADMIN", "CAP_NET_RAW"},
		CPUMillicores: 250,
		MemoryMB:      256,
	}
}

func platformFingerprint(spec cloudruntime.ServiceSpec, token string) string {
	raw, _ := json.Marshal(spec)
	raw = append(raw, []byte("\x00"+token+"\x00runtime-version\x00"+version.Version)...)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Ensure deploys the standard VPN pod when missing or when its desired spec
// changed. An unchanged running pod is left untouched.
func (m *PlatformManager) Ensure(ctx context.Context) (PlatformResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	state, _, err := m.loadState()
	if err != nil {
		return PlatformResult{}, err
	}
	uid := strings.ToLower(strings.TrimSpace(m.cfg.ResourceUID))
	if uid == "" {
		uid = strings.ToLower(strings.TrimSpace(state.ResourceUID))
	}
	if uid == "" {
		generated, err := domain.NewUID()
		if err != nil {
			return PlatformResult{}, errors.New("vpnbackend: génération identifiant ressource impossible")
		}
		uid = strings.ToLower(generated)
	}
	if !platformUIDRE.MatchString(uid) {
		return PlatformResult{}, errors.New("vpnbackend: identifiant de ressource VPN invalide")
	}
	if previous := strings.ToLower(strings.TrimSpace(state.ResourceUID)); previous != "" && previous != uid {
		if err := m.cfg.Runtime.Delete(ctx, previous); err != nil {
			return PlatformResult{}, fmt.Errorf("vpnbackend: suppression ancien pod VPN: %w", err)
		}
		state.Fingerprint = ""
	}
	state.ResourceUID = uid
	if err := m.saveState(state); err != nil {
		return PlatformResult{}, err
	}

	token, err := ensurePlatformSecret(ctx, m.cfg.Secrets, PlatformSecretRef, 32)
	if err != nil {
		return PlatformResult{}, err
	}
	spec := PlatformContainerSpec(uid, token, m.cfg)
	if err := providers.ValidatePlatformSecretEnv("vpn", platformSecretEnv(spec)); err != nil {
		return PlatformResult{}, err
	}
	fingerprint := platformFingerprint(spec, token)
	shortID := strings.ToLower(uid)
	if len(shortID) >= 8 {
		shortID = shortID[:8]
	}
	result := PlatformResult{
		ResourceUID: uid,
		PodName:     "minicloud-saas-global-vpn-backend-" + shortID + "-pod",
		BackendURL:  fmt.Sprintf("https://127.0.0.1:%d", PlatformBackendHostPort),
		CAFile:      filepath.Join(m.cfg.StateDir, "pki", "trust-bundle.pem"),
		BearerToken: token,
	}
	if state.Fingerprint == fingerprint {
		obs, observeErr := m.cfg.Runtime.Observe(ctx, uid)
		if observeErr == nil && obs.Running {
			result.Running = true
			result.Skipped = true
			return result, nil
		}
	}
	obs, err := m.cfg.Runtime.Ensure(ctx, spec)
	if err != nil {
		return PlatformResult{}, fmt.Errorf("vpnbackend: déploiement pod VPN: %w", err)
	}
	state.Fingerprint = fingerprint
	if err := m.saveState(state); err != nil {
		return PlatformResult{}, err
	}
	result.Deployed = true
	result.Running = obs.Running
	return result, nil
}

// PlatformResourceUID returns the persisted UUID, or an empty string when the
// platform manager has not deployed yet.
func (m *PlatformManager) PlatformResourceUID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok, err := m.loadState()
	if err != nil || !ok {
		return ""
	}
	return state.ResourceUID
}

// platformSecretEnv gathers the union of env-only secret names across the main
// container and every sidecar, so the platform allowlist can be enforced
// without holding secret values.
func platformSecretEnv(spec cloudruntime.ServiceSpec) map[string]string {
	env := make(map[string]string)
	for k := range spec.SecretEnv {
		env[k] = ""
	}
	for _, sc := range spec.Sidecars {
		for k := range sc.SecretEnv {
			env[k] = ""
		}
	}
	return env
}
