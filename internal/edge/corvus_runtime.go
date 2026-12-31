package edge

import (
	"strings"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

const (
	// DefaultCorvusImage is pinned to the 1.12.2 release tag and its
	// multiplatform OCI index digest (published 2026-12-23).
	DefaultCorvusImageRepository = "ghcr.io/corvus-gateway/gateway"
	DefaultCorvusImageTag        = "1.12.2"
	DefaultCorvusImageDigest     = "sha256:84d97daad8759dbeca34e343d501f727b20b6ed4c04cbe830720389c8a347550"
	DefaultCorvusImage           = DefaultCorvusImageRepository + ":" + DefaultCorvusImageTag + "@" + DefaultCorvusImageDigest
	CorvusResourceUID            = "platform-edge-corvus"
	CorvusAdminListen            = "127.0.0.1:9443"
	CorvusHealthListen           = "127.0.0.1:9200"
	CorvusAdminContainerListen   = "0.0.0.0:9443"
	CorvusHealthContainerListen  = "0.0.0.0:9200"
	DefaultCorvusHTTPPort        = 8080
	DefaultCorvusHTTPSPort       = 8443
	// DefaultCorvusMQTTTLSContainerPort is the Corvus stream listener port in
	// its pod; in Corvus termination mode it is published on
	// DefaultCorvusMQTTTLSHostPort.
	DefaultCorvusMQTTTLSContainerPort = 8883
	DefaultCorvusMQTTTLSHostPort      = 8883
	// DefaultCorvusXMPPTLSContainerPort is the Corvus stream listener port
	// used to terminate public direct-TLS XMPP (XEP-0368) for MiniCloud Chat.
	DefaultCorvusXMPPTLSContainerPort = 5223
	DefaultCorvusXMPPTLSHostPort      = 5223
	// DefaultCorvusTURNSTLSContainerPort is the Corvus stream listener port
	// used to terminate public TURN-over-TLS for Snikket audio/video calls.
	DefaultCorvusTURNSTLSContainerPort = 5349
	DefaultCorvusTURNSTLSHostPort      = 5349
	// DefaultCorvusMQTTBridgePort is the pod-local plaintext listener used by
	// the L4 bridge that re-originates internal-CA TLS towards the messaging
	// broker sidecar in Corvus termination mode.
	DefaultCorvusMQTTBridgePort = 18884
	// DefaultCorvusXMPPBridgePort is the pod-local plaintext listener used by
	// the L4 bridge that re-originates internal-CA TLS towards the native
	// Snikket/Prosody direct-TLS 5223 listener in Corvus termination mode.
	DefaultCorvusXMPPBridgePort = 18885
	// In MiniCloud termination mode Corvus runs fixed raw TCP passthrough
	// streams on these container ports (its default nginx HTTP listeners stay
	// on 80/443 and are not published).
	DefaultCorvusPassthroughHTTPPort  = 8080
	DefaultCorvusPassthroughHTTPSPort = 8443
)

func DefaultCorvusImagePinned(image string) bool {
	image = strings.TrimSpace(image)
	if image == "" || strings.HasPrefix(image, "-") {
		return false
	}
	at := strings.LastIndex(image, "@")
	if at <= 0 || strings.Contains(image[:at], "@") {
		return false
	}
	digest := strings.TrimSpace(image[at+1:])
	if len(digest) != len("sha256:")+64 || !strings.HasPrefix(digest, "sha256:") {
		return false
	}
	for _, r := range digest[len("sha256:"):] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

type CorvusMQTTBridgeConfig struct {
	TargetHost string
	TargetPort int
	ServerName string
}

type CorvusRuntimeConfig struct {
	SetupToken     string
	Image          string
	CPUMillicores  int
	MemoryMB       int
	HTTPPort       int
	HTTPSPort      int
	MQTTTLSPort    int
	XMPPClientPort int
	TURNClientPort int
	TLSProvider    string
	MQTTBridge     *CorvusMQTTBridgeConfig
	XMPPBridge     *CorvusMQTTBridgeConfig
}

// CorvusContainerSpec returns the hardened rootless platform workload
// definition for the public Corvus gateway. Corvus keeps its native 80/443
// listeners inside an isolated pasta pod network; Podman publishes them on
// unprivileged host ports (8080/8443 by default) so no host 80/443 is needed.
// CAP_NET_BIND_SERVICE stays namespaced to the rootless pod user namespace so
// nginx can bind its internal pod-local 80/443 listeners. Admin and health
// listen on the pod interface
// and are published only on host loopback. HostLoopback maps the dedicated
// pasta address to the host loopback so Corvus reaches the MiniCloud internal
// ingress without exposing it. User and VolumeOwner stay empty so the
// configured application account (app, 1001 by default) owns the process and
// /data through rootless keep-id.
func CorvusContainerSpec(cfg CorvusRuntimeConfig) cloudruntime.ServiceSpec {
	image := strings.TrimSpace(cfg.Image)
	if image == "" {
		image = DefaultCorvusImage
	}
	cpu := cfg.CPUMillicores
	if cpu <= 0 {
		cpu = 500
	}
	mem := cfg.MemoryMB
	if mem <= 0 {
		mem = 512
	}
	httpPort := cfg.HTTPPort
	if httpPort <= 0 {
		httpPort = DefaultCorvusHTTPPort
	}
	httpsPort := cfg.HTTPSPort
	if httpsPort <= 0 {
		httpsPort = DefaultCorvusHTTPSPort
	}
	mqttHostPort := cfg.MQTTTLSPort
	if mqttHostPort <= 0 {
		mqttHostPort = DefaultCorvusMQTTTLSHostPort
	}
	tlsProvider, err := NormalizeTLSTermination(cfg.TLSProvider)
	if err != nil || tlsProvider == "" {
		tlsProvider = TLSTerminationCorvus
	}
	ports := []cloudruntime.Port{
		{Name: "mqtt-tls", ContainerPort: DefaultCorvusMQTTTLSContainerPort, HostPort: mqttHostPort, Protocol: "tcp", BindAddress: "0.0.0.0"},
		{Name: "admin", ContainerPort: 9443, HostPort: 9443, Protocol: "tcp", BindAddress: "127.0.0.1"},
		{Name: "health", ContainerPort: 9200, HostPort: 9200, Protocol: "tcp", BindAddress: "127.0.0.1"},
	}
	if tlsProvider == TLSTerminationMinicloud {
		ports = append(ports,
			cloudruntime.Port{Name: "http", ContainerPort: DefaultCorvusPassthroughHTTPPort, HostPort: httpPort, Protocol: "tcp", BindAddress: "0.0.0.0"},
			cloudruntime.Port{Name: "https", ContainerPort: DefaultCorvusPassthroughHTTPSPort, HostPort: httpsPort, Protocol: "tcp", BindAddress: "0.0.0.0"},
		)
	} else {
		ports = append(ports,
			cloudruntime.Port{Name: "http", ContainerPort: 80, HostPort: httpPort, Protocol: "tcp", BindAddress: "0.0.0.0"},
			cloudruntime.Port{Name: "https", ContainerPort: 443, HostPort: httpsPort, Protocol: "tcp", BindAddress: "0.0.0.0"},
			cloudruntime.Port{Name: "https-udp", ContainerPort: 443, HostPort: httpsPort, Protocol: "udp", BindAddress: "0.0.0.0"},
		)
	}
	if cfg.XMPPClientPort > 0 {
		ports = append(ports, cloudruntime.Port{
			Name: "xmpp-client", ContainerPort: DefaultCorvusXMPPTLSContainerPort,
			HostPort: cfg.XMPPClientPort, Protocol: "tcp", BindAddress: "0.0.0.0",
		})
	}
	if cfg.TURNClientPort > 0 {
		ports = append(ports, cloudruntime.Port{
			Name: "turns-client", ContainerPort: DefaultCorvusTURNSTLSContainerPort,
			HostPort: cfg.TURNClientPort, Protocol: "tcp", BindAddress: "0.0.0.0",
		})
	}
	spec := cloudruntime.ServiceSpec{
		ResourceUID:            CorvusResourceUID,
		Name:                   "MiniCloud Edge Corvus",
		Tenant:                 "global",
		ServiceType:            "platform",
		Service:                "edge",
		Instance:               "corvus",
		Image:                  image,
		NativeTLS:              true,
		HostLoopback:           true,
		Capabilities:           []string{"CAP_NET_BIND_SERVICE"},
		ReadOnlyRootFS:         true,
		NoNewPrivileges:        true,
		DisableIdentitySidecar: true,
		Tmpfs:                  []string{"/tmp:size=256m,mode=1777,noexec,nosuid,nodev"},
		CPUMillicores:          cpu,
		MemoryMB:               mem,
		Ports:                  ports,
		Volumes:                []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		SecretBindings: []cloudruntime.SecretBinding{{
			Name: "corvus-setup-token", Ref: SecretRefCorvusSetupToken, Mode: 0o600, Path: "corvus_setup_token", ReloadMode: "container-restart",
		}},
		Env: map[string]string{
			"CORVUS_SETUP_TOKEN_FILE": cloudruntime.SecretProjectionMount + "/corvus_setup_token",
			"CORVUS_ADMIN_LISTEN":     CorvusAdminContainerListen,
			"CORVUS_HEALTH_LISTEN":    CorvusHealthContainerListen,
			"CORVUS_ADMIN_HOSTS":      "localhost,127.0.0.1",
			"CORVUS_UPDATE_CHECK":     "false",
		},
	}
	if tlsProvider == TLSTerminationCorvus && cfg.MQTTBridge != nil {
		bridge := cfg.MQTTBridge
		spec.TCPTLSBridges = append(spec.TCPTLSBridges, cloudruntime.TCPTLSBridge{
			Name:       "mqtt",
			ListenPort: DefaultCorvusMQTTBridgePort,
			TargetHost: bridge.TargetHost,
			TargetPort: bridge.TargetPort,
			ServerName: bridge.ServerName,
		})
	}
	if tlsProvider == TLSTerminationCorvus && cfg.XMPPBridge != nil {
		bridge := cfg.XMPPBridge
		spec.TCPTLSBridges = append(spec.TCPTLSBridges, cloudruntime.TCPTLSBridge{
			Name:       "xmpp",
			ListenPort: DefaultCorvusXMPPBridgePort,
			TargetHost: bridge.TargetHost,
			TargetPort: bridge.TargetPort,
			ServerName: bridge.ServerName,
		})
	}
	return spec
}
