package local

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/account"
	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/pki"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/tlssidecar"
)

type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// RunWithEnvRunner is implemented by runners that can pass stdin and inject
// environment variables without exposing their values in argv.
type RunWithEnvRunner interface {
	RunWithEnv(ctx context.Context, env map[string]string, stdin []byte, name string, args ...string) ([]byte, error)
}

type OSRunner struct{}

func (OSRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

func (OSRunner) RunWithEnv(ctx context.Context, env map[string]string, stdin []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = os.Environ()
		keys := make([]string, 0, len(env))
		for k := range env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			cmd.Env = append(cmd.Env, k+"="+env[k])
		}
	}
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	return cmd.CombinedOutput()
}

type Config struct {
	StateDir       string
	SystemdDir     string
	RuntimeBin     string
	SidecarBin     string
	OwnerUser      string
	OwnerGroup     string
	InternalDomain string
	Runner         Runner
}

type Driver struct {
	cfg            Config
	owner          account.Owner
	ports          *PortAllocator
	rootless       bool
	trustBundle    string
	pki            *pki.Manager
	internalDomain string
}

// Compile-time guard: the local driver implements the runtime.Restarter
// capability used by the rotation scheduler to restart a unit after a
// container-restart secret rotation is confirmed projected.
var _ cloudruntime.Restarter = (*Driver)(nil)

type resourceMeta struct {
	UID           string         `json:"uid"`
	Name          string         `json:"name"`
	Image         string         `json:"image"`
	Unit          string         `json:"unit"`
	Ports         map[string]int `json:"ports"`
	ContainerName string         `json:"containerName,omitempty"`
	PodName       string         `json:"podName,omitempty"`
	Legacy        bool           `json:"legacy,omitempty"`
	BaseName      string         `json:"baseName,omitempty"`
	Slug          string         `json:"slug,omitempty"`
	ServiceType   string         `json:"serviceType,omitempty"`
	Tenant        string         `json:"tenant,omitempty"`
	Service       string         `json:"service,omitempty"`
	Instance      string         `json:"instance,omitempty"`
	DataDirName   string         `json:"dataDirName,omitempty"`
	SecretNames   []string       `json:"secretNames,omitempty"`
	Runtime       string         `json:"runtime,omitempty"`
}

func New(cfg Config) (*Driver, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("state dir required")
	}
	if strings.TrimSpace(cfg.RuntimeBin) == "" {
		cfg.RuntimeBin = "podman"
	}
	if cfg.Runner == nil {
		cfg.Runner = OSRunner{}
	}
	rootless := os.Geteuid() != 0
	if strings.TrimSpace(cfg.SystemdDir) == "" {
		if rootless {
			base, err := os.UserConfigDir()
			if err != nil {
				return nil, err
			}
			cfg.SystemdDir = filepath.Join(base, "systemd", "user")
		} else {
			cfg.SystemdDir = "/etc/systemd/system"
		}
	}
	if !filepath.IsAbs(cfg.RuntimeBin) {
		if _, isOS := cfg.Runner.(OSRunner); isOS {
			resolved, err := exec.LookPath(cfg.RuntimeBin)
			if err != nil {
				return nil, fmt.Errorf("podman introuvable: %w", err)
			}
			cfg.RuntimeBin = resolved
		}
	}
	owner, err := account.Resolve(cfg.OwnerUser, cfg.OwnerGroup)
	if err != nil {
		return nil, err
	}
	if rootless && owner.UID != os.Geteuid() {
		return nil, fmt.Errorf("podman rootless exige que --app-user corresponde au compte courant (%d), reçu %d", os.Geteuid(), owner.UID)
	}
	if err := os.MkdirAll(filepath.Join(cfg.StateDir, "pods"), 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(cfg.StateDir, "resources"), 0o700); err != nil {
		return nil, err
	}
	pkiMgr, err := pki.NewManager(cfg.StateDir)
	if err != nil {
		return nil, err
	}
	if err := pkiMgr.Ensure(); err != nil {
		return nil, fmt.Errorf("pki interne: %w", err)
	}
	domain := strings.TrimSpace(cfg.InternalDomain)
	if domain == "" {
		domain = "home.lab"
	}
	return &Driver{
		cfg: cfg, owner: owner,
		ports: NewPortAllocator(filepath.Join(cfg.StateDir, "ports.json")), rootless: rootless,
		trustBundle: pkiMgr.TrustBundlePath(), pki: pkiMgr, internalDomain: domain,
	}, nil
}

func (d *Driver) legacyResourceDir(uid string) (string, error) {
	if !uidRE.MatchString(uid) {
		return "", fmt.Errorf("resource uid invalide: %q", uid)
	}
	return filepath.Join(d.cfg.StateDir, "resources", uid), nil
}

func (d *Driver) resourceDirFor(names deploymentNames) string {
	if names.Legacy {
		return filepath.Join(d.cfg.StateDir, "resources", names.UID)
	}
	return filepath.Join(d.cfg.StateDir, "pods", names.ServiceType, names.Tenant, names.DirSlug)
}

func namesFromMeta(meta resourceMeta) deploymentNames {
	if meta.Legacy || meta.BaseName == "" {
		return deploymentNamesFor(cloudruntime.ServiceSpec{ResourceUID: meta.UID})
	}
	base := meta.BaseName
	names := deploymentNames{
		UID: meta.UID, Base: base, App: base, Pod: base + "-pod", Infra: base + "-infra", MSI: base + "-msi",
		TLS: base + "-tls", Unit: base + ".service", DirSlug: meta.Slug,
		ServiceType: meta.ServiceType, Tenant: meta.Tenant, Service: meta.Service,
		Instance: meta.Instance, SecretPrefix: base,
	}
	if meta.PodName != "" {
		names.Pod = meta.PodName
		if strings.HasSuffix(names.Pod, "-pod") {
			names.Infra = strings.TrimSuffix(names.Pod, "-pod") + "-infra"
		} else {
			names.Infra = names.Pod + "-infra"
		}
	}
	if meta.ContainerName != "" {
		names.App = meta.ContainerName
	}
	if meta.Unit != "" {
		names.Unit = filepath.Base(meta.Unit)
	}
	return names
}

func dataRootNameFor(names deploymentNames) string {
	if names.Legacy {
		return "data"
	}
	return "volumes"
}

func (d *Driver) systemctl(ctx context.Context, args ...string) ([]byte, error) {
	if d.rootless {
		args = append([]string{"--user"}, args...)
	}
	return d.cfg.Runner.Run(ctx, "systemctl", args...)
}

func (d *Driver) findMetaByUID(uid string) (resourceMeta, string, bool, error) {
	if !uidRE.MatchString(uid) {
		return resourceMeta{}, "", false, fmt.Errorf("resource uid invalide: %q", uid)
	}
	matches, _ := filepath.Glob(filepath.Join(d.cfg.StateDir, "pods", "*", "*", "*", "resource.json"))
	sort.Strings(matches)
	for _, metaPath := range matches {
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		var meta resourceMeta
		if json.Unmarshal(raw, &meta) != nil {
			continue
		}
		if meta.UID == uid {
			if meta.ContainerName == "" {
				meta.ContainerName = namesFromMeta(meta).App
			}
			return meta, filepath.Dir(metaPath), true, nil
		}
	}
	legacyPath := filepath.Join(d.cfg.StateDir, "resources", uid, "resource.json")
	raw, err := os.ReadFile(legacyPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return resourceMeta{}, "", false, nil
		}
		return resourceMeta{}, "", false, err
	}
	var meta resourceMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return resourceMeta{}, "", false, err
	}
	if meta.UID == "" {
		meta.UID = uid
	}
	if meta.ContainerName == "" {
		meta.ContainerName = namesFromMeta(meta).App
	}
	return meta, filepath.Dir(legacyPath), true, nil
}

func (d *Driver) loadMeta(uid string) (resourceMeta, string, error) {
	meta, resDir, ok, err := d.findMetaByUID(uid)
	if err != nil {
		return resourceMeta{}, "", err
	}
	if !ok {
		legacy, legacyErr := d.legacyResourceDir(uid)
		if legacyErr != nil {
			return resourceMeta{}, "", legacyErr
		}
		return resourceMeta{}, legacy, os.ErrNotExist
	}
	return meta, resDir, nil
}

func writeFileMode(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (d *Driver) sidecarBinary() (string, error) {
	if configured := strings.TrimSpace(d.cfg.SidecarBin); configured != "" {
		return configured, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	sibling := filepath.Join(filepath.Dir(exe), "minicloud-sidecar")
	if st, statErr := os.Stat(sibling); statErr == nil && !st.IsDir() {
		return sibling, nil
	}
	return "", fmt.Errorf("binaire minicloud-sidecar introuvable à côté de %s", exe)
}

// tolerateRootlessVolumeError allows rootless workloads whose internal
// process runs as a subordinate UID (for example Euro-Office's `ds` user) to
// chown their persistent volumes without breaking subsequent reconciliation:
// the host app user cannot traverse such directories, but the container owns
// and uses them normally.
func tolerateRootlessVolumeError(rootless bool, err error) error {
	if err != nil && rootless && errors.Is(err, fs.ErrPermission) {
		return nil
	}
	return err
}

func chownTree(root string, uid, gid int) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chown(path, uid, gid)
	})
}

func selinuxEnabled() bool {
	_, err := os.Stat("/sys/fs/selinux/enforce")
	return err == nil
}

func sortedEnvLines(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+values[key])
	}
	return lines
}

var unprivilegedPortStartPath = "/proc/sys/net/ipv4/ip_unprivileged_port_start"

func (d *Driver) validateRootlessHostPorts(spec cloudruntime.ServiceSpec) error {
	if !d.rootless || !spec.HostNetwork || len(spec.Ports) == 0 {
		return nil
	}
	raw, err := os.ReadFile(unprivilegedPortStartPath)
	if err != nil {
		return fmt.Errorf("podman rootless: lecture de net.ipv4.ip_unprivileged_port_start impossible: %w", err)
	}
	threshold, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return fmt.Errorf("podman rootless: valeur invalide pour net.ipv4.ip_unprivileged_port_start: %q", strings.TrimSpace(string(raw)))
	}
	if threshold <= 0 {
		return nil
	}
	for _, port := range spec.Ports {
		hostPort := port.HostPort
		if hostPort == 0 {
			hostPort = port.ContainerPort
		}
		if hostPort > 0 && hostPort < threshold {
			return fmt.Errorf("podman rootless: port hôte privilégié %d requis (net.ipv4.ip_unprivileged_port_start=%d); utiliser des ports hauts ou une installation systemd rootful explicite", hostPort, threshold)
		}
	}
	return nil
}

// HostLoopbackHost implements cloudruntime.HostLoopbackProvider. Rootless
// workloads in isolated pasta pods reach the host loopback through this
// address; rootful pods use the loopback directly and need no translation.
func (d *Driver) HostLoopbackHost() string {
	if d.rootless {
		return cloudruntime.RootlessHostLoopbackAddr
	}
	return ""
}

func (d *Driver) PodHost(uid string) string {
	uid = strings.TrimSpace(uid)
	if !uidRE.MatchString(uid) {
		return ""
	}
	if meta, _, err := d.loadMeta(uid); err == nil && meta.PodName != "" {
		return meta.PodName
	}
	return podName(uid)
}

func (d *Driver) volumeOwnerFor(spec cloudruntime.ServiceSpec) account.Owner {
	if d.rootless {
		// Rootless keep-id maps the container UID back to the host app user;
		// chowning to the raw container UID would make the volume unwritable.
		return d.owner
	}
	raw := strings.TrimSpace(spec.VolumeOwner)
	if raw == "" {
		return d.owner
	}
	parts := strings.SplitN(raw, ":", 2)
	uid, _ := strconv.Atoi(parts[0])
	gid, _ := strconv.Atoi(parts[1])
	return account.Owner{User: parts[0], Group: parts[1], UID: uid, GID: gid}
}

// sidecarOwnerFor returns the host owner for a workload sidecar's non-secret
// files and persistent volumes. Rootless pods have a single keep-id mapping
// (validated by validateSidecarUsers), while rootful pods can honour a
// sidecar-specific numeric UID/GID.
func (d *Driver) sidecarOwnerFor(spec cloudruntime.ServiceSpec, sidecar cloudruntime.Sidecar) account.Owner {
	if d.rootless {
		return d.owner
	}
	appUID, appGID := parseUserSpec(spec.User, d.owner.UID, d.owner.GID)
	if strings.TrimSpace(sidecar.User) != "" {
		uid, gid := parseUserSpec(sidecar.User, appUID, appGID)
		return account.Owner{User: strconv.Itoa(uid), Group: strconv.Itoa(gid), UID: uid, GID: gid}
	}
	return d.volumeOwnerFor(spec)
}

func (d *Driver) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	if err := validateLocalSpec(spec); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if spec.HostLoopback && !d.rootless {
		return cloudruntime.ObservedState{}, fmt.Errorf("pod host loopback nécessite Podman rootless")
	}
	if err := d.validateRootlessHostPorts(spec); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	appUID, appGID := parseUserSpec(spec.User, d.owner.UID, d.owner.GID)
	if err := validateSidecarUsers(spec, d.rootless, appUID, appGID); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	names := deploymentNamesFor(spec)
	resDir := d.resourceDirFor(names)
	unitPath := filepath.Join(d.cfg.SystemdDir, names.Unit)
	oldMeta, oldResDir, found, err := d.findMetaByUID(spec.ResourceUID)
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if !found {
		legacyDir := filepath.Join(d.cfg.StateDir, "resources", spec.ResourceUID)
		if st, statErr := os.Stat(legacyDir); statErr == nil && st.IsDir() {
			// Legacy directory left without resource.json: still clean the
			// historical unit/pod and migrate preserved data to the readable
			// layout (or reuse it for legacy specs).
			found = true
			oldResDir = legacyDir
			oldMeta = resourceMeta{
				UID: spec.ResourceUID, Name: spec.Name, Image: spec.Image,
				Unit:          filepath.Join(d.cfg.SystemdDir, unitServiceName(spec.ResourceUID)),
				ContainerName: containerName(spec.ResourceUID), PodName: podName(spec.ResourceUID),
			}
		}
	}
	var oldSecretNames []string
	if found {
		oldSecretNames = oldMeta.SecretNames
		oldNames := namesFromMeta(oldMeta)
		oldUnitBase := oldNames.Unit
		if oldMeta.Unit != "" {
			oldUnitBase = filepath.Base(oldMeta.Unit)
		}
		needRename := oldResDir != resDir || oldNames.Base != names.Base || oldUnitBase != names.Unit || oldNames.Pod != names.Pod
		if needRename || oldMeta.Runtime != localRuntimeName {
			_, _ = d.systemctl(ctx, "disable", "--now", oldUnitBase)
			if oldMeta.Unit != "" && oldMeta.Unit != unitPath {
				_ = os.Remove(oldMeta.Unit)
			}
			if oldUnitBase != names.Unit {
				_ = os.Remove(filepath.Join(d.cfg.SystemdDir, oldUnitBase))
			}
			if oldNames.Pod != "" {
				_, _ = d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "pod", "rm", "-f", oldNames.Pod)
			}
			if oldNames.App != "" && oldNames.App != names.App {
				_, _ = d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "rm", "-f", oldNames.App)
			}
			if oldMeta.Runtime != localRuntimeName {
				for _, rel := range []string{"bundle", "rootfs", "run.sh"} {
					_ = os.RemoveAll(filepath.Join(oldResDir, filepath.FromSlash(rel)))
				}
			}
			if oldResDir != "" && oldResDir != resDir {
				oldDataRoot := filepath.Join(oldResDir, dataRootNameFor(oldNames))
				newDataRoot := filepath.Join(resDir, dataRootNameFor(names))
				if st, statErr := os.Stat(oldDataRoot); statErr == nil && st.IsDir() {
					if err := os.MkdirAll(filepath.Dir(newDataRoot), 0o700); err != nil {
						return cloudruntime.ObservedState{}, err
					}
					if _, newErr := os.Stat(newDataRoot); errors.Is(newErr, os.ErrNotExist) {
						if err := os.Rename(oldDataRoot, newDataRoot); err != nil {
							return cloudruntime.ObservedState{}, err
						}
					} else {
						entries, readErr := os.ReadDir(oldDataRoot)
						if readErr != nil {
							return cloudruntime.ObservedState{}, readErr
						}
						for _, entry := range entries {
							src := filepath.Join(oldDataRoot, entry.Name())
							dst := filepath.Join(newDataRoot, entry.Name())
							if _, statErr := os.Stat(dst); errors.Is(statErr, os.ErrNotExist) {
								if err := os.Rename(src, dst); err != nil {
									return cloudruntime.ObservedState{}, err
								}
							}
						}
					}
				}
				_ = os.RemoveAll(oldResDir)
			}
		}
	}
	dataDirName := dataRootNameFor(names)
	secretDir := filepath.Join(resDir, "secrets")
	filesDir := filepath.Join(resDir, "files")
	dataDir := filepath.Join(resDir, dataDirName)
	for _, dir := range []string{resDir, dataDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(dir, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	if err := os.RemoveAll(secretDir); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.MkdirAll(secretDir, 0o700); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.Chmod(secretDir, 0o700); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.Chown(secretDir, d.owner.UID, d.owner.GID); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	msiDir := ""
	if !spec.DisableIdentitySidecar {
		var err error
		msiDir, err = msipkg.EnsureCertDir(d.cfg.StateDir, spec.ResourceUID)
		if err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(msiDir, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := chownTree(msiDir, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	tlsEnabled := false
	if !spec.HostNetwork && !spec.NativeTLS {
		for _, p := range spec.Ports {
			if !p.NoTLS {
				tlsEnabled = true
				break
			}
		}
	}
	var tlsCertDir, tlsConfigPath string
	if tlsEnabled {
		req := pki.ServerLeafRequest(spec.ResourceUID, d.internalDomain)
		req.DNSNames = append(req.DNSNames, internalHostAliases(spec)...)
		if _, _, files, err := d.pki.EnsureLeaf("tls-"+spec.ResourceUID, req, time.Time{}); err != nil {
			return cloudruntime.ObservedState{}, err
		} else {
			tlsCertDir = files.Dir
			if err := chownTree(tlsCertDir, d.owner.UID, d.owner.GID); err != nil {
				return cloudruntime.ObservedState{}, err
			}
		}
		var mappings []tlssidecar.Listener
		for i, p := range spec.Ports {
			if p.NoTLS {
				continue
			}
			mappings = append(mappings, tlssidecar.Listener{
				Listen: fmt.Sprintf("0.0.0.0:%d", tlssidecar.DefaultFirstPort+i),
				Target: fmt.Sprintf("127.0.0.1:%d", p.ContainerPort),
			})
		}
		tlsCfgDir := filepath.Join(resDir, "tls")
		if err := os.MkdirAll(tlsCfgDir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(tlsCfgDir, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		rawCfg, err := json.MarshalIndent(tlssidecar.Config{Listeners: mappings}, "", "  ")
		if err != nil {
			return cloudruntime.ObservedState{}, err
		}
		rawCfg = append(rawCfg, '\n')
		tlsConfigPath = filepath.Join(tlsCfgDir, "config.json")
		if err := writeFileMode(tlsConfigPath, rawCfg, 0o644); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(tlsConfigPath, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	env := map[string]string{}
	for k, v := range spec.Env {
		env[k] = v
	}
	// Standard managed-identity discovery variables target the pod-local MSI
	// sidecar. They contain no secret; the identity certificate is mounted
	// only into the twin sidecar container. AZURE_POD_IDENTITY_AUTHORITY_HOST
	// is explicitly read by MSAL Python/TypeScript/Java/C# for their IMDS/VM
	// fallback source; it is therefore part of the compatibility contract and
	// is kept in addition to the neutral App Service/MSI variables.
	if !spec.DisableIdentitySidecar {
		env["IDENTITY_ENDPOINT"] = msipkg.SidecarAuthorityURL + "/msi/token"
		env["IDENTITY_HEADER"] = msipkg.SidecarIdentityHeader
		env["MSI_ENDPOINT"] = msipkg.SidecarAuthorityURL + "/msi/token"
		env["MSI_SECRET"] = msipkg.SidecarIdentityHeader
		env["AZURE_POD_IDENTITY_AUTHORITY_HOST"] = msipkg.SidecarAuthorityURL
	}
	// Shared internal CA trust bundle for every workload.
	trustPath := "/etc/minicloud/ca/trust-bundle.pem"
	env["SSL_CERT_FILE"] = trustPath
	env["REQUESTS_CA_BUNDLE"] = trustPath
	env["NODE_EXTRA_CA_CERTS"] = trustPath
	env["PGSSLROOTCERT"] = trustPath
	env["CURL_CA_BUNDLE"] = trustPath
	setEnvDefault := func(key, value string) {
		if value == "" {
			return
		}
		if _, exists := env[key]; !exists {
			env[key] = value
		}
	}
	setEnvDefault("MINICLOUD_CA_BUNDLE", trustPath)
	setEnvDefault("MINICLOUD_REGION", "local")
	setEnvDefault("MINICLOUD_URL", workloadControlPlaneURL(d.cfg.StateDir))
	setEnvDefault("MINICLOUD_TENANT_UID", strings.TrimSpace(spec.TenantUID))
	setEnvDefault("MINICLOUD_PROJECT_UID", strings.TrimSpace(spec.ProjectUID))
	setEnvDefault("MINICLOUD_SERVICE_CONNECTORS_FILE", "/run/minicloud/service-connectors.json")
	if len(spec.Ports) > 0 && spec.Ports[0].ContainerPort > 0 {
		setEnvDefault("PORT", strconv.Itoa(spec.Ports[0].ContainerPort))
	}
	envFile := filepath.Join(resDir, "env")
	envLines := sortedEnvLines(env)
	if len(envLines) == 0 {
		_ = os.Remove(envFile)
	} else {
		if err := writeFileMode(envFile, []byte(strings.Join(envLines, "\n")+"\n"), 0o600); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(envFile, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	plan := buildSecretPlan(names.SecretPrefix, spec)
	secretNames, err := d.applySecrets(ctx, resDir, spec.ResourceUID, plan, oldSecretNames)
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.RemoveAll(filesDir); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.Chown(filesDir, d.owner.UID, d.owner.GID); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	liveTLSContainerDir := ""
	liveTLSDir := ""
	if spec.NativeTLS && d.pki != nil {
		if dir, pathErr := d.pki.LeafPath("tls-" + spec.ResourceUID); pathErr == nil {
			if st, statErr := os.Stat(dir); statErr == nil && st.IsDir() {
				if cd := nativeTLSContainerDir(spec); cd != "" {
					liveTLSDir = dir
					liveTLSContainerDir = cd
				}
			}
		}
	}
	for i, f := range spec.Files {
		if f.Secret || isLiveTLSFile(liveTLSContainerDir, f.Path) {
			continue
		}
		mode := os.FileMode(f.Mode)
		if mode == 0 {
			mode = 0o644
		}
		src := filepath.Join(filesDir, strconv.Itoa(i))
		if err := writeFileMode(src, []byte(f.Content), mode); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(src, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	for _, sidecar := range spec.Sidecars {
		if len(sidecar.Files) == 0 {
			continue
		}
		hasPlainFiles := false
		for _, f := range sidecar.Files {
			if !f.Secret {
				hasPlainFiles = true
				break
			}
		}
		if !hasPlainFiles {
			continue
		}
		owner := d.sidecarOwnerFor(spec, sidecar)
		scDir := filepath.Join(filesDir, "sidecar-"+sidecar.Name)
		if err := os.MkdirAll(scDir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chmod(scDir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(scDir, owner.UID, owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		for i, f := range sidecar.Files {
			if f.Secret {
				// Secret sidecar files are delivered through the secret plan
				// and Podman secrets, never persisted under state files/.
				continue
			}
			mode := os.FileMode(f.Mode)
			if mode == 0 {
				mode = 0o644
			}
			src := filepath.Join(scDir, strconv.Itoa(i))
			if err := writeFileMode(src, []byte(f.Content), mode); err != nil {
				return cloudruntime.ObservedState{}, err
			}
			if err := os.Chown(src, owner.UID, owner.GID); err != nil {
				return cloudruntime.ObservedState{}, err
			}
		}
	}
	ensureVolume := func(name string, owner account.Owner) error {
		src := filepath.Join(dataDir, name)
		if err := tolerateRootlessVolumeError(d.rootless, os.MkdirAll(src, 0o700)); err != nil {
			return err
		}
		return tolerateRootlessVolumeError(d.rootless, account.EnsureOwned(src, owner))
	}
	volumeOwner := d.volumeOwnerFor(spec)
	for _, v := range spec.Volumes {
		if err := ensureVolume(v.Name, volumeOwner); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	for _, sidecar := range spec.Sidecars {
		owner := d.sidecarOwnerFor(spec, sidecar)
		for _, v := range sidecar.Volumes {
			if err := ensureVolume(v.Name, owner); err != nil {
				return cloudruntime.ObservedState{}, err
			}
		}
	}
	hostPorts := map[string]int{}
	for _, p := range spec.Ports {
		port := p.HostPort
		if port == 0 {
			port, err = d.ports.Allocate(spec.ResourceUID, p.Name)
			if err != nil {
				return cloudruntime.ObservedState{}, err
			}
		}
		hostPorts[p.Name] = port
	}
	// Projection wiring: a pod with file bindings gets a dedicated projection
	// directory (0700) written read-write by the secret-sync sidecar and a
	// read-only config JSON (0600, refs/paths/modes/identity URLs only). The
	// identity certificate directory is mounted only into the sidecar.
	hasProjection := len(spec.SecretBindings) > 0
	for _, sc := range spec.Sidecars {
		if len(sc.SecretBindings) > 0 {
			hasProjection = true
			break
		}
	}
	projectionDir := ""
	projectionConfigPath := ""
	projectionIdentityDir := ""
	if hasProjection {
		projectionDir = projectionDirFor(d.cfg.StateDir, spec.ResourceUID)
		if err := os.MkdirAll(projectionDir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chmod(projectionDir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(projectionDir, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		projectionIdentityDir = msiDir
		if projectionIdentityDir == "" {
			projectionIdentityDir, err = msipkg.EnsureCertDir(d.cfg.StateDir, spec.ResourceUID)
			if err != nil {
				return cloudruntime.ObservedState{}, err
			}
			if err := os.Chown(projectionIdentityDir, d.owner.UID, d.owner.GID); err != nil {
				return cloudruntime.ObservedState{}, err
			}
			if err := chownTree(projectionIdentityDir, d.owner.UID, d.owner.GID); err != nil {
				return cloudruntime.ObservedState{}, err
			}
		}
		raw, err := json.MarshalIndent(buildSecretSyncConfig(spec), "", "  ")
		if err != nil {
			return cloudruntime.ObservedState{}, err
		}
		projectionConfigPath = secretSyncConfigPathFor(d.cfg.StateDir, spec.ResourceUID)
		if err := writeFileMode(projectionConfigPath, append(raw, '\n'), 0o600); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(projectionConfigPath, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	sidecarBin := ""
	if !spec.DisableIdentitySidecar || len(spec.TCPTLSBridges) > 0 || tlsEnabled || strings.TrimSpace(spec.MountSidecarBinary) != "" || hasProjection {
		var sidecarErr error
		sidecarBin, sidecarErr = d.sidecarBinary()
		if sidecarErr != nil {
			return cloudruntime.ObservedState{}, sidecarErr
		}
	}
	authFilePath := ""
	if strings.TrimSpace(spec.ImagePullAuth) != "" {
		if !json.Valid([]byte(spec.ImagePullAuth)) || strings.ContainsRune(spec.ImagePullAuth, 0) {
			return cloudruntime.ObservedState{}, errors.New("authfile registry invalide")
		}
		authFilePath = filepath.Join(resDir, "auth.json")
		if err := writeFileMode(authFilePath, []byte(spec.ImagePullAuth), 0o600); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(authFilePath, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	} else {
		_ = os.Remove(filepath.Join(resDir, "auth.json"))
	}
	unitContent, err := renderUnit(unitConfig{
		PodmanBin: d.cfg.RuntimeBin, Spec: spec, Rootless: d.rootless, SELinux: selinuxEnabled(),
		UID: appUID, GID: appGID, OwnerUID: d.owner.UID, OwnerGID: d.owner.GID, HostPorts: hostPorts,
		EnvFile:  envFile,
		FilesDir: filesDir, DataDir: dataDir, MSIDir: msiDir, SidecarBinary: sidecarBin, TrustBundle: d.trustBundle,
		PodName: names.Pod, SidecarName: names.MSI, Secrets: plan,
		TLSEnabled: tlsEnabled, TLSConfigPath: tlsConfigPath, TLSCertDir: tlsCertDir,
		TLSName:    names.TLS,
		LiveTLSDir: liveTLSDir, LiveTLSDirIn: liveTLSContainerDir,
		ProjectionDir: projectionDir, SecretSyncName: names.SecretSync,
		SecretSyncConfigPath: projectionConfigPath, SecretSyncIdentityDir: projectionIdentityDir,
		AuthFile: authFilePath,
	})
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.MkdirAll(d.cfg.SystemdDir, 0o755); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := writeFileMode(unitPath, []byte(unitContent), 0o644); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	meta := resourceMeta{
		UID: spec.ResourceUID, Name: spec.Name, Image: spec.Image, Unit: unitPath,
		Ports: hostPorts, ContainerName: names.App, PodName: names.Pod,
		Legacy: names.Legacy, BaseName: names.Base, Slug: names.DirSlug, ServiceType: names.ServiceType,
		Tenant: names.Tenant, Service: names.Service, Instance: names.Instance,
		DataDirName: dataDirName, SecretNames: secretNames, Runtime: localRuntimeName,
	}
	metaRaw, _ := json.MarshalIndent(meta, "", "  ")
	metaPath := filepath.Join(resDir, "resource.json")
	if err := writeFileMode(metaPath, metaRaw, 0o600); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.Chown(metaPath, d.owner.UID, d.owner.GID); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if out, err := d.systemctl(ctx, "daemon-reload"); err != nil {
		return cloudruntime.ObservedState{}, fmt.Errorf("systemctl daemon-reload: %w: %s", err, strings.TrimSpace(string(out)))
	}
	unitBase := filepath.Base(unitPath)
	if spec.NoRestart {
		// Rotation apply: the unit and its secrets are already written; skip
		// the restart and let the rotation scheduler issue the single restart
		// after the projection/rotation is confirmed.
		return cloudruntime.ObservedState{Running: true, HostPorts: hostPorts, Unit: unitPath}, nil
	}
	activeOut, _ := d.systemctl(ctx, "is-active", unitBase)
	if strings.TrimSpace(string(activeOut)) == "active" {
		if out, err := d.systemctl(ctx, "restart", unitBase); err != nil {
			return cloudruntime.ObservedState{}, fmt.Errorf("systemctl restart: %w: %s", err, strings.TrimSpace(string(out)))
		}
	} else if out, err := d.systemctl(ctx, "enable", "--now", unitBase); err != nil {
		return cloudruntime.ObservedState{}, fmt.Errorf("systemctl enable: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return cloudruntime.ObservedState{Running: true, HostPorts: hostPorts, Unit: unitPath}, nil
}

func workloadControlPlaneURL(stateDir string) string {
	raw, err := os.ReadFile(filepath.Join(stateDir, "bootstrap.json"))
	if err == nil {
		var cfg struct {
			PublicURL string `json:"publicUrl"`
		}
		if json.Unmarshal(raw, &cfg) == nil && strings.TrimSpace(cfg.PublicURL) != "" {
			return strings.TrimSpace(cfg.PublicURL)
		}
	}
	return "https://localhost"
}

func (d *Driver) Observe(ctx context.Context, resourceUID string) (cloudruntime.ObservedState, error) {
	meta, _, err := d.loadMeta(resourceUID)
	if errors.Is(err, os.ErrNotExist) {
		return cloudruntime.ObservedState{Running: false}, nil
	}
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if meta.Runtime != localRuntimeName {
		return cloudruntime.ObservedState{Running: false, HostPorts: meta.Ports, Unit: meta.Unit}, nil
	}
	out, err := d.systemctl(ctx, "is-active", filepath.Base(meta.Unit))
	active := err == nil && strings.TrimSpace(string(out)) == "active"
	return cloudruntime.ObservedState{Running: active, HostPorts: meta.Ports, Unit: meta.Unit}, nil
}

// Restart restarts the systemd unit of an existing resource without applying a
// new specification (used by edge backup restore).
func (d *Driver) Restart(ctx context.Context, resourceUID string) error {
	meta, _, err := d.loadMeta(resourceUID)
	if err != nil {
		return err
	}
	names := namesFromMeta(meta)
	unit := strings.TrimSpace(meta.Unit)
	if unit == "" {
		unit = filepath.Join(d.cfg.SystemdDir, names.Unit)
	}
	if out, err := d.systemctl(ctx, "restart", filepath.Base(unit)); err != nil {
		return fmt.Errorf("systemctl restart: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (d *Driver) Delete(ctx context.Context, resourceUID string) error {
	meta, resDir, err := d.loadMeta(resourceUID)
	if errors.Is(err, os.ErrNotExist) {
		if _, statErr := os.Stat(resDir); os.IsNotExist(statErr) {
			return nil
		}
		meta = resourceMeta{UID: resourceUID, ContainerName: containerName(resourceUID)}
	} else if err != nil {
		return err
	}
	names := namesFromMeta(meta)
	serviceName := names.Unit
	unitPath := meta.Unit
	if unitPath == "" || filepath.Base(unitPath) != serviceName {
		unitPath = filepath.Join(d.cfg.SystemdDir, serviceName)
	}
	_, _ = d.systemctl(ctx, "disable", "--now", serviceName)
	if err := os.Remove(unitPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	_, _ = d.systemctl(ctx, "daemon-reload")
	_, _ = d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "pod", "rm", "-f", names.Pod)
	if certDir, cerr := msipkg.CertDir(d.cfg.StateDir, resourceUID); cerr == nil {
		_ = os.RemoveAll(certDir)
	}
	if d.pki != nil {
		_ = d.pki.RemoveLeaf("tls-" + resourceUID)
	}
	d.removeSecrets(ctx, resourceUID, meta.SecretNames)
	_ = d.ports.Release(resourceUID)
	// Remove the per-resource projection state: the secret-sync config JSON and
	// the dedicated projection directory. The pod removal above also stops the
	// secret-sync sidecar container.
	_ = os.RemoveAll(filepath.Join(d.cfg.StateDir, "runtime", resourceUID))
	return removeResourceStatePreservingData(resDir, dataRootNameFor(names))
}

// removeResourceStatePreservingData removes runtime metadata, units, secrets,
// and temporary files while preserving the persistent data directory. Volumes
// remain available for explicit operator cleanup or a later re-creation.
func removeResourceStatePreservingData(resDir, keepDir string) error {
	entries, err := os.ReadDir(resDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if keepDir == "" {
		keepDir = "data"
	}
	for _, entry := range entries {
		if entry.Name() == keepDir {
			continue
		}
		if err := os.RemoveAll(filepath.Join(resDir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (d *Driver) Logs(ctx context.Context, resourceUID string, lines int) ([]string, error) {
	meta, _, err := d.loadMeta(resourceUID)
	if err != nil {
		return nil, err
	}
	if lines <= 0 {
		lines = 100
	}
	container := meta.ContainerName
	if container == "" {
		container = containerName(resourceUID)
	}
	out, err := d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "logs", "--tail", strconv.Itoa(lines), container)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n"), nil
}

// Exec runs an explicit argv command inside a resource container using
// `podman exec -i` (never a shell). Environment values are passed to the
// runner out-of-band and referenced by key in argv, so secrets never appear
// in command arguments.
func (d *Driver) Exec(ctx context.Context, resourceUID string, command []string, env map[string]string, stdin []byte) ([]byte, error) {
	if _, err := d.legacyResourceDir(resourceUID); err != nil {
		return nil, err
	}
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return nil, errors.New("commande requise")
	}
	container := containerName(resourceUID)
	if meta, _, loadErr := d.loadMeta(resourceUID); loadErr == nil {
		container = namesFromMeta(meta).App
		if meta.ContainerName != "" {
			container = meta.ContainerName
		}
	} else if !errors.Is(loadErr, os.ErrNotExist) {
		return nil, loadErr
	}
	args := []string{"exec", "-i"}
	keys := make([]string, 0, len(env))
	for k := range env {
		if strings.TrimSpace(k) == "" || strings.ContainsAny(k, "=\x00") {
			return nil, fmt.Errorf("variable d'environnement invalide: %q", k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "--env", k)
	}
	args = append(args, container)
	args = append(args, command...)
	if runner, ok := d.cfg.Runner.(RunWithEnvRunner); ok {
		return runner.RunWithEnv(ctx, env, stdin, d.cfg.RuntimeBin, args...)
	}
	if len(env) > 0 || len(stdin) > 0 {
		return nil, errors.New("runner ne supporte pas stdin/environnement pour exec")
	}
	return d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, args...)
}
