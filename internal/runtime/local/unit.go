package local

import (
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	msipkg "github.com/philipota/minicloud/internal/msi"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/tlsbridge"
	"github.com/philipota/minicloud/internal/tlssidecar"
)

type unitConfig struct {
	PodmanBin     string
	Spec          cloudruntime.ServiceSpec
	Rootless      bool
	SELinux       bool
	UID           int
	GID           int
	OwnerUID      int
	OwnerGID      int
	HostPorts     map[string]int
	EnvFile       string
	FilesDir      string
	DataDir       string
	MSIDir        string
	SidecarBinary string
	TrustBundle   string
	PodName       string
	SidecarName   string
	TLSEnabled    bool
	TLSConfigPath string
	TLSCertDir    string
	TLSName       string
	LiveTLSDir    string
	LiveTLSDirIn  string
	Secrets       []plannedSecret
	// ProjectionDir is the host directory projected read-only into the
	// workload and read-write into the secret-sync sidecar at
	// secretProjectionMount. SecretSyncName overrides the sidecar container
	// name (defaults to names.SecretSync).
	ProjectionDir  string
	SecretSyncName string
	// SecretSyncConfigPath is the host path of the read-only secret-sync
	// configuration JSON (refs/paths/modes/identity URLs only, mode 0600),
	// mounted into the sidecar at secretSyncConfigMount.
	SecretSyncConfigPath string
	// SecretSyncIdentityDir is the host directory holding the secret-sync
	// identity certificate and key, mounted read-only only into the
	// secret-sync sidecar (never into the application container).
	SecretSyncIdentityDir string
	AuthFile              string
}

func systemdArg(value string) (string, error) {
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", fmt.Errorf("valeur systemd invalide: %q", value)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("caractère de contrôle interdit dans %q", value)
		}
	}
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	escaped = strings.ReplaceAll(escaped, "%", "%%")
	escaped = strings.ReplaceAll(escaped, "$", "$$")
	if value == "" {
		return `""`, nil
	}
	if strings.ContainsAny(value, " \t\"'\\") {
		return `"` + escaped + `"`, nil
	}
	return escaped, nil
}

func sanitizeDescription(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r == '\r' || r == '\n' || r == '\t' || r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
			continue
		}
		if r == '%' {
			b.WriteString("%%")
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "MiniCloud container"
	}
	return out
}

func quoteArgs(args []string) ([]string, error) {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		q, err := systemdArg(arg)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, nil
}

func specNeedsLowPortCapability(spec cloudruntime.ServiceSpec) bool {
	for _, port := range spec.Ports {
		if port.ContainerPort > 0 && port.ContainerPort < 1024 {
			return true
		}
	}
	return false
}

func hasCapability(capabilities []string, want string) bool {
	want = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(want), "CAP_"))
	for _, capability := range capabilities {
		if strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(capability), "CAP_")) == want {
			return true
		}
	}
	return false
}

func renderUnit(cfg unitConfig) (string, error) {
	if err := validateLocalSpec(cfg.Spec); err != nil {
		return "", err
	}
	if err := validateSidecarUsers(cfg.Spec, cfg.Rootless, cfg.UID, cfg.GID); err != nil {
		return "", err
	}
	if strings.TrimSpace(cfg.PodmanBin) == "" {
		return "", fmt.Errorf("binaire podman requis")
	}
	bin, err := systemdArg(cfg.PodmanBin)
	if err != nil {
		return "", err
	}
	names := deploymentNamesFor(cfg.Spec)
	uidName := names.App
	pod := cfg.PodName
	if strings.TrimSpace(pod) == "" {
		pod = names.Pod
	}
	sidecar := cfg.SidecarName
	if strings.TrimSpace(sidecar) == "" {
		sidecar = names.MSI
	}
	sidecarBinary := strings.TrimSpace(cfg.SidecarBinary)
	if !cfg.Spec.DisableIdentitySidecar || strings.TrimSpace(cfg.Spec.MountSidecarBinary) != "" {
		if sidecarBinary == "" {
			sidecarBinary = msipkg.SidecarBinaryPath
		}
		if err := validateAbsolutePath("binaire sidecar", sidecarBinary); err != nil {
			return "", err
		}
	}
	msiDir := strings.TrimSpace(cfg.MSIDir)
	if msiDir == "" {
		msiDir = "/var/lib/minicloud/pki/leaves/" + msipkg.LeafName(cfg.Spec.ResourceUID)
	}
	if !cfg.Spec.DisableIdentitySidecar {
		if err := validateAbsolutePath("répertoire certificat MSI", msiDir); err != nil {
			return "", err
		}
	}
	// Pod creation owns publishing and network namespace; every deployment is
	// a pod containing the application container and its MSI sidecar.
	podArgs := []string{"pod", "create", "--replace", "--name", pod, "--infra-name", names.Infra}
	podArgs = append(podArgs, deploymentLabels(names, cfg.Spec.ResourceUID, "pod")...)
	for _, host := range internalHostAliases(cfg.Spec) {
		podArgs = append(podArgs, "--add-host", host+":host-gateway")
	}
	if cfg.Spec.HostLoopback && !cfg.Rootless {
		return "", fmt.Errorf("pod host loopback nécessite Podman rootless")
	}
	if cfg.Rootless {
		podArgs = append(podArgs, "--userns=keep-id:uid="+strconv.Itoa(cfg.UID)+",gid="+strconv.Itoa(cfg.GID))
	}
	if cfg.Spec.HostNetwork {
		podArgs = append(podArgs, "--network", "host")
	} else {
		if cfg.Spec.HostLoopback {
			podArgs = append(podArgs, "--network", "pasta:--map-host-loopback="+cloudruntime.RootlessHostLoopbackAddr)
		}
		for i, p := range cfg.Spec.Ports {
			hostPort := cfg.HostPorts[p.Name]
			if hostPort <= 0 {
				return "", fmt.Errorf("port hôte manquant pour %q", p.Name)
			}
			proto := strings.ToLower(strings.TrimSpace(p.Protocol))
			if proto == "" {
				proto = "tcp"
			}
			bindAddress := strings.TrimSpace(p.BindAddress)
			if bindAddress == "" {
				bindAddress = "127.0.0.1"
			}
			if p.ContainerPortEnd > 0 || p.HostPortEnd > 0 {
				if p.ContainerPortEnd <= p.ContainerPort || p.HostPortEnd <= hostPort {
					return "", fmt.Errorf("plage de ports invalide pour %q", p.Name)
				}
				podArgs = append(podArgs, "--publish", fmt.Sprintf("%s:%d-%d:%d-%d/%s",
					bindAddress, hostPort, p.HostPortEnd, p.ContainerPort, p.ContainerPortEnd, proto))
				continue
			}
			targetPort := p.ContainerPort
			if cfg.TLSEnabled && !p.NoTLS {
				targetPort = tlssidecar.DefaultFirstPort + i
			}
			podArgs = append(podArgs, "--publish", fmt.Sprintf("%s:%d:%d/%s", bindAddress, hostPort, targetPort, proto))
		}
	}

	sidecarUID, sidecarGID := cfg.OwnerUID, cfg.OwnerGID
	if cfg.Rootless {
		// In a rootless keep-id pod the host app user is mapped to the pod
		// application UID; sidecars must use that container UID, not the raw
		// host UID (for example an image running as 0:0 in the user namespace).
		sidecarUID, sidecarGID = cfg.UID, cfg.GID
	}
	if sidecarUID == 0 && sidecarGID == 0 {
		sidecarUID, sidecarGID = cfg.UID, cfg.GID
	}

	// Optional TLS terminator sidecar: it owns the published ports and the
	// internal CA leaf, forwards plaintext only over the pod loopback to the
	// application container, and reloads rotated certificates per handshake.
	roOpt := "ro"
	if cfg.SELinux {
		roOpt = "ro,Z"
	}
	// The shared platform binary is read by every pod, so use the shared
	// container label (:z) instead of a per-pod private label (:Z).
	binaryOpt := "ro"
	if cfg.SELinux {
		binaryOpt = "ro,z"
	}
	var tlsQuoted []string
	if cfg.TLSEnabled {
		tlsName := cfg.TLSName
		if tlsName == "" {
			tlsName = names.TLS
		}
		if err := validateAbsolutePath("config sidecar TLS", cfg.TLSConfigPath); err != nil {
			return "", err
		}
		if err := validateAbsolutePath("certificats sidecar TLS", cfg.TLSCertDir); err != nil {
			return "", err
		}
		tlsArgs := []string{"run", "-d", "--pod", pod, "--name", tlsName}
		tlsArgs = append(tlsArgs, deploymentLabels(names, cfg.Spec.ResourceUID, "tls-sidecar")...)
		tlsArgs = append(tlsArgs,
			"--pull=missing", "--restart=always", "--cap-drop=ALL",
			"--user", fmt.Sprintf("%d:%d", sidecarUID, sidecarGID),
			"--memory", "64m", "--cpus", "0.050",
			"--env", "MINICLOUD_TLS_PROXY_CONFIG=/run/minicloud/tls/config.json",
			"--volume", sidecarBinary+":"+tlssidecar.BinaryPath+":"+binaryOpt,
			"--volume", cfg.TLSConfigPath+":/run/minicloud/tls/config.json:"+roOpt,
			"--volume", cfg.TLSCertDir+":/run/minicloud/tls/certs:"+roOpt,
			"--entrypoint", tlssidecar.BinaryPath,
			cfg.Spec.Image, "tls",
		)
		var qerr error
		tlsQuoted, qerr = quoteArgs(tlsArgs)
		if qerr != nil {
			return "", qerr
		}
	}

	// The sidecar receives only the identity certificate directory and the
	// platform agent binary. It shares the pod network namespace so the
	// workload reaches it on 127.0.0.1, and nothing is published externally.
	var sidecarArgs []string
	if !cfg.Spec.DisableIdentitySidecar {
		sidecarOpt := "ro"
		if cfg.SELinux {
			sidecarOpt += ",Z"
		}
		sidecarArgs = []string{"run", "-d", "--pod", pod, "--name", sidecar}
		sidecarArgs = append(sidecarArgs, deploymentLabels(names, cfg.Spec.ResourceUID, "msi-sidecar")...)
		sidecarArgs = append(sidecarArgs,
			"--pull=missing", "--restart=always", "--cap-drop=ALL",
			"--user", fmt.Sprintf("%d:%d", sidecarUID, sidecarGID),
			"--memory", "64m", "--cpus", "0.050",
			"--env", "MINICLOUD_MSI_CONFIG_FILE="+msipkg.CertMountDir+"/config.json",
			"--env", "MINICLOUD_MSI_IDENTITY_HEADER="+msipkg.SidecarIdentityHeader,
			"--volume", sidecarBinary+":"+msipkg.SidecarBinaryPath+":"+binaryOpt,
			"--volume", msiDir+":"+msipkg.CertMountDir+":"+sidecarOpt,
			"--entrypoint", msipkg.SidecarBinaryPath,
		)
		sidecarArgs = append(sidecarArgs, cfg.Spec.Image, "msi")
	}

	// File-secret bindings are projected by a per-pod secret-sync sidecar into
	// a shared volume. A blocking `secret-sync --once` ExecStartPre writes the
	// initial projection (and the .ready marker) before the application starts;
	// a long-running `--watch` sidecar then keeps it fresh. The sidecar writes
	// the volume read-write and mounts the identity certificate directory
	// read-only; the workload reads the volume read-only and never sees the
	// identity material.
	hasProjection := len(cfg.Spec.SecretBindings) > 0
	for _, sc := range cfg.Spec.Sidecars {
		if len(sc.SecretBindings) > 0 {
			hasProjection = true
			break
		}
	}
	var secretSyncOnceArgs, secretSyncArgs []string
	if hasProjection {
		secretSyncName := strings.TrimSpace(cfg.SecretSyncName)
		if secretSyncName == "" {
			secretSyncName = names.SecretSync
		}
		projDir := strings.TrimSpace(cfg.ProjectionDir)
		if projDir == "" {
			return "", fmt.Errorf("répertoire de projection requis pour les bindings de secrets")
		}
		if err := validateAbsolutePath("répertoire de projection", projDir); err != nil {
			return "", err
		}
		configPath := strings.TrimSpace(cfg.SecretSyncConfigPath)
		if configPath == "" {
			return "", fmt.Errorf("configuration secret-sync requise pour les bindings de secrets")
		}
		if err := validateAbsolutePath("configuration secret-sync", configPath); err != nil {
			return "", err
		}
		identityDir := strings.TrimSpace(cfg.SecretSyncIdentityDir)
		if identityDir != "" {
			if err := validateAbsolutePath("répertoire d'identité secret-sync", identityDir); err != nil {
				return "", err
			}
		}
		if sidecarBinary == "" {
			return "", fmt.Errorf("binaire sidecar requis pour la projection de secrets")
		}
		if err := validateAbsolutePath("binaire sidecar", sidecarBinary); err != nil {
			return "", err
		}
		projOpt := "rw"
		if cfg.SELinux {
			projOpt += ",z"
		}
		// Read-only mounts for the config JSON and the identity certificate
		// directory. The identity directory is mounted only into the sidecar,
		// never into the application container.
		configOpt := "ro"
		identityOpt := "ro"
		if cfg.SELinux {
			configOpt += ",Z"
			identityOpt += ",Z"
		}
		commonSyncArgs := func() []string {
			args := []string{
				"--pull=missing", "--cap-drop=ALL",
				"--user", fmt.Sprintf("%d:%d", sidecarUID, sidecarGID),
				"--memory", "64m", "--cpus", "0.050",
				"--volume", sidecarBinary + ":" + msipkg.SidecarBinaryPath + ":" + binaryOpt,
				"--volume", configPath + ":" + secretSyncConfigMount + ":" + configOpt,
				"--volume", projDir + ":" + secretProjectionMount + ":" + projOpt,
			}
			if identityDir != "" {
				args = append(args, "--volume", identityDir+":"+msipkg.CertMountDir+":"+identityOpt)
			}
			args = append(args, "--entrypoint", msipkg.SidecarBinaryPath)
			return args
		}

		// Blocking initial sync: foreground ExecStartPre (no -d, no --restart,
		// --rm) so a failure aborts the unit before the application starts and
		// the `.ready` marker gates the app.
		secretSyncOnceArgs = []string{"run", "--rm", "--pod", pod}
		secretSyncOnceArgs = append(secretSyncOnceArgs, deploymentLabels(names, cfg.Spec.ResourceUID, "secret-sync")...)
		secretSyncOnceArgs = append(secretSyncOnceArgs, commonSyncArgs()...)
		secretSyncOnceArgs = append(secretSyncOnceArgs, cfg.Spec.Image, "secret-sync", "--once",
			"--config", secretSyncConfigMount, "--root", secretProjectionMount)

		// Long-running watcher: detached in the pod and restarted on exit.
		secretSyncArgs = []string{"run", "-d", "--pod", pod, "--name", secretSyncName}
		secretSyncArgs = append(secretSyncArgs, deploymentLabels(names, cfg.Spec.ResourceUID, "secret-sync")...)
		secretSyncArgs = append(secretSyncArgs, "--restart=always")
		secretSyncArgs = append(secretSyncArgs, commonSyncArgs()...)
		secretSyncArgs = append(secretSyncArgs, cfg.Spec.Image, "secret-sync", "--watch",
			"--config", secretSyncConfigMount, "--root", secretProjectionMount)
	}

	// Application container arguments.
	args := []string{"run", "-d", "--pod", pod, "--name", uidName}
	args = append(args, deploymentLabels(names, cfg.Spec.ResourceUID, "app")...)
	args = append(args, "--pull=missing", "--restart=always", "--cap-drop=ALL")
	capabilities := append([]string(nil), cfg.Spec.Capabilities...)
	// Rootless pods still need CAP_NET_BIND_SERVICE to listen on privileged
	// ports inside their own network namespace. The capability is namespaced
	// to the pod user namespace and grants no privilege on host ports.
	if cfg.Rootless && specNeedsLowPortCapability(cfg.Spec) && !hasCapability(capabilities, "NET_BIND_SERVICE") {
		capabilities = append(capabilities, "CAP_NET_BIND_SERVICE")
	}
	for _, capability := range capabilities {
		args = append(args, "--cap-add", strings.TrimPrefix(strings.TrimSpace(capability), "CAP_"))
	}
	if cfg.Spec.ReadOnlyRootFS {
		args = append(args, "--read-only")
	}
	if cfg.Spec.NoNewPrivileges {
		args = append(args, "--security-opt", "no-new-privileges:true")
	}
	for _, opt := range cfg.Spec.SecurityOpts {
		args = append(args, "--security-opt", strings.TrimSpace(opt))
	}
	for _, mount := range cfg.Spec.Tmpfs {
		args = append(args, "--tmpfs", mount)
	}
	for _, device := range cfg.Spec.Devices {
		args = append(args, "--device", device)
	}
	args = append(args, "--user", fmt.Sprintf("%d:%d", cfg.UID, cfg.GID))
	if cfg.Spec.MemoryMB > 0 {
		args = append(args, "--memory", strconv.Itoa(cfg.Spec.MemoryMB)+"m")
	}
	if cfg.Spec.CPUMillicores > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(float64(cfg.Spec.CPUMillicores)/1000, 'f', 3, 64))
	}
	if cfg.EnvFile != "" {
		args = append(args, "--env-file", cfg.EnvFile)
	}
	for _, secret := range cfg.Secrets {
		if secret.Scope != "" && secret.Scope != "app" {
			continue
		}
		var value string
		switch secret.Kind {
		case "env":
			value = fmt.Sprintf("%s,type=env,target=%s", secret.Name, secret.Target)
		case "file":
			value = fmt.Sprintf("%s,type=mount,target=%s,uid=%d,gid=%d,mode=%04o", secret.Name, secret.Target, cfg.UID, cfg.GID, secret.Mode)
		default:
			return "", fmt.Errorf("type de secret inconnu: %q", secret.Kind)
		}
		args = append(args, "--secret", value)
	}
	if cfg.Spec.WorkingDir != "" {
		args = append(args, "--workdir", cfg.Spec.WorkingDir)
	}
	if trust := strings.TrimSpace(cfg.TrustBundle); trust != "" {
		if err := validateAbsolutePath("bundle de confiance", trust); err != nil {
			return "", err
		}
		// Mount only the public trust bundle with the shared SELinux label
		// (:z). Mounting its parent directory with :Z would relabel the PKI
		// tree (including private leaf keys) to each pod's private label and
		// break TLS sidecars of other pods.
		opt := "ro"
		if cfg.SELinux {
			opt += ",z"
		}
		args = append(args, "--volume", trust+":/etc/minicloud/ca/"+filepath.Base(trust)+":"+opt)
	}
	if mount := strings.TrimSpace(cfg.Spec.MountSidecarBinary); mount != "" {
		if sidecarBinary == "" {
			return "", fmt.Errorf("binaire sidecar requis pour le montage %q", mount)
		}
		args = append(args, "--volume", sidecarBinary+":"+mount+":"+binaryOpt)
	}
	if len(cfg.Spec.SecretBindings) > 0 {
		projOpt := "ro"
		if cfg.SELinux {
			projOpt += ",z"
		}
		args = append(args, "--volume", strings.TrimSpace(cfg.ProjectionDir)+":"+secretProjectionMount+":"+projOpt)
	}
	for i, f := range cfg.Spec.Files {
		if f.Secret || isLiveTLSFile(cfg.LiveTLSDirIn, f.Path) {
			continue
		}
		opt := "ro"
		if cfg.SELinux {
			opt += ",Z"
		}
		src := filepath.Join(cfg.FilesDir, strconv.Itoa(i))
		args = append(args, "--volume", src+":"+f.Path+":"+opt)
	}
	if strings.TrimSpace(cfg.LiveTLSDir) != "" && strings.TrimSpace(cfg.LiveTLSDirIn) != "" {
		if err := validateAbsolutePath("certificats TLS natifs", cfg.LiveTLSDir); err != nil {
			return "", err
		}
		if err := validateMountTarget("certificats TLS natifs", cfg.LiveTLSDirIn); err != nil {
			return "", err
		}
		opt := "ro"
		if cfg.SELinux {
			opt += ",Z"
		}
		args = append(args, "--volume", cfg.LiveTLSDir+":"+cfg.LiveTLSDirIn+":"+opt)
	}
	for _, v := range cfg.Spec.Volumes {
		opt := "rw"
		if cfg.SELinux {
			opt += ",Z"
		}
		src := filepath.Join(cfg.DataDir, v.Name)
		args = append(args, "--volume", src+":"+v.ContainerPath+":"+opt)
	}
	if len(cfg.Spec.Command) > 0 {
		args = append(args, "--entrypoint", cfg.Spec.Command[0])
	}
	args = append(args, cfg.Spec.Image)
	if len(cfg.Spec.Command) > 0 {
		args = append(args, cfg.Spec.Command[1:]...)
	}
	args = append(args, cfg.Spec.Args...)

	podQuoted, err := quoteArgs(podArgs)
	if err != nil {
		return "", err
	}
	var sidecarQuoted []string
	if len(sidecarArgs) > 0 {
		sidecarQuoted, err = quoteArgs(sidecarArgs)
		if err != nil {
			return "", err
		}
	}
	var secretSyncOnceQuoted []string
	if len(secretSyncOnceArgs) > 0 {
		secretSyncOnceQuoted, err = quoteArgs(secretSyncOnceArgs)
		if err != nil {
			return "", err
		}
	}
	var secretSyncQuoted []string
	if len(secretSyncArgs) > 0 {
		secretSyncQuoted, err = quoteArgs(secretSyncArgs)
		if err != nil {
			return "", err
		}
	}
	quoted, err := quoteArgs(args)
	if err != nil {
		return "", err
	}
	installTarget := "multi-user.target"
	if cfg.Rootless {
		installTarget = "default.target"
	}
	tlsExec := ""
	if len(tlsQuoted) > 0 {
		tlsExec = fmt.Sprintf("ExecStartPre=%s %s\n", bin, strings.Join(tlsQuoted, " "))
	}
	sidecarExec := ""
	if len(sidecarQuoted) > 0 {
		sidecarExec = fmt.Sprintf("ExecStartPre=%s %s\n", bin, strings.Join(sidecarQuoted, " "))
	}
	// Blocking initial projection sync runs before the watcher and before the
	// application; a non-zero exit aborts the unit before the app starts.
	secretSyncOnceExec := ""
	if len(secretSyncOnceQuoted) > 0 {
		secretSyncOnceExec = fmt.Sprintf("ExecStartPre=%s %s\n", bin, strings.Join(secretSyncOnceQuoted, " "))
	}
	secretSyncExec := ""
	if len(secretSyncQuoted) > 0 {
		secretSyncExec = fmt.Sprintf("ExecStartPre=%s %s\n", bin, strings.Join(secretSyncQuoted, " "))
	}
	var bridgeExec strings.Builder
	for _, bridge := range cfg.Spec.TCPTLSBridges {
		brArgs, err := tlsBridgeArgs(cfg, pod, bridge, binaryOpt, roOpt)
		if err != nil {
			return "", err
		}
		quoted, err := quoteArgs(brArgs)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&bridgeExec, "ExecStartPre=%s %s\n", bin, strings.Join(quoted, " "))
	}
	authEnvLine := ""
	if authFile := strings.TrimSpace(cfg.AuthFile); authFile != "" {
		if err := validateAbsolutePath("authfile registry", authFile); err != nil {
			return "", err
		}
		authEnvLine += "Environment=REGISTRY_AUTH_FILE=" + authFile + "\n"
	}
	if trust := strings.TrimSpace(cfg.TrustBundle); trust != "" {
		if err := validateAbsolutePath("bundle de confiance", trust); err != nil {
			return "", err
		}
		authEnvLine += "Environment=SSL_CERT_FILE=" + trust + "\n"
	}
	var genericSidecarExec strings.Builder
	for _, sidecar := range cfg.Spec.Sidecars {
		scArgs, err := workloadSidecarArgs(cfg, pod, sidecar)
		if err != nil {
			return "", err
		}
		quoted, err := quoteArgs(scArgs)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&genericSidecarExec, "ExecStartPre=%s %s\n", bin, strings.Join(quoted, " "))
	}
	unit := fmt.Sprintf(`[Unit]
Description=MiniCloud pod %s (%s)
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Type=forking
%sExecStartPre=%s %s
%s%s%s%s%s%sExecStart=%s %s
ExecStop=-%s pod stop --time 10 %s
ExecStopPost=-%s pod rm -f %s
Restart=always
RestartSec=2s
KillMode=mixed
TimeoutStopSec=30

[Install]
WantedBy=%s
`, sanitizeDescription(cfg.Spec.Name), cfg.Spec.ResourceUID, authEnvLine, bin, strings.Join(podQuoted, " "), tlsExec, sidecarExec, secretSyncOnceExec, secretSyncExec, bridgeExec.String(), genericSidecarExec.String(), bin, strings.Join(quoted, " "), bin, pod, bin, pod, installTarget)
	return unit, nil
}

func tlsBridgeArgs(cfg unitConfig, pod string, bridge cloudruntime.TCPTLSBridge, binaryOpt, roOpt string) ([]string, error) {
	binary := strings.TrimSpace(cfg.SidecarBinary)
	if binary == "" {
		return nil, fmt.Errorf("binaire minicloud-sidecar requis pour le bridge TLS %q", bridge.Name)
	}
	trust := strings.TrimSpace(cfg.TrustBundle)
	if trust == "" {
		return nil, fmt.Errorf("bundle de confiance interne requis pour le bridge TLS %q", bridge.Name)
	}
	if err := validateAbsolutePath("binaire sidecar", binary); err != nil {
		return nil, err
	}
	if err := validateAbsolutePath("bundle de confiance", trust); err != nil {
		return nil, err
	}
	listen := fmt.Sprintf("0.0.0.0:%d", bridge.ListenPort)
	target := net.JoinHostPort(strings.TrimSpace(bridge.TargetHost), strconv.Itoa(bridge.TargetPort))
	names := deploymentNamesFor(cfg.Spec)
	args := []string{"run", "-d", "--pod", pod, "--name", names.bridgeName(bridge.Name)}
	args = append(args, deploymentLabels(names, cfg.Spec.ResourceUID, "tls-bridge")...)
	args = append(args,
		"--pull=missing", "--restart=always", "--cap-drop=ALL",
		"--user", fmt.Sprintf("%d:%d", cfg.OwnerUID, cfg.OwnerGID),
		"--memory", "64m", "--cpus", "0.050",
		"--env", tlsbridge.EnvListen+"="+listen,
		"--env", tlsbridge.EnvTarget+"="+target,
		"--env", tlsbridge.EnvServerName+"="+strings.TrimSpace(bridge.ServerName),
		"--env", tlsbridge.EnvCAFile+"=/etc/minicloud/ca/"+filepath.Base(trust),
	)
	if len(bridge.ALPN) > 0 {
		args = append(args, "--env", tlsbridge.EnvALPN+"="+strings.Join(bridge.ALPN, ","))
	}
	return append(args,
		"--volume", binary+":"+tlssidecar.BinaryPath+":"+binaryOpt,
		"--volume", trust+":/etc/minicloud/ca/"+filepath.Base(trust)+":"+binaryOpt,
		"--entrypoint", tlssidecar.BinaryPath,
		cfg.Spec.Image, "tcp-tls",
	), nil
}

func workloadSidecarArgs(cfg unitConfig, pod string, sidecar cloudruntime.Sidecar) ([]string, error) {
	names := deploymentNamesFor(cfg.Spec)
	args := []string{"run", "-d", "--pod", pod, "--name", names.workloadSidecar(sidecar.Name)}
	args = append(args, deploymentLabels(names, cfg.Spec.ResourceUID, "sidecar")...)
	args = append(args, "--pull=missing", "--restart=always", "--cap-drop=ALL")
	for _, capability := range sidecar.Capabilities {
		args = append(args, "--cap-add", strings.TrimPrefix(strings.TrimSpace(capability), "CAP_"))
	}
	if err := validateSidecarUsers(cloudruntime.ServiceSpec{Sidecars: []cloudruntime.Sidecar{sidecar}}, cfg.Rootless, cfg.UID, cfg.GID); err != nil {
		return nil, err
	}
	uid, gid := cfg.UID, cfg.GID
	if strings.TrimSpace(sidecar.User) != "" {
		uid, gid = parseUserSpec(sidecar.User, cfg.UID, cfg.GID)
	}
	args = append(args, "--user", fmt.Sprintf("%d:%d", uid, gid))
	for _, mount := range sidecar.Tmpfs {
		args = append(args, "--tmpfs", mount)
	}
	if sidecar.MemoryMB > 0 {
		args = append(args, "--memory", strconv.Itoa(sidecar.MemoryMB)+"m")
	}
	if sidecar.CPUMillicores > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(float64(sidecar.CPUMillicores)/1000, 'f', 3, 64))
	}
	envKeys := make([]string, 0, len(sidecar.Env))
	for key := range sidecar.Env {
		envKeys = append(envKeys, key)
	}
	sort.Strings(envKeys)
	for _, key := range envKeys {
		args = append(args, "--env", key+"="+sidecar.Env[key])
	}
	for _, secret := range cfg.Secrets {
		if secret.Scope != "sidecar:"+sidecar.Name {
			continue
		}
		var value string
		switch secret.Kind {
		case "env":
			value = fmt.Sprintf("%s,type=env,target=%s", secret.Name, secret.Target)
		case "file":
			value = fmt.Sprintf("%s,type=mount,target=%s,uid=%d,gid=%d,mode=%04o", secret.Name, secret.Target, uid, gid, secret.Mode)
		default:
			return nil, fmt.Errorf("type de secret sidecar inconnu: %q", secret.Kind)
		}
		args = append(args, "--secret", value)
	}
	if len(sidecar.SecretBindings) > 0 {
		projOpt := "ro"
		if cfg.SELinux {
			projOpt += ",z"
		}
		args = append(args, "--volume", strings.TrimSpace(cfg.ProjectionDir)+":"+secretProjectionMount+":"+projOpt)
	}
	for _, v := range sidecar.Volumes {
		opt := "rw"
		if cfg.SELinux {
			opt += ",Z"
		}
		src := filepath.Join(cfg.DataDir, v.Name)
		args = append(args, "--volume", src+":"+v.ContainerPath+":"+opt)
	}
	for i, f := range sidecar.Files {
		if f.Secret {
			continue
		}
		opt := "ro"
		if cfg.SELinux {
			opt += ",Z"
		}
		src := filepath.Join(cfg.FilesDir, "sidecar-"+sidecar.Name, strconv.Itoa(i))
		args = append(args, "--volume", src+":"+f.Path+":"+opt)
	}
	if len(sidecar.Command) > 0 {
		args = append(args, "--entrypoint", sidecar.Command[0])
	}
	args = append(args, sidecar.Image)
	if len(sidecar.Command) > 0 {
		args = append(args, sidecar.Command[1:]...)
	}
	args = append(args, sidecar.Args...)
	return args, nil
}
