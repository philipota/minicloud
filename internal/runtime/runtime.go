package runtime

import "context"

type Port struct {
	Name          string `json:"name"`
	ContainerPort int    `json:"containerPort"`
	HostPort      int    `json:"hostPort,omitempty"`
	// ContainerPortEnd/HostPortEnd describe an inclusive fixed port range for
	// workloads such as a TURN relay. Ranges are only supported on NoTLS ports.
	ContainerPortEnd int    `json:"containerPortEnd,omitempty"`
	HostPortEnd      int    `json:"hostPortEnd,omitempty"`
	Protocol         string `json:"protocol,omitempty"`
	// BindAddress is the host interface used when publishing the port. Empty
	// keeps the safe default 127.0.0.1; public edge workloads may explicitly
	// bind 0.0.0.0.
	BindAddress string `json:"bindAddress,omitempty"`
	// NoTLS publishes this port directly to the application container instead
	// of through the pod-local TLS terminator sidecar. It is intended for
	// loopback-only upstream ports consumed by a TLS-terminating edge listener.
	NoTLS bool `json:"noTls,omitempty"`
}

type Volume struct {
	Name          string `json:"name"`
	ContainerPath string `json:"containerPath"`
}

type FileMount struct {
	Path    string `json:"path"`
	Content string `json:"-"`
	Mode    uint32 `json:"mode,omitempty"`
	Secret  bool   `json:"secret,omitempty"`
}

// SecretBinding describes a file secret delivered through the per-pod
// secret-sync projection sidecar instead of a Podman secret. Path is relative
// to the projected volume root (/run/minicloud/secrets); the sidecar writes the
// file atomically and the workload reads it read-only.
type SecretBinding struct {
	Name       string `json:"name"`
	Ref        string `json:"ref"`
	Version    string `json:"version,omitempty"`
	Mode       uint32 `json:"mode,omitempty"`
	Path       string `json:"path"`
	ReloadMode string `json:"reloadMode,omitempty"` // "file-reload" | "container-restart"
}

// SecretProjection configures the per-pod secret-sync projection sidecar
// identity and data-plane endpoints. It carries only endpoints, an identity
// reference and certificate file paths — never a secret value. Providers that
// declare file bindings populate it; the runtime writes it into the read-only
// sidecar configuration JSON.
type SecretProjection struct {
	TokenURL string `json:"tokenUrl,omitempty"`
	// TokenAudience is the public assertion audience (issuer token URL) used
	// when the data-plane request itself is sent to an internal control-plane
	// address reachable from the pod without going through the public edge.
	TokenAudience string `json:"tokenAudience,omitempty"`
	VaultURL      string `json:"vaultUrl,omitempty"`
	ClientID      string `json:"clientId,omitempty"`
	Scope         string `json:"scope,omitempty"`
	CertFile      string `json:"certFile,omitempty"`
	KeyFile       string `json:"keyFile,omitempty"`
	FullChainFile string `json:"fullChainFile,omitempty"`
	CAFile        string `json:"caFile,omitempty"`
}

const (
	// RootlessHostLoopbackAddr is a link-local address mapped by rootless
	// Podman pasta (--map-host-loopback) to the host loopback. Workloads in
	// isolated rootless pods use it to reach loopback-only services on the
	// host, such as the MiniCloud internal ingress.
	RootlessHostLoopbackAddr = "169.254.1.2"

	// SecretProjectionMount is the in-container read-only mount point where
	// the per-pod secret-sync sidecar projects file-secret bindings. Providers
	// point applications at this directory so file secrets are consumed from
	// the projected volume rather than Podman file secrets.
	SecretProjectionMount = "/run/minicloud/secrets"
)

// HostLoopbackProvider is implemented by runtimes that can expose host
// loopback to isolated rootless pods. It returns the address workloads inside
// the pod must use, or an empty string when the runtime does not need one.
type HostLoopbackProvider interface {
	HostLoopbackHost() string
}

// PodHostProvider exposes the deterministic pod name used by a workload to
// reach a sidecar listening in the same pod network namespace. The local
// runtime resolves that name through the pod's /etc/hosts to a local
// non-loopback address, which Corvus accepts as a stream upstream.
type PodHostProvider interface {
	PodHost(uid string) string
}

// Sidecar describes an auxiliary container sharing the workload pod network.
// Sidecars use the same application UID/GID and rootless keep-id mapping as the
// main workload, and can have their own persistent volumes and secret envs.
type Sidecar struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	// User optionally overrides the container uid:gid (for example "0:0" for
	// official images whose entrypoint drops privileges itself inside the
	// rootless pod user namespace). Empty keeps the shared application UID/GID.
	User           string            `json:"user,omitempty"`
	Command        []string          `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	SecretEnv      map[string]string `json:"-"`
	Files          []FileMount       `json:"-"`
	SecretBindings []SecretBinding   `json:"secretBindings,omitempty"`
	Tmpfs          []string          `json:"tmpfs,omitempty"`
	Volumes        []Volume          `json:"volumes,omitempty"`
	Capabilities   []string          `json:"capabilities,omitempty"`
	CPUMillicores  int               `json:"cpuMillicores,omitempty"`
	MemoryMB       int               `json:"memoryMb,omitempty"`
}

// TCPTLSBridge publishes one pod-local plaintext listener and relays every
// connection over a TLS session authenticated by the MiniCloud internal CA to
// TargetHost:TargetPort, using ServerName for certificate verification.
// The runtime mounts the platform sidecar binary and internal trust bundle and
// starts the bridge inside the same pod namespace as the application container.
type TCPTLSBridge struct {
	Name       string   `json:"name"`
	ListenPort int      `json:"listenPort"`
	TargetHost string   `json:"targetHost"`
	TargetPort int      `json:"targetPort"`
	ServerName string   `json:"serverName"`
	ALPN       []string `json:"alpn,omitempty"`
}

type ServiceSpec struct {
	ResourceUID        string            `json:"resourceUid"`
	Name               string            `json:"name"`
	Tenant             string            `json:"tenant,omitempty"`
	TenantUID          string            `json:"tenantUid,omitempty"`
	ProjectUID         string            `json:"projectUid,omitempty"`
	ServiceType        string            `json:"serviceType,omitempty"`
	Service            string            `json:"service,omitempty"`
	Instance           string            `json:"instance,omitempty"`
	Image              string            `json:"image"`
	Command            []string          `json:"command,omitempty"`
	Args               []string          `json:"args,omitempty"`
	MountSidecarBinary string            `json:"mountSidecarBinary,omitempty"`
	Env                map[string]string `json:"env,omitempty"`
	SecretEnv          map[string]string `json:"-"`
	Files              []FileMount       `json:"-"`
	SecretBindings     []SecretBinding   `json:"secretBindings,omitempty"`
	SecretProjection   *SecretProjection `json:"secretProjection,omitempty"`
	WorkingDir         string            `json:"workingDir,omitempty"`
	User               string            `json:"user,omitempty"`
	// ImagePullAuth carries a registry auth JSON document (dockerconfigjson
	// format) resolved from KeyVault. It is never serialized to logs/outputs;
	// the local runtime writes it to a 0600 per-resource auth file.
	ImagePullAuth string `json:"-"`
	// Devices is a strict allowlist (currently /dev/fuse) for workloads that
	// need nested rootless Podman.
	Devices []string `json:"devices,omitempty"`
	// SecurityOpts is a strict allowlist of namespaced runtime security options.
	// Currently only "label=disable" and "seccomp=unconfined" are accepted.
	SecurityOpts           []string       `json:"securityOpts,omitempty"`
	Ports                  []Port         `json:"ports,omitempty"`
	Volumes                []Volume       `json:"volumes,omitempty"`
	Sidecars               []Sidecar      `json:"sidecars,omitempty"`
	TCPTLSBridges          []TCPTLSBridge `json:"tcpTlsBridges,omitempty"`
	CPUMillicores          int            `json:"cpuMillicores,omitempty"`
	MemoryMB               int            `json:"memoryMb,omitempty"`
	HostNetwork            bool           `json:"hostNetwork,omitempty"`
	NativeTLS              bool           `json:"nativeTls,omitempty"`
	Capabilities           []string       `json:"capabilities,omitempty"`
	ReadOnlyRootFS         bool           `json:"readOnlyRootfs,omitempty"`
	NoNewPrivileges        bool           `json:"noNewPrivileges,omitempty"`
	Tmpfs                  []string       `json:"tmpfs,omitempty"`
	DisableIdentitySidecar bool           `json:"disableIdentitySidecar,omitempty"`
	// HostLoopback puts a rootless workload in an isolated pasta pod whose
	// RootlessHostLoopbackAddr maps to the host loopback. It is rejected in
	// rootful mode: a rootful pod has no equivalent host-loopback mapping.
	HostLoopback bool `json:"hostLoopback,omitempty"`
	// VolumeOwner optionally overrides the owner of persistent volume
	// directories using a numeric uid:gid pair. Empty keeps the configured
	// application account (app by default), including Corvus.
	VolumeOwner string `json:"volumeOwner,omitempty"`
	// NoRestart skips the container restart after Ensure for a rotation: the
	// unit is written and reloaded but not restarted, and the rotation
	// scheduler issues the single restart after the projection is confirmed.
	NoRestart bool `json:"noRestart,omitempty"`
}

type ObservedState struct {
	Running   bool           `json:"running"`
	HostPorts map[string]int `json:"hostPorts,omitempty"`
	Unit      string         `json:"unit,omitempty"`
	Message   string         `json:"message,omitempty"`
}

type Runtime interface {
	Ensure(ctx context.Context, spec ServiceSpec) (ObservedState, error)
	Observe(ctx context.Context, resourceUID string) (ObservedState, error)
	Delete(ctx context.Context, resourceUID string) error
	Logs(ctx context.Context, resourceUID string, lines int) ([]string, error)
}

// BackupManager is an optional runtime capability for resource data backups.
type BackupManager interface {
	Backup(ctx context.Context, resourceUID string) (string, error)
	Restore(ctx context.Context, resourceUID string) error
}

// BackupArtifactManager is an optional runtime capability for addressing a
// specific backup artifact by path (delete or restore). Implementations must
// restrict paths to the runtime's own backup directory for the resource.
type BackupArtifactManager interface {
	DeleteBackup(ctx context.Context, resourceUID, path string) error
	RestoreBackup(ctx context.Context, resourceUID, path string) error
}

// Execer is an optional runtime capability for running an internal, typed
// administration command inside a resource container. Commands are argv
// arrays; secrets must be supplied via environment values or stdin and never
// through shell interpolation.
type Execer interface {
	Exec(ctx context.Context, resourceUID string, command []string, env map[string]string, stdin []byte) ([]byte, error)
}
