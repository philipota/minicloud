// Package k3s implements the Kubernetes/k3s runtime backend. It reconciles
// each MiniCloud resource as a Deployment pod containing the application and
// the same MSI and TLS sidecars as the local Podman runtime.
package k3s

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	msipkg "github.com/philipota/minicloud/internal/msi"
	"github.com/philipota/minicloud/internal/pki"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/runtime/local"
	"github.com/philipota/minicloud/internal/tlssidecar"
)

type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type RunWithEnvRunner interface {
	RunWithEnv(ctx context.Context, env map[string]string, stdin []byte, name string, args ...string) ([]byte, error)
}

type Config struct {
	StateDir                 string
	Namespace                string
	KubectlBin               string
	Kubeconfig               string
	OwnerUID                 int
	OwnerGID                 int
	InternalDomain           string
	AllowedIngressNamespaces []string
	Runner                   Runner
}

type Driver struct {
	cfg   Config
	pki   *pki.Manager
	ports *local.PortAllocator
}

func New(cfg Config) (*Driver, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("state dir required")
	}
	if strings.TrimSpace(cfg.Namespace) == "" {
		cfg.Namespace = "minicloud"
	}
	if strings.TrimSpace(cfg.KubectlBin) == "" {
		cfg.KubectlBin = "kubectl"
	}
	if strings.TrimSpace(cfg.InternalDomain) == "" {
		cfg.InternalDomain = "home.lab"
	}
	if cfg.Runner == nil {
		return nil, errors.New("runner requis pour le runtime k3s")
	}
	m, err := pki.NewManager(cfg.StateDir)
	if err != nil {
		return nil, err
	}
	if err := m.Ensure(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(cfg.StateDir, "resources"), 0o700); err != nil {
		return nil, err
	}
	return &Driver{cfg: cfg, pki: m, ports: local.NewPortAllocator(filepath.Join(cfg.StateDir, "ports.json"))}, nil
}

func (d *Driver) kubeArgs(args ...string) []string {
	out := []string{}
	if strings.TrimSpace(d.cfg.Kubeconfig) != "" {
		out = append(out, "--kubeconfig", d.cfg.Kubeconfig)
	}
	return append(out, args...)
}

func (d *Driver) resourceDir(uid string) string {
	return filepath.Join(d.cfg.StateDir, "resources", uid)
}

func (d *Driver) resourceName(uid string) string {
	name := strings.ToLower(uid)
	if len(name) > 63 {
		name = name[:63]
	}
	return "minicloud-" + name
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func envList(values map[string]string) []map[string]any {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	// deterministic order
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, map[string]any{"name": k, "value": values[k]})
	}
	return out
}

func secretEnvList(values map[string]string, secretName string) []map[string]any {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, map[string]any{"name": k, "valueFrom": map[string]any{"secretKeyRef": map[string]any{"name": secretName, "key": k}}})
	}
	return out
}

func (d *Driver) Apply(ctx context.Context, spec cloudruntime.ServiceSpec) error {
	resDir := d.resourceDir(spec.ResourceUID)
	dataDir := filepath.Join(resDir, "data")
	filesDir := filepath.Join(resDir, "files")
	secretFilesDir := filepath.Join(resDir, "secretfiles")
	for _, dir := range []string{resDir, dataDir, filesDir, secretFilesDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	mounts := []map[string]any{}
	appMounts := []map[string]any{}
	pvcItems := []any{}
	liveTLSContainerDir := nativeTLSContainerDir(spec)
	liveTLSHostDir := ""
	if spec.NativeTLS {
		if dir, pathErr := d.pki.LeafPath("tls-" + spec.ResourceUID); pathErr == nil {
			if st, statErr := os.Stat(dir); statErr == nil && st.IsDir() {
				liveTLSHostDir = dir
			}
		}
	}
	volIdx := 0
	for i, f := range spec.Files {
		if isLiveTLSFile(liveTLSContainerDir, f.Path) {
			continue
		}
		if f.Secret {
			src := filepath.Join(secretFilesDir, strconv.Itoa(i))
			mode := os.FileMode(f.Mode)
			if mode == 0 {
				mode = 0o600
			}
			if err := writeAtomic(src, []byte(f.Content), mode); err != nil {
				return err
			}
			name := fmt.Sprintf("secretfile-%d", volIdx)
			volIdx++
			mounts = append(mounts, map[string]any{"name": name, "hostPath": map[string]any{"path": src, "type": "File"}})
			appMounts = append(appMounts, map[string]any{"name": name, "mountPath": f.Path, "readOnly": true})
		} else {
			src := filepath.Join(filesDir, strconv.Itoa(i))
			mode := os.FileMode(f.Mode)
			if mode == 0 {
				mode = 0o644
			}
			if err := writeAtomic(src, []byte(f.Content), mode); err != nil {
				return err
			}
			name := fmt.Sprintf("file-%d", volIdx)
			volIdx++
			mounts = append(mounts, map[string]any{"name": name, "hostPath": map[string]any{"path": src, "type": "File"}})
			appMounts = append(appMounts, map[string]any{"name": name, "mountPath": f.Path, "readOnly": true})
		}
	}
	if liveTLSHostDir != "" && liveTLSContainerDir != "" {
		mounts = append(mounts, map[string]any{"name": "native-tls", "hostPath": map[string]any{"path": liveTLSHostDir, "type": "Directory"}})
		appMounts = append(appMounts, map[string]any{"name": "native-tls", "mountPath": liveTLSContainerDir, "readOnly": true})
	}
	for i, v := range spec.Volumes {
		src := filepath.Join(dataDir, v.Name)
		if err := os.MkdirAll(src, 0o700); err != nil {
			return err
		}
		name := fmt.Sprintf("data-%d", i)
		claimName := d.volumeClaimName(spec.ResourceUID, v.Name)
		pvcItems = append(pvcItems, map[string]any{
			"apiVersion": "v1", "kind": "PersistentVolumeClaim",
			"metadata": map[string]any{"name": claimName, "namespace": d.cfg.Namespace, "labels": map[string]any{"minicloud.resource": spec.ResourceUID}},
			"spec": map[string]any{
				"accessModes": []string{"ReadWriteOnce"},
				"resources":   map[string]any{"requests": map[string]any{"storage": "1Gi"}},
			},
		})
		mounts = append(mounts, map[string]any{"name": name, "persistentVolumeClaim": map[string]any{"claimName": claimName}})
		appMounts = append(appMounts, map[string]any{"name": name, "mountPath": v.ContainerPath})
	}
	trust := d.pki.TrustBundlePath()
	mounts = append(mounts, map[string]any{"name": "trust-bundle", "hostPath": map[string]any{"path": trust, "type": "File"}})
	appMounts = append(appMounts, map[string]any{"name": "trust-bundle", "mountPath": "/etc/minicloud/ca/trust-bundle.pem", "readOnly": true})

	tlsEnabled := !spec.HostNetwork && !spec.NativeTLS && len(spec.Ports) > 0
	env := map[string]string{}
	for k, v := range spec.Env {
		env[k] = v
	}
	// AZURE_POD_IDENTITY_AUTHORITY_HOST is explicitly read by MSAL
	// Python/TypeScript/Java/C# for the IMDS/VM fallback source.
	env["AZURE_POD_IDENTITY_AUTHORITY_HOST"] = msipkg.SidecarAuthorityURL
	env["IDENTITY_ENDPOINT"] = msipkg.SidecarAuthorityURL + "/msi/token"
	env["IDENTITY_HEADER"] = msipkg.SidecarIdentityHeader
	env["MSI_ENDPOINT"] = msipkg.SidecarAuthorityURL + "/msi/token"
	env["MSI_SECRET"] = msipkg.SidecarIdentityHeader
	env["SSL_CERT_FILE"] = "/etc/minicloud/ca/trust-bundle.pem"
	env["REQUESTS_CA_BUNDLE"] = "/etc/minicloud/ca/trust-bundle.pem"
	env["NODE_EXTRA_CA_CERTS"] = "/etc/minicloud/ca/trust-bundle.pem"
	env["PGSSLROOTCERT"] = "/etc/minicloud/ca/trust-bundle.pem"
	env["CURL_CA_BUNDLE"] = "/etc/minicloud/ca/trust-bundle.pem"
	if spec.WorkingDir != "" {
		env["MINICLOUD_WORKING_DIR"] = spec.WorkingDir
	}

	secretName := d.resourceName(spec.ResourceUID) + "-secrets"
	items := []any{}
	secretData := map[string]string{}
	for k, v := range spec.SecretEnv {
		secretData[k] = v
	}
	secret := map[string]any{
		"apiVersion": "v1", "kind": "Secret", "type": "Opaque",
		"metadata":   map[string]any{"name": secretName, "namespace": d.cfg.Namespace, "labels": map[string]any{"minicloud.resource": spec.ResourceUID}},
		"stringData": secretData,
	}
	items = append(items, secret)

	// TLS leaf and sidecar config.
	msiDir, err := msipkg.EnsureCertDir(d.cfg.StateDir, spec.ResourceUID)
	if err != nil {
		return err
	}
	mounts = append(mounts, map[string]any{"name": "msi-cert", "hostPath": map[string]any{"path": msiDir, "type": "DirectoryOrCreate"}})
	msiBin := agentBinary("MINICLOUD_MSI_AGENT_BIN", "minicloud-msi-agent")
	containers := []any{}
	sidecarSecurity := map[string]any{"runAsUser": int64(d.cfg.OwnerUID), "runAsGroup": int64(d.cfg.OwnerGID), "allowPrivilegeEscalation": false, "capabilities": map[string]any{"drop": []string{"ALL"}}}
	msiMounts := []map[string]any{
		{"name": "msi-cert", "mountPath": msipkg.CertMountDir, "readOnly": true},
		{"name": "msi-bin", "mountPath": msipkg.SidecarBinaryPath, "readOnly": true},
	}
	mounts = append(mounts, map[string]any{"name": "msi-bin", "hostPath": map[string]any{"path": msiBin, "type": "File"}})
	containers = append(containers, map[string]any{
		"name": "msi-sidecar", "image": spec.Image, "imagePullPolicy": "IfNotPresent",
		"command": []string{msipkg.SidecarBinaryPath, "msi-sidecar"},
		"env": []map[string]any{
			{"name": "MSI_CONFIG_FILE", "value": msipkg.CertMountDir + "/config.json"},
			{"name": "MSI_IDENTITY_HEADER", "value": msipkg.SidecarIdentityHeader},
		},
		"volumeMounts": msiMounts, "securityContext": sidecarSecurity,
		"resources": map[string]any{"limits": map[string]any{"memory": "64Mi", "cpu": "50m"}},
	})
	if tlsEnabled {
		req := pki.ServerLeafRequest(spec.ResourceUID, d.cfg.InternalDomain)
		if host := internalHostFromSpec(spec); host != "" {
			req.DNSNames = append(req.DNSNames, host)
		}
		if _, _, files, err := d.pki.EnsureLeaf("tls-"+spec.ResourceUID, req, time.Time{}); err != nil {
			return err
		} else {
			tlsDir := files.Dir
			mounts = append(mounts, map[string]any{"name": "tls-cert", "hostPath": map[string]any{"path": tlsDir, "type": "DirectoryOrCreate"}})
			var mappings []tlssidecar.Listener
			for i, p := range spec.Ports {
				mappings = append(mappings, tlssidecar.Listener{Listen: fmt.Sprintf("0.0.0.0:%d", tlssidecar.DefaultFirstPort+i), Target: fmt.Sprintf("127.0.0.1:%d", p.ContainerPort)})
			}
			cfgDir := filepath.Join(resDir, "tls")
			rawCfg, _ := json.MarshalIndent(tlssidecar.Config{Listeners: mappings}, "", "  ")
			tlsCfgPath := filepath.Join(cfgDir, "config.json")
			if err := writeAtomic(tlsCfgPath, append(rawCfg, '\n'), 0o644); err != nil {
				return err
			}
			mounts = append(mounts, map[string]any{"name": "tls-config", "hostPath": map[string]any{"path": tlsCfgPath, "type": "File"}})
			tlsBin := agentBinary("MINICLOUD_TLS_PROXY_BIN", "minicloud-tls-proxy")
			mounts = append(mounts, map[string]any{"name": "tls-bin", "hostPath": map[string]any{"path": tlsBin, "type": "File"}})
			ports := []map[string]any{}
			for i, p := range spec.Ports {
				hp := specPortsHostPort(p)
				ports = append(ports, map[string]any{"name": fmt.Sprintf("tls-%d", i), "containerPort": tlssidecar.DefaultFirstPort + i, "hostPort": hp, "protocol": strings.ToUpper(firstNonEmpty(p.Protocol, "tcp"))})
			}
			containers = append(containers, map[string]any{
				"name": "tls-sidecar", "image": spec.Image, "imagePullPolicy": "IfNotPresent",
				"command": []string{tlssidecar.BinaryPath, "tls-proxy"},
				"env":     []map[string]any{{"name": "TLS_PROXY_CONFIG", "value": "/run/minicloud/tls/config.json"}},
				"ports":   ports,
				"volumeMounts": []map[string]any{
					{"name": "tls-cert", "mountPath": "/run/minicloud/tls/certs", "readOnly": true},
					{"name": "tls-config", "mountPath": "/run/minicloud/tls/config.json", "readOnly": true},
					{"name": "tls-bin", "mountPath": tlssidecar.BinaryPath, "readOnly": true},
				},
				"securityContext": sidecarSecurity,
				"resources":       map[string]any{"limits": map[string]any{"memory": "64Mi", "cpu": "50m"}},
			})
		}
	}

	appEnv := envList(env)
	appEnv = append(appEnv, secretEnvList(spec.SecretEnv, secretName)...)
	appContainer := map[string]any{
		"name": "app", "image": spec.Image, "imagePullPolicy": "IfNotPresent",
		"env": appEnv, "volumeMounts": appMounts,
		"workingDir": spec.WorkingDir,
		"securityContext": map[string]any{
			"runAsUser": int64(d.cfg.OwnerUID), "runAsGroup": int64(d.cfg.OwnerGID),
			"allowPrivilegeEscalation": false,
			"capabilities":             map[string]any{"drop": []string{"ALL"}, "add": spec.Capabilities},
		},
	}
	if len(spec.Command) > 0 {
		appContainer["command"] = spec.Command
	}
	if len(spec.Args) > 0 {
		appContainer["args"] = spec.Args
	}
	if spec.MemoryMB > 0 || spec.CPUMillicores > 0 {
		limits := map[string]any{}
		if spec.MemoryMB > 0 {
			limits["memory"] = fmt.Sprintf("%dMi", spec.MemoryMB)
		}
		if spec.CPUMillicores > 0 {
			limits["cpu"] = fmt.Sprintf("%dm", spec.CPUMillicores)
		}
		appContainer["resources"] = map[string]any{"limits": limits}
	}
	if !tlsEnabled {
		ports := []map[string]any{}
		for i, p := range spec.Ports {
			hp := specPortsHostPort(p)
			entry := map[string]any{"name": fmt.Sprintf("port-%d", i), "containerPort": p.ContainerPort, "protocol": strings.ToUpper(firstNonEmpty(p.Protocol, "tcp"))}
			if !spec.HostNetwork && hp > 0 {
				entry["hostPort"] = hp
			}
			ports = append(ports, entry)
		}
		if len(ports) > 0 {
			appContainer["ports"] = ports
		}
	}
	appContainerList := []any{appContainer}
	containers = append(appContainerList, containers...)
	podSpec := map[string]any{
		"containers":  containers,
		"volumes":     mounts,
		"hostNetwork": spec.HostNetwork,
	}
	if spec.HostNetwork {
		podSpec["dnsPolicy"] = "ClusterFirstWithHostNet"
	}
	internalHost := internalHostFromSpec(spec)
	serviceName := d.resourceName(spec.ResourceUID)
	servicePorts := []map[string]any{}
	usedServicePorts := map[int]bool{}
	for i, p := range spec.Ports {
		if usedServicePorts[p.ContainerPort] {
			continue
		}
		usedServicePorts[p.ContainerPort] = true
		target := p.ContainerPort
		if tlsEnabled {
			target = tlssidecar.DefaultFirstPort + i
		}
		servicePorts = append(servicePorts, map[string]any{
			"name": fmt.Sprintf("port-%d", i), "port": p.ContainerPort, "targetPort": target,
			"protocol": strings.ToUpper(firstNonEmpty(p.Protocol, "tcp")),
		})
	}
	if internalHost != "" {
		for i, p := range spec.Ports {
			hp := specPortsHostPort(p)
			if hp <= 0 || usedServicePorts[hp] {
				continue
			}
			usedServicePorts[hp] = true
			target := p.ContainerPort
			if tlsEnabled {
				target = tlssidecar.DefaultFirstPort + i
			}
			servicePorts = append(servicePorts, map[string]any{
				"name": fmt.Sprintf("internal-%d", i), "port": hp, "targetPort": target,
				"protocol": strings.ToUpper(firstNonEmpty(p.Protocol, "tcp")),
			})
		}
	}
	var serviceItem map[string]any
	if len(servicePorts) > 0 {
		serviceMeta := map[string]any{"name": serviceName, "namespace": d.cfg.Namespace, "labels": map[string]any{"minicloud.resource": spec.ResourceUID, "minicloud.name": dnsLabel(spec.Name)}}
		if internalHost != "" {
			serviceMeta["annotations"] = map[string]any{"minicloud.internal-host": internalHost}
		}
		serviceItem = map[string]any{
			"apiVersion": "v1", "kind": "Service",
			"metadata": serviceMeta,
			"spec":     map[string]any{"type": "ClusterIP", "selector": map[string]any{"minicloud.resource": spec.ResourceUID}, "ports": servicePorts},
		}
		if internalHost != "" {
			// Publish the Service first so the pod can get an internal DNS alias
			// pointing at its ClusterIP rather than loopback.
			prelim := map[string]any{"apiVersion": "v1", "kind": "List", "items": []any{serviceItem}}
			if rawPrelim, err := json.Marshal(prelim); err == nil && d.kubectlApply(ctx, rawPrelim) == nil {
				if out, err := d.cfg.Runner.Run(ctx, d.cfg.KubectlBin, d.kubeArgs("get", "service", serviceName, "-n", d.cfg.Namespace, "-o", "jsonpath={.spec.clusterIP}")...); err == nil {
					ip := strings.TrimSpace(string(out))
					if net.ParseIP(ip) != nil {
						podSpec["hostAliases"] = []any{map[string]any{"ip": ip, "hostnames": []string{internalHost}}}
					}
				}
			}
		}
	}
	deployment := map[string]any{
		"apiVersion": "apps/v1", "kind": "Deployment",
		"metadata": map[string]any{"name": serviceName, "namespace": d.cfg.Namespace, "labels": map[string]any{"minicloud.resource": spec.ResourceUID}},
		"spec": map[string]any{
			"replicas": 1,
			"selector": map[string]any{"matchLabels": map[string]any{"minicloud.resource": spec.ResourceUID}},
			"template": map[string]any{
				"metadata": map[string]any{"labels": map[string]any{"minicloud.resource": spec.ResourceUID, "minicloud.name": spec.Name}},
				"spec":     podSpec,
			},
		},
	}
	items = append(items, secret)
	items = append(items, pvcItems...)
	items = append(items, deployment)
	if serviceItem != nil {
		items = append(items, serviceItem)
		npPorts := []map[string]any{}
		for i, p := range spec.Ports {
			port := p.ContainerPort
			if tlsEnabled {
				port = tlssidecar.DefaultFirstPort + i
			}
			npPorts = append(npPorts, map[string]any{"port": port, "protocol": strings.ToUpper(firstNonEmpty(p.Protocol, "tcp"))})
		}
		from := []any{}
		for _, ns := range d.ingressNamespaces() {
			from = append(from, map[string]any{
				"namespaceSelector": map[string]any{"matchLabels": map[string]any{"kubernetes.io/metadata.name": ns}},
				"podSelector":       map[string]any{},
			})
		}
		egress := []any{
			map[string]any{"to": []any{map[string]any{
				"namespaceSelector": map[string]any{"matchLabels": map[string]any{"kubernetes.io/metadata.name": d.cfg.Namespace}},
				"podSelector":       map[string]any{},
			}}},
			map[string]any{
				"to": []any{map[string]any{
					"namespaceSelector": map[string]any{"matchLabels": map[string]any{"kubernetes.io/metadata.name": "kube-system"}},
				}},
				"ports": []any{
					map[string]any{"port": 53, "protocol": "UDP"},
					map[string]any{"port": 53, "protocol": "TCP"},
				},
			},
			map[string]any{"to": []any{map[string]any{
				"ipBlock": map[string]any{
					"cidr":   "0.0.0.0/0",
					"except": []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16"},
				},
			}}},
		}
		items = append(items, map[string]any{
			"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy",
			"metadata": map[string]any{"name": serviceName, "namespace": d.cfg.Namespace, "labels": map[string]any{"minicloud.resource": spec.ResourceUID}},
			"spec": map[string]any{
				"podSelector": map[string]any{"matchLabels": map[string]any{"minicloud.resource": spec.ResourceUID}},
				"policyTypes": []string{"Ingress", "Egress"},
				"ingress": []any{map[string]any{
					"from":  from,
					"ports": npPorts,
				}},
				"egress": egress,
			},
		})
	}
	list := map[string]any{"apiVersion": "v1", "kind": "List", "items": items}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	meta := map[string]any{"uid": spec.ResourceUID, "name": spec.Name, "image": spec.Image, "namespace": d.cfg.Namespace}
	metaRaw, _ := json.MarshalIndent(meta, "", "  ")
	if err := writeAtomic(filepath.Join(resDir, "resource.json"), metaRaw, 0o600); err != nil {
		return err
	}
	if err := d.kubectlApply(ctx, raw); err != nil {
		return err
	}
	return d.waitRollout(ctx, d.resourceName(spec.ResourceUID), 60*time.Second)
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

func internalHostFromSpec(spec cloudruntime.ServiceSpec) string {
	for _, raw := range strings.Split(spec.Env["MINICLOUD_INTERNAL_HOST"], ",") {
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		if validDNSHost(host) {
			return host
		}
	}
	return ""
}

func validDNSHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
}

func dnsLabel(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "resource"
	}
	if len(out) > 63 {
		out = strings.Trim(out[:63], "-")
	}
	return out
}

func (d *Driver) volumeClaimName(resourceUID, volumeName string) string {
	base := d.resourceName(resourceUID) + "-" + dnsLabel(volumeName)
	if len(base) <= 63 {
		return base
	}
	sum := sha256.Sum256([]byte(resourceUID + "\x00" + volumeName))
	return strings.Trim(d.resourceName(resourceUID)[:min(len(d.resourceName(resourceUID)), 54)], "-") + "-" + fmt.Sprintf("%x", sum[:4])
}

func (d *Driver) ingressNamespaces() []string {
	seen := map[string]bool{}
	out := []string{}
	for _, ns := range append([]string{d.cfg.Namespace}, d.cfg.AllowedIngressNamespaces...) {
		ns = strings.TrimSpace(ns)
		if ns == "" || seen[ns] {
			continue
		}
		seen[ns] = true
		out = append(out, ns)
	}
	return out
}

func specPortsHostPort(p cloudruntime.Port) int {
	return p.HostPort
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func agentBinary(envName, sibling string) string {
	if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
		return v
	}
	exe, err := os.Executable()
	if err != nil {
		return "/usr/local/bin/" + sibling
	}
	candidate := filepath.Join(filepath.Dir(exe), sibling)
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	return exe
}

func (d *Driver) kubectlApply(ctx context.Context, manifest []byte) error {
	if runner, ok := d.cfg.Runner.(RunWithEnvRunner); ok {
		out, err := runner.RunWithEnv(ctx, nil, manifest, d.cfg.KubectlBin, d.kubeArgs("apply", "-f", "-")...)
		if err != nil {
			return fmt.Errorf("kubectl apply: %w: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	tmp := filepath.Join(d.cfg.StateDir, "k3s-manifest.json")
	if err := writeAtomic(tmp, manifest, 0o600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	out, err := d.cfg.Runner.Run(ctx, d.cfg.KubectlBin, d.kubeArgs("apply", "-f", tmp)...)
	if err != nil {
		return fmt.Errorf("kubectl apply: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (d *Driver) waitRollout(ctx context.Context, name string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		out, err := d.cfg.Runner.Run(ctx, d.cfg.KubectlBin, d.kubeArgs("rollout", "status", "deployment/"+name, "-n", d.cfg.Namespace, "--timeout=5s")...)
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return fmt.Errorf("déploiement k3s %s non prêt: %s", name, strings.TrimSpace(string(out)))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (d *Driver) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	if err := cloudruntime.ValidateServiceSpec(spec); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	for i := range spec.Ports {
		if spec.Ports[i].HostPort == 0 && !spec.HostNetwork {
			port, err := d.ports.Allocate(spec.ResourceUID, spec.Ports[i].Name)
			if err != nil {
				return cloudruntime.ObservedState{}, err
			}
			spec.Ports[i].HostPort = port
		}
	}
	if err := d.Apply(ctx, spec); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	ports := map[string]int{}
	for _, p := range spec.Ports {
		ports[p.Name] = p.HostPort
	}
	return cloudruntime.ObservedState{Running: true, HostPorts: ports, Unit: "deployment/" + d.resourceName(spec.ResourceUID)}, nil
}

func (d *Driver) Observe(ctx context.Context, resourceUID string) (cloudruntime.ObservedState, error) {
	out, err := d.cfg.Runner.Run(ctx, d.cfg.KubectlBin, d.kubeArgs("get", "deployment", d.resourceName(resourceUID), "-n", d.cfg.Namespace, "-o", "json")...)
	if err != nil {
		if strings.Contains(strings.ToLower(string(out)), "notfound") || strings.Contains(strings.ToLower(string(out)), "not found") {
			return cloudruntime.ObservedState{Running: false}, nil
		}
		return cloudruntime.ObservedState{Running: false}, nil
	}
	var deploy struct {
		Status struct {
			AvailableReplicas int `json:"availableReplicas"`
		} `json:"status"`
	}
	_ = json.Unmarshal(out, &deploy)
	return cloudruntime.ObservedState{Running: deploy.Status.AvailableReplicas > 0, Unit: "deployment/" + d.resourceName(resourceUID)}, nil
}

func (d *Driver) Delete(ctx context.Context, resourceUID string) error {
	out, err := d.cfg.Runner.Run(ctx, d.cfg.KubectlBin, d.kubeArgs("delete", "deployment,secret,service,networkpolicy,persistentvolumeclaim", "-n", d.cfg.Namespace, "-l", "minicloud.resource="+resourceUID, "--ignore-not-found=true")...)
	if err != nil {
		return fmt.Errorf("kubectl delete: %w: %s", err, strings.TrimSpace(string(out)))
	}
	resDir := d.resourceDir(resourceUID)
	if entries, readErr := os.ReadDir(resDir); readErr == nil {
		for _, entry := range entries {
			if entry.Name() == "data" {
				continue
			}
			_ = os.RemoveAll(filepath.Join(resDir, entry.Name()))
		}
	}
	if dir, err := msipkg.CertDir(d.cfg.StateDir, resourceUID); err == nil {
		_ = os.RemoveAll(dir)
	}
	_ = d.pki.RemoveLeaf("tls-" + resourceUID)
	_ = d.ports.Release(resourceUID)
	return nil
}

func (d *Driver) Logs(ctx context.Context, resourceUID string, lines int) ([]string, error) {
	if lines <= 0 {
		lines = 100
	}
	out, err := d.cfg.Runner.Run(ctx, d.cfg.KubectlBin, d.kubeArgs("logs", "deployment/"+d.resourceName(resourceUID), "-n", d.cfg.Namespace, "-c", "app", "--tail="+strconv.Itoa(lines))...)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n"), nil
}

func (d *Driver) Exec(ctx context.Context, resourceUID string, command []string, env map[string]string, stdin []byte) ([]byte, error) {
	if len(command) == 0 {
		return nil, errors.New("commande requise")
	}
	pod, err := d.cfg.Runner.Run(ctx, d.cfg.KubectlBin, d.kubeArgs("get", "pods", "-n", d.cfg.Namespace, "-l", "minicloud.resource="+resourceUID, "-o", "jsonpath={.items[0].metadata.name}")...)
	if err != nil {
		return nil, fmt.Errorf("pod k3s introuvable: %w", err)
	}
	podName := strings.TrimSpace(string(pod))
	if podName == "" {
		return nil, errors.New("pod k3s introuvable")
	}
	args := d.kubeArgs("exec", "-i", "-n", d.cfg.Namespace, podName, "-c", "app", "--")
	if len(env) > 0 {
		args = append(args, "env")
		for k, v := range env {
			args = append(args, k+"="+v)
		}
	}
	args = append(args, command...)
	if runner, ok := d.cfg.Runner.(RunWithEnvRunner); ok {
		return runner.RunWithEnv(ctx, nil, stdin, d.cfg.KubectlBin, args...)
	}
	return d.cfg.Runner.Run(ctx, d.cfg.KubectlBin, args...)
}
