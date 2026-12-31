package local

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

const (
	localRuntimeName = "local-systemd-podman"
	maxSecretNameLen = 200
	// secretProjectionMount is the in-container read-only mount point where the
	// secret-sync sidecar projects file-secret bindings for the workload.
	secretProjectionMount = cloudruntime.SecretProjectionMount
	// secretSyncConfigMount is the in-container read-only path of the
	// secret-sync sidecar configuration JSON (refs/paths/modes/identity URLs,
	// never a secret value).
	secretSyncConfigMount = "/run/minicloud/secret-sync/config.json"
)

// projectionDirFor returns the host directory that the secret-sync sidecar
// writes read-write and the workload mounts read-only. It is dedicated per
// resource and mode 0700.
func projectionDirFor(stateDir, uid string) string {
	return filepath.Join(stateDir, "runtime", uid, "secret-projection")
}

// secretSyncConfigPathFor returns the host path of the read-only secret-sync
// sidecar configuration JSON (mode 0600, no secret values).
func secretSyncConfigPathFor(stateDir, uid string) string {
	return filepath.Join(stateDir, "runtime", uid, "secret-sync.json")
}

var (
	uidRE        = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	uuidRE       = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	volumeNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	secretNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
)

type plannedSecret struct {
	Name   string
	Kind   string
	ID     string
	Value  string
	Target string
	Mode   os.FileMode
	Scope  string
}

func containerName(uid string) string             { return "minicloud-" + uid }
func sidecarName(uid string) string               { return "minicloud-" + uid + "-msi" }
func tlsSidecarName(uid string) string            { return "minicloud-" + uid + "-tls" }
func workloadSidecarName(uid, name string) string { return "minicloud-" + uid + "-" + name }
func tlsBridgeName(uid, name string) string       { return "minicloud-" + uid + "-bridge-" + name }
func podName(uid string) string                   { return "minicloud-" + uid + "-pod" }
func unitServiceName(uid string) string           { return "minicloud-" + uid + ".service" }

// deploymentNames is the readable, tenant- and service-aware naming scheme for
// pods, containers, systemd units and volume directories. Specs without
// deployment metadata keep the legacy UUID-only naming for compatibility.
type deploymentNames struct {
	Legacy       bool
	UID          string
	Base         string
	Pod          string
	Infra        string
	App          string
	MSI          string
	TLS          string
	SecretSync   string
	Unit         string
	DirSlug      string
	ServiceType  string
	Tenant       string
	Service      string
	Instance     string
	SecretPrefix string
}

func sanitizeSegment(value string, max int) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_'
		if ok {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-_")
	if max > 0 && len(out) > max {
		out = strings.TrimRight(out[:max], "-_")
	}
	return out
}

func shortResourceID(uid string) string {
	uid = strings.TrimSpace(uid)
	if uuidRE.MatchString(uid) {
		return strings.ToLower(uid[:8])
	}
	sum := sha256.Sum256([]byte(uid))
	return hex.EncodeToString(sum[:4])
}

func deploymentNamesFor(spec cloudruntime.ServiceSpec) deploymentNames {
	uid := strings.TrimSpace(spec.ResourceUID)
	if strings.TrimSpace(spec.ServiceType) == "" && strings.TrimSpace(spec.Tenant) == "" && strings.TrimSpace(spec.Service) == "" {
		base := "minicloud-" + uid
		return deploymentNames{
			Legacy: true, UID: uid, Base: base, App: base, Pod: base + "-pod", Infra: base + "-infra",
			MSI: base + "-msi", TLS: base + "-tls", SecretSync: base + "-secret-sync", Unit: base + ".service", SecretPrefix: uid,
		}
	}
	serviceType := sanitizeSegment(spec.ServiceType, 12)
	if serviceType == "" {
		serviceType = "paas"
	}
	tenant := sanitizeSegment(spec.Tenant, 24)
	if tenant == "" {
		tenant = "default"
	}
	service := sanitizeSegment(spec.Service, 24)
	if service == "" {
		service = "workload"
	}
	instance := sanitizeSegment(spec.Instance, 24)
	if instance == "" {
		instance = sanitizeSegment(spec.Name, 24)
	}
	if instance == service {
		instance = ""
	}
	short := shortResourceID(uid)
	slugParts := []string{service}
	if instance != "" {
		slugParts = append(slugParts, instance)
	}
	slugParts = append(slugParts, short)
	slug := strings.Join(slugParts, "-")
	base := "minicloud-" + serviceType + "-" + tenant + "-" + slug
	return deploymentNames{
		UID: uid, Base: base, App: base, Pod: base + "-pod", Infra: base + "-infra", MSI: base + "-msi",
		TLS: base + "-tls", SecretSync: base + "-secret-sync", Unit: base + ".service", DirSlug: slug,
		ServiceType: serviceType, Tenant: tenant, Service: service, Instance: instance,
		SecretPrefix: base,
	}
}

func (n deploymentNames) workloadSidecar(name string) string {
	return n.Base + "-" + sanitizeSegment(name, 24)
}

func (n deploymentNames) bridgeName(name string) string {
	return n.Base + "-bridge-" + sanitizeSegment(name, 24)
}

func deploymentLabels(names deploymentNames, uid, role string) []string {
	labels := []string{
		"--label", "minicloud.resource=" + uid,
		"--label", "minicloud.role=" + role,
	}
	if !names.Legacy {
		labels = append(labels,
			"--label", "minicloud.deployment="+names.Base,
			"--label", "minicloud.tenant="+names.Tenant,
			"--label", "minicloud.service.type="+names.ServiceType,
			"--label", "minicloud.service="+names.Service,
		)
		if names.Instance != "" {
			labels = append(labels, "--label", "minicloud.instance="+names.Instance)
		}
	}
	return labels
}

func secretName(uid, kind, id string) string {
	prefix := uid
	if !strings.HasPrefix(prefix, "minicloud-") {
		prefix = "minicloud-" + prefix
	}
	candidate := prefix + "-" + kind + "-" + id
	if len(candidate) <= maxSecretNameLen && secretNameRE.MatchString(candidate) {
		return candidate
	}
	sum := sha256.Sum256([]byte(uid + "\x00" + kind + "\x00" + id))
	return "minicloud-" + hex.EncodeToString(sum[:8])
}

func parseUserSpec(spec string, defaultUID, defaultGID int) (int, int) {
	uid, gid := defaultUID, defaultGID
	if strings.TrimSpace(spec) == "" {
		return uid, gid
	}
	parts := strings.SplitN(spec, ":", 2)
	if v, err := strconv.Atoi(parts[0]); err == nil && v >= 0 {
		uid = v
	}
	if len(parts) == 2 {
		if v, err := strconv.Atoi(parts[1]); err == nil && v >= 0 {
			gid = v
		}
	} else {
		gid = uid
	}
	return uid, gid
}

func validateAbsolutePath(field, path string) error {
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("%s doit être un chemin absolu: %q", field, path)
	}
	if strings.Contains(path, "..") {
		return fmt.Errorf("%s contient ..: %q", field, path)
	}
	if strings.ContainsAny(path, "\r\n\x00") {
		return fmt.Errorf("%s contient un caractère interdit: %q", field, path)
	}
	return nil
}

func validateMountTarget(field, path string) error {
	if err := validateAbsolutePath(field, path); err != nil {
		return err
	}
	if strings.ContainsAny(path, ":,") {
		return fmt.Errorf("%s contient un séparateur interdit (':' ou ','): %q", field, path)
	}
	return nil
}

// validateSidecarUsers keeps sidecar UID/GID choices compatible with the pod
// user namespace. Rootless pods use a single keep-id mapping for the
// application account, so a sidecar with another UID/GID could not access its
// volumes or bind-mounted files owned by that mapping. Container root (0:0)
// remains supported because official images such as Snikket start as root and
// drop privileges inside the rootless user namespace.
func validateSidecarUsers(spec cloudruntime.ServiceSpec, rootless bool, appUID, appGID int) error {
	if !rootless {
		return nil
	}
	for _, sidecar := range spec.Sidecars {
		raw := strings.TrimSpace(sidecar.User)
		if raw == "" {
			continue
		}
		uid, gid := parseUserSpec(raw, appUID, appGID)
		if uid == 0 && gid == 0 {
			continue
		}
		if uid != appUID || gid != appGID {
			return fmt.Errorf("sidecar %s: utilisateur %q incompatible avec le pod rootless keep-id (uid:gid attendu %d:%d)", sidecar.Name, raw, appUID, appGID)
		}
	}
	return nil
}

func validateLocalSpec(spec cloudruntime.ServiceSpec) error {
	if err := cloudruntime.ValidateServiceSpec(spec); err != nil {
		return err
	}
	if !uidRE.MatchString(spec.ResourceUID) {
		return fmt.Errorf("resource uid invalide: %q", spec.ResourceUID)
	}
	if spec.WorkingDir != "" {
		if err := validateAbsolutePath("working dir", spec.WorkingDir); err != nil {
			return err
		}
	}
	if spec.MountSidecarBinary != "" {
		if err := validateMountTarget("chemin binaire sidecar", spec.MountSidecarBinary); err != nil {
			return err
		}
	}
	for _, f := range spec.Files {
		if err := validateMountTarget("chemin de fichier", f.Path); err != nil {
			return err
		}
		if f.Secret {
			return fmt.Errorf("fichier secret %q: les secrets fichiers doivent passer par SecretBinding (projection secret-sync), pas FileMount.Secret", f.Path)
		}
	}
	validateVolumes := func(volumes []cloudruntime.Volume) error {
		for _, v := range volumes {
			if !volumeNameRE.MatchString(v.Name) || v.Name == "." || v.Name == ".." {
				return fmt.Errorf("nom de volume invalide: %q", v.Name)
			}
			if err := validateMountTarget("chemin de volume", v.ContainerPath); err != nil {
				return err
			}
		}
		return nil
	}
	if err := validateVolumes(spec.Volumes); err != nil {
		return err
	}
	for _, sidecar := range spec.Sidecars {
		if err := validateVolumes(sidecar.Volumes); err != nil {
			return fmt.Errorf("sidecar %s: %w", sidecar.Name, err)
		}
		for _, f := range sidecar.Files {
			if err := validateMountTarget("chemin de fichier sidecar", f.Path); err != nil {
				return fmt.Errorf("sidecar %s: %w", sidecar.Name, err)
			}
			if f.Secret {
				return fmt.Errorf("sidecar %s: fichier secret %q: les secrets fichiers doivent passer par SecretBinding (projection secret-sync), pas FileMount.Secret", sidecar.Name, f.Path)
			}
		}
	}
	for _, p := range spec.Ports {
		if p.ContainerPort <= 0 {
			return fmt.Errorf("port conteneur invalide: %d", p.ContainerPort)
		}
		proto := strings.ToLower(strings.TrimSpace(p.Protocol))
		if proto != "" && proto != "tcp" && proto != "udp" && proto != "sctp" {
			return fmt.Errorf("protocole invalide: %q", p.Protocol)
		}
	}
	for _, cap := range spec.Capabilities {
		if strings.TrimSpace(cap) == "" || strings.ContainsAny(cap, " \t\r\n\x00") {
			return fmt.Errorf("capacité invalide: %q", cap)
		}
	}
	// A pod with projected file bindings must carry a complete secret-sync
	// identity/endpoints; failing here (instead of at the pod's ExecStartPre)
	// makes a provider omission a clear plan/apply error.
	if hasProjectionBindings(spec) {
		if spec.SecretProjection == nil {
			return fmt.Errorf("ressource %s: des SecretBindings sont déclarés mais SecretProjection est absent (identité/endpoints de projection requis)", spec.ResourceUID)
		}
		proj := spec.SecretProjection
		if strings.TrimSpace(proj.TokenURL) == "" || strings.TrimSpace(proj.VaultURL) == "" || strings.TrimSpace(proj.ClientID) == "" {
			return fmt.Errorf("ressource %s: SecretProjection incomplet (tokenUrl/vaultUrl/clientId requis)", spec.ResourceUID)
		}
	}
	return nil
}

// hasProjectionBindings reports whether a spec declares any projected file
// binding on the application container or a sidecar.
func hasProjectionBindings(spec cloudruntime.ServiceSpec) bool {
	if len(spec.SecretBindings) > 0 {
		return true
	}
	for _, sc := range spec.Sidecars {
		if len(sc.SecretBindings) > 0 {
			return true
		}
	}
	return false
}

func buildSecretPlan(uid string, spec cloudruntime.ServiceSpec) []plannedSecret {
	keys := make([]string, 0, len(spec.SecretEnv))
	for key := range spec.SecretEnv {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	plan := make([]plannedSecret, 0, len(keys))
	for _, key := range keys {
		plan = append(plan, plannedSecret{
			Name: secretName(uid, "env", key), Kind: "env", ID: key,
			Value: spec.SecretEnv[key], Target: key, Scope: "app",
		})
	}
	// File secrets are no longer delivered as Podman secrets: every projected
	// file secret must be declared as a SecretBinding and written by the
	// secret-sync sidecar. Only env-only secrets (Podman type=env) remain here.
	for _, sidecar := range spec.Sidecars {
		sidecarKeys := make([]string, 0, len(sidecar.SecretEnv))
		for key := range sidecar.SecretEnv {
			sidecarKeys = append(sidecarKeys, key)
		}
		sort.Strings(sidecarKeys)
		for _, key := range sidecarKeys {
			plan = append(plan, plannedSecret{
				Name: secretName(uid, "sidecar-"+sidecar.Name+"-env", key), Kind: "env", ID: key,
				Value: sidecar.SecretEnv[key], Target: key, Scope: "sidecar:" + sidecar.Name,
			})
		}
	}
	return plan
}

func nativeTLSContainerDir(spec cloudruntime.ServiceSpec) string {
	for _, f := range spec.Files {
		switch {
		case strings.HasPrefix(f.Path, "/etc/minicloud/pg/tls/"):
			return "/etc/minicloud/pg/tls"
		case strings.HasPrefix(f.Path, "/etc/minicloud/mysql/tls/"):
			return "/etc/minicloud/mysql/tls"
		}
	}
	return ""
}

func isLiveTLSFile(containerDir, path string) bool {
	return containerDir != "" && strings.HasPrefix(path, containerDir+"/")
}

func internalHostAliases(spec cloudruntime.ServiceSpec) []string {
	var hosts []string
	for _, raw := range strings.Split(spec.Env["MINICLOUD_INTERNAL_HOST"], ",") {
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		if host == "" || len(host) > 253 {
			continue
		}
		valid := true
		for _, label := range strings.Split(host, ".") {
			if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				valid = false
				break
			}
			for _, r := range label {
				if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
					valid = false
					break
				}
			}
			if !valid {
				break
			}
		}
		if valid {
			hosts = append(hosts, host)
		}
	}
	sort.Strings(hosts)
	out := hosts[:0]
	for _, h := range hosts {
		if len(out) == 0 || out[len(out)-1] != h {
			out = append(out, h)
		}
	}
	return out
}
