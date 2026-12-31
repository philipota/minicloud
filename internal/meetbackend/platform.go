package meetbackend

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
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
	// MiniCloud Meet adapter.
	PlatformBackendHostPort = 18091
	// PlatformWebContainerPort is the Jitsi web nginx port inside the pod.
	PlatformWebContainerPort = 8000
	// PlatformWebHostPort is the host loopback port routed by the MiniCloud
	// ingress to the Jitsi web container.
	PlatformWebHostPort = 18084
	// PlatformJVBPort is the public UDP port of the Jitsi Videobridge.
	PlatformJVBPort = 10000
	// PlatformSidecarBinaryPath is the shared minicloud-sidecar mount point.
	PlatformSidecarBinaryPath = "/usr/local/bin/minicloud-sidecar"
	// Secret references stored in the platform secret store.
	PlatformSecretRef         = "secret://platform/meet/backend-token"
	PlatformJWTSecretRef      = "secret://platform/meet/jwt-secret"
	PlatformInternalTokenRef  = "secret://platform/meet/internal-token"
	PlatformJicofoPasswordRef = "secret://platform/meet/jicofo-password"
	PlatformJVBPasswordRef    = "secret://platform/meet/jvb-password"

	platformProsodyPluginPath = "/prosody-plugins-custom/mod_minicloud_rooms.lua"
	platformDefaultPublicURL  = "https://meet.minicloud"
)

//go:embed prosody/mod_minicloud_rooms.lua
var prosodyRoomPolicyPlugin string

// PlatformEmbeddedEnabled reports whether minicloudd should deploy and own the
// shared Meet (Jitsi) pod itself instead of using an external backend URL.
func PlatformEmbeddedEnabled() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("MINICLOUD_MEET_EMBEDDED")))
	return raw == "1" || raw == "true" || raw == "yes" || raw == "on"
}

// PlatformWebTarget returns the pod loopback URL the MiniCloud ingress routes
// the public meet.<platform-host> traffic to.
func PlatformWebTarget() string {
	return fmt.Sprintf("http://127.0.0.1:%d", PlatformWebHostPort)
}

var platformUIDRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// PlatformSecretStore is the subset of the control-plane secret service used
// for the embedded Meet backend secrets.
type PlatformSecretStore interface {
	Put(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error)
	Reveal(ctx context.Context, tenantUID, ref string) ([]byte, error)
	Rotate(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error)
	Delete(ctx context.Context, tenantUID, ref string) error
}

// PlatformConfig configures the standardized platform Meet pod.
type PlatformConfig struct {
	Runtime         cloudruntime.Runtime
	Secrets         PlatformSecretStore
	StateDir        string
	ResourceUID     string
	PublicURL       string
	Domain          string
	TokenAuthURL    string
	JVBAdvertiseIPs string

	WebImage     string
	ProsodyImage string
	JicofoImage  string
	JVBImage     string
}

// PlatformSecrets groups the credentials generated and persisted in KeyVault.
type PlatformSecrets struct {
	JWTSecret      string
	BackendToken   string
	InternalToken  string
	JicofoPassword string
	JVBPassword    string
}

// PlatformResult describes the deployed platform Meet pod to the control plane.
type PlatformResult struct {
	ResourceUID   string
	PodName       string
	BackendURL    string
	WebURL        string
	PublicURL     string
	CAFile        string
	JWTSecret     string `json:"-"`
	BearerToken   string `json:"-"`
	InternalToken string `json:"-"`
	Deployed      bool
	Skipped       bool
	Running       bool
}

type platformState struct {
	ResourceUID string `json:"resourceUid"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// PlatformManager ensures the shared Jitsi Meet stack runs as a standard
// MiniCloud pod with MSI and TLS sidecars and a stable UUID-based name.
type PlatformManager struct {
	cfg PlatformConfig
	mu  sync.Mutex
}

func NewPlatformManager(cfg PlatformConfig) (*PlatformManager, error) {
	if cfg.Runtime == nil {
		return nil, errors.New("meetbackend: runtime requis")
	}
	if cfg.Secrets == nil {
		return nil, errors.New("meetbackend: secret store requis")
	}
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("meetbackend: state dir requis")
	}
	if cfg.ResourceUID != "" && !platformUIDRE.MatchString(strings.ToLower(strings.TrimSpace(cfg.ResourceUID))) {
		return nil, errors.New("meetbackend: identifiant de ressource Meet invalide")
	}
	if strings.TrimSpace(cfg.PublicURL) == "" {
		if domainName := strings.TrimSpace(cfg.Domain); domainName != "" {
			cfg.PublicURL = "https://" + strings.TrimPrefix(strings.TrimPrefix(domainName, "https://"), "http://")
		} else {
			cfg.PublicURL = platformDefaultPublicURL
		}
	}
	parsed, err := url.Parse(strings.TrimSpace(cfg.PublicURL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("meetbackend: URL publique Meet invalide")
	}
	cfg.PublicURL = strings.TrimRight(parsed.String(), "/")
	if strings.TrimSpace(cfg.Domain) == "" {
		cfg.Domain = strings.ToLower(parsed.Hostname())
	}
	if strings.TrimSpace(cfg.WebImage) == "" {
		cfg.WebImage = images.JitsiWeb
	}
	if strings.TrimSpace(cfg.ProsodyImage) == "" {
		cfg.ProsodyImage = images.JitsiProsody
	}
	if strings.TrimSpace(cfg.JicofoImage) == "" {
		cfg.JicofoImage = images.JitsiJicofo
	}
	if strings.TrimSpace(cfg.JVBImage) == "" {
		cfg.JVBImage = images.JitsiJVB
	}
	return &PlatformManager{cfg: cfg}, nil
}

func (m *PlatformManager) statePath() string {
	return filepath.Join(m.cfg.StateDir, "platform-meet.json")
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
		return platformState{}, false, errors.New("meetbackend: état plateforme invalide")
	}
	if state.ResourceUID != "" && !platformUIDRE.MatchString(strings.ToLower(state.ResourceUID)) {
		return platformState{}, false, errors.New("meetbackend: identifiant de ressource Meet persisté invalide")
	}
	return state, true, nil
}

func (m *PlatformManager) saveState(state platformState) error {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return errors.New("meetbackend: sérialisation état plateforme impossible")
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(m.cfg.StateDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(m.cfg.StateDir, ".platform-meet-*")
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

func ensurePlatformSecret(ctx context.Context, secrets PlatformSecretStore, scopeUID, ref string, nBytes int) (string, error) {
	raw, err := secrets.Reveal(ctx, "", ref)
	if err == nil && len(raw) > 0 {
		return string(raw), nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	buf := make([]byte, nBytes)
	if _, err := randRead(buf); err != nil {
		return "", errors.New("meetbackend: génération d'un secret plateforme impossible")
	}
	value := hex.EncodeToString(buf)
	if _, err := secrets.Put(ctx, "", scopeUID, ref, []byte(value)); err != nil {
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

func sortedMapPairs(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	// Keep deterministic order without importing sort elsewhere.
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	out := make([]string, 0, len(keys)*2)
	for _, key := range keys {
		out = append(out, key, values[key])
	}
	return out
}

// PlatformContainerSpec returns the hardened multi-sidecar pod spec for the
// shared Jitsi Meet stack. The app container runs the Go backend via the
// minicloud-sidecar binary, Jitsi web/Prosody/Jicofo/JVB run as workload
// sidecars, UDP 10000 is published directly, and the HTTP web port and API
// port stay bound to host loopback only.
func PlatformContainerSpec(uid string, creds PlatformSecrets, cfg PlatformConfig) cloudruntime.ServiceSpec {
	publicURL := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	if publicURL == "" {
		publicURL = platformDefaultPublicURL
	}
	domainName := strings.TrimSpace(cfg.Domain)
	if domainName == "" {
		if parsed, err := url.Parse(publicURL); err == nil {
			domainName = strings.ToLower(parsed.Hostname())
		}
	}
	webImage := firstNonEmpty(strings.TrimSpace(cfg.WebImage), images.JitsiWeb)
	prosodyImage := firstNonEmpty(strings.TrimSpace(cfg.ProsodyImage), images.JitsiProsody)
	jicofoImage := firstNonEmpty(strings.TrimSpace(cfg.JicofoImage), images.JitsiJicofo)
	jvbImage := firstNonEmpty(strings.TrimSpace(cfg.JVBImage), images.JitsiJVB)

	xmppEnv := map[string]string{
		"PUBLIC_URL":                     publicURL,
		"TZ":                             "UTC",
		"XMPP_DOMAIN":                    "meet.jitsi",
		"XMPP_AUTH_DOMAIN":               "auth.meet.jitsi",
		"XMPP_MUC_DOMAIN":                "muc.meet.jitsi",
		"XMPP_INTERNAL_MUC_DOMAIN":       "internal-muc.meet.jitsi",
		"XMPP_HIDDEN_DOMAIN":             "hidden.meet.jitsi",
		"XMPP_GUEST_DOMAIN":              "guest.meet.jitsi",
		"XMPP_PORT":                      "5222",
		"XMPP_SERVER":                    "127.0.0.1",
		"ENABLE_AUTH":                    "1",
		"AUTH_TYPE":                      "jwt",
		"ENABLE_GUESTS":                  "0",
		"ENABLE_SUBDOMAINS":              "0",
		"ENABLE_XMPP_WEBSOCKET":          "1",
		"JWT_APP_ID":                     "jitsi",
		"JWT_ACCEPTED_ISSUERS":           "minicloud",
		"JWT_ACCEPTED_AUDIENCES":         "jitsi",
		"JWT_ALLOW_EMPTY":                "false",
		"JWT_ENABLE_DOMAIN_VERIFICATION": "false",
		"JWT_SIGN_TYPE":                  "HS256",
		"HOME":                           "/config",
	}
	prosodyEnv := copyStringMap(xmppEnv)
	prosodyEnv["PROSODY_AUTH_TYPE"] = "jwt"
	prosodyEnv["PROSODY_RESERVATION_ENABLED"] = "true"
	prosodyEnv["PROSODY_RESERVATION_REST_BASE_URL"] = fmt.Sprintf("http://127.0.0.1:%d/internal/jitsi", PlatformBackendContainerPort)
	prosodyEnv["MINICLOUD_MEET_INTERNAL_URL"] = fmt.Sprintf("http://127.0.0.1:%d/internal/jitsi", PlatformBackendContainerPort)
	prosodyEnv["PROSODY_HTTP_PORT"] = "5280"
	prosodyEnv["MAX_PARTICIPANTS"] = "1000"
	prosodyEnv["ENABLE_LOBBY"] = "1"
	prosodyEnv["ENABLE_BREAKOUT_ROOMS"] = "0"
	prosodyEnv["ENABLE_RECORDING"] = "0"
	prosodyEnv["ENABLE_TRANSCRIPTIONS"] = "0"
	prosodyEnv["ENABLE_IPV6"] = "0"
	prosodyEnv["XMPP_MODULES"] = "minicloud_rooms,persistent_lobby,reservations"
	// There is no anonymous guest domain: every participant, including an
	// invited guest, must present a room-scoped JWT minted by /auth/meet.
	// Guests receive a non-moderator JWT only for an existing active room and
	// are held in lobby by room policy; they can never self-promote.
	prosodyEnv["XMPP_MUC_CONFIGURATION"] = "token_verification_require_token_for_moderation = true"
	prosodySecretEnv := map[string]string{
		"JWT_APP_SECRET":                creds.JWTSecret,
		"JICOFO_AUTH_PASSWORD":          creds.JicofoPassword,
		"JVB_AUTH_PASSWORD":             creds.JVBPassword,
		"MINICLOUD_MEET_INTERNAL_TOKEN": creds.InternalToken,
		"XMPP_CONFIGURATION": fmt.Sprintf(
			"reservations_api_prefix = \"http://127.0.0.1:%d/internal/jitsi\",reservations_enable_max_occupants = true,reservations_enable_lobby_support = true,reservations_enable_password_support = true,reservations_api_headers = { [\"Authorization\"] = \"Bearer %s\" },reservations_api_timeout = 5,reservations_api_retry_count = 1,reservations_api_retry_delay = 1",
			PlatformBackendContainerPort, creds.InternalToken),
	}
	webEnv := copyStringMap(xmppEnv)
	webEnv["DISABLE_HTTPS"] = "1"
	webEnv["ENABLE_HTTP_REDIRECT"] = "0"
	webEnv["XMPP_BOSH_URL_BASE"] = "http://127.0.0.1:5280"
	webEnv["ENABLE_THIRD_PARTY_REQUESTS"] = "0"
	webEnv["ENABLE_P2P"] = "0"
	webEnv["ENABLE_LOBBY"] = "1"
	// No public meeting-creation UI: rooms are created only through the
	// authenticated portal API. Skipping prejoin makes the tokenAuthUrl gate
	// run immediately on room load, so an unknown room is rejected before any
	// prejoin/meeting screen is shown.
	webEnv["ENABLE_WELCOME_PAGE"] = "0"
	webEnv["ENABLE_PREJOIN_PAGE"] = "0"
	if tokenAuthURL := strings.TrimSpace(cfg.TokenAuthURL); tokenAuthURL != "" {
		webEnv["TOKEN_AUTH_URL"] = tokenAuthURL
	}
	delete(webEnv, "JWT_SIGN_TYPE")
	jicofoEnv := copyStringMap(xmppEnv)
	jicofoEnv["PROSODY_AUTH_TYPE"] = "jwt"
	jicofoEnv["JICOFO_ENABLE_AUTH"] = "1"
	jicofoEnv["ENABLE_AUTO_OWNER"] = "0"
	jicofoEnv["ENABLE_MODERATOR_CHECKS"] = "1"
	jicofoEnv["JICOFO_ENABLE_HEALTH_CHECKS"] = "1"
	jicofoEnv["JICOFO_ENABLE_BRIDGE_HEALTH_CHECKS"] = "1"
	jicofoEnv["JVB_BREWERY_MUC"] = "jvbbrewery"
	jicofoEnv["ENABLE_JVB_XMPP_SERVER"] = "0"
	jicofoEnv["JVB_XMPP_SERVER"] = "127.0.0.1"
	jicofoEnv["JVB_XMPP_PORT"] = "5222"
	delete(jicofoEnv, "JWT_APP_ID")
	delete(jicofoEnv, "JWT_ACCEPTED_ISSUERS")
	delete(jicofoEnv, "JWT_ACCEPTED_AUDIENCES")
	delete(jicofoEnv, "JWT_ALLOW_EMPTY")
	delete(jicofoEnv, "JWT_ENABLE_DOMAIN_VERIFICATION")
	delete(jicofoEnv, "JWT_SIGN_TYPE")
	jvbEnv := copyStringMap(xmppEnv)
	jvbEnv["JVB_AUTH_USER"] = "jvb"
	jvbEnv["JVB_BREWERY_MUC"] = "jvbbrewery"
	jvbEnv["JVB_PORT"] = fmt.Sprintf("%d", PlatformJVBPort)
	jvbEnv["JVB_MUC_NICKNAME"] = "minicloud-jvb"
	jvbEnv["JVB_ADVERTISE_PRIVATE_CANDIDATES"] = "false"
	jvbEnv["DISABLE_AWS_HARVESTER"] = "1"
	jvbEnv["ENABLE_JVB_XMPP_SERVER"] = "0"
	jvbEnv["JVB_XMPP_SERVER"] = "127.0.0.1"
	jvbEnv["JVB_XMPP_PORT"] = "5222"
	delete(jvbEnv, "JWT_APP_ID")
	delete(jvbEnv, "JWT_ACCEPTED_ISSUERS")
	delete(jvbEnv, "JWT_ACCEPTED_AUDIENCES")
	delete(jvbEnv, "JWT_ALLOW_EMPTY")
	delete(jvbEnv, "JWT_ENABLE_DOMAIN_VERIFICATION")
	delete(jvbEnv, "JWT_SIGN_TYPE")
	if advertise := strings.TrimSpace(cfg.JVBAdvertiseIPs); advertise != "" {
		jvbEnv["JVB_ADVERTISE_IPS"] = advertise
		jvbEnv["JVB_DISABLE_STUN"] = "1"
	} else {
		jvbEnv["JVB_DISABLE_STUN"] = "0"
	}

	appEnv := map[string]string{
		"MEET_BACKEND_LISTEN": fmt.Sprintf("127.0.0.1:%d", PlatformBackendContainerPort),
		"MEET_DATA_DIR":       "/data",
		"MEET_PUBLIC_URL":     publicURL,
		"MEET_DOMAIN":         domainName,
	}
	jitsiTmpfs := []string{"/run:size=64M,mode=1777,exec", "/tmp:size=16M,mode=1777,noexec"}
	// Official Jitsi images run s6-overlay as root and drop privileges inside
	// the container. Keep that behavior confined to the Meet sidecars inside
	// the rootless pod user namespace.
	jitsiCaps := []string{
		"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER", "CAP_KILL",
		"CAP_SETGID", "CAP_SETUID", "CAP_NET_BIND_SERVICE",
	}

	return cloudruntime.ServiceSpec{
		ResourceUID:        uid,
		Name:               "MiniCloud Meet backend",
		Tenant:             "global",
		ServiceType:        "saas",
		Service:            "meet",
		Instance:           "backend",
		Image:              webImage,
		Command:            []string{PlatformSidecarBinaryPath, "meet-backend"},
		MountSidecarBinary: PlatformSidecarBinaryPath,
		// The embedded Meet pod is env-only (bearer token / Jitsi secrets) and
		// carries neither a managed identity nor file projection, so the
		// pod-local MSI sidecar would be dormant; disable it.
		DisableIdentitySidecar: true,
		Env:                    appEnv,
		SecretEnv: map[string]string{
			"MEET_BACKEND_TOKEN":  creds.BackendToken,
			"MEET_INTERNAL_TOKEN": creds.InternalToken,
		},
		Ports: []cloudruntime.Port{
			{Name: "api", ContainerPort: PlatformBackendContainerPort, HostPort: PlatformBackendHostPort, Protocol: "tcp", BindAddress: "127.0.0.1"},
			{Name: "web", ContainerPort: PlatformWebContainerPort, HostPort: PlatformWebHostPort, Protocol: "tcp", BindAddress: "127.0.0.1", NoTLS: true},
			{Name: "jvb", ContainerPort: PlatformJVBPort, HostPort: PlatformJVBPort, Protocol: "udp", BindAddress: "0.0.0.0", NoTLS: true},
		},
		Volumes:       []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		CPUMillicores: 250,
		MemoryMB:      128,
		Sidecars: []cloudruntime.Sidecar{
			{
				Name:         "prosody",
				Image:        prosodyImage,
				Capabilities: append([]string(nil), jitsiCaps...),
				Env:          prosodyEnv,
				SecretEnv:    prosodySecretEnv,
				Files: []cloudruntime.FileMount{{
					Path: platformProsodyPluginPath, Content: prosodyRoomPolicyPlugin, Mode: 0o644,
				}},
				Tmpfs:         jitsiTmpfs,
				Volumes:       []cloudruntime.Volume{{Name: "prosody-config", ContainerPath: "/config"}, {Name: "prosody-data", ContainerPath: "/var/lib/prosody"}},
				CPUMillicores: 250,
				MemoryMB:      512,
			},
			{
				Name:          "jicofo",
				Image:         jicofoImage,
				User:          "0:0",
				Capabilities:  append([]string(nil), jitsiCaps...),
				Env:           jicofoEnv,
				SecretEnv:     map[string]string{"JICOFO_AUTH_PASSWORD": creds.JicofoPassword},
				Tmpfs:         jitsiTmpfs,
				Volumes:       []cloudruntime.Volume{{Name: "jicofo-config", ContainerPath: "/config"}},
				CPUMillicores: 250,
				MemoryMB:      512,
			},
			{
				Name:          "jvb",
				Image:         jvbImage,
				User:          "0:0",
				Capabilities:  append([]string(nil), jitsiCaps...),
				Env:           jvbEnv,
				SecretEnv:     map[string]string{"JVB_AUTH_PASSWORD": creds.JVBPassword},
				Tmpfs:         jitsiTmpfs,
				Volumes:       []cloudruntime.Volume{{Name: "jvb-config", ContainerPath: "/config"}},
				CPUMillicores: 500,
				MemoryMB:      1024,
			},
			{
				Name:          "web",
				Image:         webImage,
				User:          "0:0",
				Capabilities:  append([]string(nil), jitsiCaps...),
				Env:           webEnv,
				Tmpfs:         jitsiTmpfs,
				Volumes:       []cloudruntime.Volume{{Name: "web-config", ContainerPath: "/config"}},
				CPUMillicores: 250,
				MemoryMB:      256,
			},
		},
	}
}

func firstNonEmpty(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func copyStringMap(src map[string]string) map[string]string {
	out := make(map[string]string, len(src))
	for key, value := range src {
		out[key] = value
	}
	return out
}

func platformFingerprint(spec cloudruntime.ServiceSpec, creds PlatformSecrets) string {
	h := sha256.New()
	_, _ = h.Write([]byte("\x00runtime-version\x00" + version.Version))
	raw, _ := json.Marshal(spec)
	_, _ = h.Write(raw)
	writeFiles := func(files []cloudruntime.FileMount) {
		for _, file := range files {
			_, _ = h.Write([]byte("\x00file:" + file.Path + "\x00" + file.Content))
		}
	}
	writeFiles(spec.Files)
	for _, sidecar := range spec.Sidecars {
		_, _ = h.Write([]byte("\x00sidecar:" + sidecar.Name))
		writeFiles(sidecar.Files)
		for _, pair := range sortedMapPairs(sidecar.Env) {
			_, _ = h.Write([]byte("\x00env:" + pair))
		}
		for _, pair := range sortedMapPairs(sidecar.SecretEnv) {
			_, _ = h.Write([]byte("\x00sec:" + pair))
		}
	}
	for _, pair := range sortedMapPairs(spec.Env) {
		_, _ = h.Write([]byte("\x00env:" + pair))
	}
	for _, pair := range sortedMapPairs(spec.SecretEnv) {
		_, _ = h.Write([]byte("\x00sec:" + pair))
	}
	for _, value := range []string{creds.JWTSecret, creds.BackendToken, creds.InternalToken, creds.JicofoPassword, creds.JVBPassword} {
		_, _ = h.Write([]byte("\x00cred:" + value))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Ensure deploys the standard Meet pod when missing or when its desired spec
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
			return PlatformResult{}, errors.New("meetbackend: génération identifiant ressource impossible")
		}
		uid = strings.ToLower(generated)
	}
	if !platformUIDRE.MatchString(uid) {
		return PlatformResult{}, errors.New("meetbackend: identifiant de ressource Meet invalide")
	}
	if previous := strings.ToLower(strings.TrimSpace(state.ResourceUID)); previous != "" && previous != uid {
		if err := m.cfg.Runtime.Delete(ctx, previous); err != nil {
			return PlatformResult{}, fmt.Errorf("meetbackend: suppression ancien pod Meet: %w", err)
		}
		state.Fingerprint = ""
	}
	state.ResourceUID = uid
	if err := m.saveState(state); err != nil {
		return PlatformResult{}, err
	}

	creds := PlatformSecrets{}
	for _, item := range []struct {
		ref   string
		dest  *string
		bytes int
	}{
		{PlatformJWTSecretRef, &creds.JWTSecret, 32},
		{PlatformSecretRef, &creds.BackendToken, 32},
		{PlatformInternalTokenRef, &creds.InternalToken, 32},
		{PlatformJicofoPasswordRef, &creds.JicofoPassword, 32},
		{PlatformJVBPasswordRef, &creds.JVBPassword, 32},
	} {
		value, err := ensurePlatformSecret(ctx, m.cfg.Secrets, "platform/meet", item.ref, item.bytes)
		if err != nil {
			return PlatformResult{}, err
		}
		*item.dest = value
	}
	spec := PlatformContainerSpec(uid, creds, m.cfg)
	if err := providers.ValidatePlatformSecretEnv("meet", platformSecretEnv(spec)); err != nil {
		return PlatformResult{}, err
	}
	fingerprint := platformFingerprint(spec, creds)
	shortID := uid
	if len(shortID) >= 8 {
		shortID = shortID[:8]
	}
	result := PlatformResult{
		ResourceUID:   uid,
		PodName:       "minicloud-saas-global-meet-backend-" + shortID + "-pod",
		BackendURL:    fmt.Sprintf("https://127.0.0.1:%d", PlatformBackendHostPort),
		WebURL:        PlatformWebTarget(),
		PublicURL:     m.cfg.PublicURL,
		CAFile:        filepath.Join(m.cfg.StateDir, "pki", "trust-bundle.pem"),
		JWTSecret:     creds.JWTSecret,
		BearerToken:   creds.BackendToken,
		InternalToken: creds.InternalToken,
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
		return PlatformResult{}, fmt.Errorf("meetbackend: déploiement pod Meet: %w", err)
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
