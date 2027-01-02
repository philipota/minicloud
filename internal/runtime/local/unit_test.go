package local

import (
	"strings"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

func fullUnitSpec() cloudruntime.ServiceSpec {
	return cloudruntime.ServiceSpec{
		ResourceUID: "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d",
		Name:        "orders",
		Image:       "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		Command:     []string{"/bin/sh"},
		Args:        []string{"-c", "postgres"},
		Env:         map[string]string{"POSTGRES_DB": "orders"},
		SecretEnv:   map[string]string{"POSTGRES_PASSWORD": "s3cret"},
		Files: []cloudruntime.FileMount{
			{Path: "/etc/app.conf", Content: "mode=prod", Mode: 0o644},
		},
		Ports:         []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}},
		Volumes:       []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
		CPUMillicores: 250,
		MemoryMB:      256,
		Capabilities:  []string{"CAP_CHOWN"},
		User:          "1001:1001",
		WorkingDir:    "/app",
	}
}

func renderTestUnit(t *testing.T, spec cloudruntime.ServiceSpec, rootless, selinux bool) string {
	t.Helper()
	uid, gid := parseUserSpec(spec.User, 1001, 1001)
	hostPorts := map[string]int{"postgres": 15000, "http": 15000}
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman",
		Spec:      spec,
		Rootless:  rootless,
		SELinux:   selinux,
		UID:       uid,
		GID:       gid,
		HostPorts: hostPorts,
		EnvFile:   "/state/env",
		FilesDir:  "/state/files",
		DataDir:   "/state/data",
		Secrets:   buildSecretPlan(spec.ResourceUID, spec),
	})
	if err != nil {
		t.Fatal(err)
	}
	return unit
}

func assertOrdered(t *testing.T, content string, parts []string) {
	t.Helper()
	pos := 0
	for _, part := range parts {
		idx := strings.Index(content[pos:], part)
		if idx < 0 {
			t.Fatalf("missing or out of order %q in:\n%s", part, content)
		}
		pos += idx + len(part)
	}
}

func TestRenderUnitMapsAllFieldsInOrder(t *testing.T) {
	uid := fullUnitSpec().ResourceUID
	unit := renderTestUnit(t, fullUnitSpec(), false, false)
	assertOrdered(t, unit, []string{
		"ExecStartPre=", "/usr/bin/podman", "pod", "create", "--replace", "--name", "minicloud-" + uid + "-pod",
		"--infra-name", "minicloud-" + uid + "-infra",
		"--label", "minicloud.resource=" + uid, "--publish", "127.0.0.1:15000:5432/tcp",
		"ExecStartPre=", "/usr/bin/podman", "run", "-d", "--pod", "minicloud-" + uid + "-pod",
		"--name", "minicloud-" + uid + "-msi", "--memory", "64m",
		"--env", "MINICLOUD_MSI_CONFIG_FILE=/run/minicloud/msi/config.json",
		"--env", "MINICLOUD_MSI_IDENTITY_HEADER=minicloud",
		"--entrypoint", "/usr/local/bin/minicloud-sidecar", "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57", "msi",
		"ExecStart=", "/usr/bin/podman", "run", "-d", "--pod", "minicloud-" + uid + "-pod",
		"--name", "minicloud-" + uid, "--label", "minicloud.resource=" + uid, "--pull=missing", "--cap-drop=ALL", "--cap-add", "CHOWN",
		"--user", "1001:1001", "--memory", "256m", "--cpus", "0.250",
		"--env-file", "/state/env",
		"--secret", "minicloud-" + uid + "-env-POSTGRES_PASSWORD,type=env,target=POSTGRES_PASSWORD",
		"--workdir", "/app",
		"--volume", "/state/files/0:/etc/app.conf:ro",
		"--volume", "/state/data/data:/var/lib/postgresql/data:rw",
		"--entrypoint", "/bin/sh", "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57", "-c", "postgres",
	})
	for _, want := range []string{
		"After=network-online.target",
		"Wants=network-online.target",
		"Type=forking",
		"ExecStop=-/usr/bin/podman pod stop --time 10 minicloud-" + uid + "-pod",
		"ExecStopPost=-/usr/bin/podman pod rm -f minicloud-" + uid + "-pod",
		"StartLimitIntervalSec=0",
		"Restart=always",
		"RestartSec=2s",
		"KillMode=mixed",
		"TimeoutStopSec=30",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "--userns") {
		t.Fatalf("rootful unit must not use userns:\n%s", unit)
	}
	for _, secret := range []string{"s3cret", "top-secret"} {
		if strings.Contains(unit, secret) {
			t.Fatalf("secret %q leaked in unit:\n%s", secret, unit)
		}
	}
}

func TestRenderUnitRootlessSELinuxHostNetworkAndEscaping(t *testing.T) {
	spec := fullUnitSpec()
	spec.HostNetwork = true
	unit := renderTestUnit(t, spec, true, true)
	for _, want := range []string{
		"--userns=keep-id:uid=1001,gid=1001",
		"--network host",
		"/state/files/0:/etc/app.conf:ro,Z",
		"/state/data/data:/var/lib/postgresql/data:rw,Z",
		"WantedBy=default.target",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "--publish") {
		t.Fatalf("host network must not publish ports:\n%s", unit)
	}

	escaped := fullUnitSpec()
	escaped.Command = []string{"/bin/sh"}
	escaped.Args = []string{"-c", `echo "100%" $HOME`}
	unit = renderTestUnit(t, escaped, false, false)
	if !strings.Contains(unit, `"echo \"100%%\" $$HOME"`) {
		t.Fatalf("escaped arg missing:\n%s", unit)
	}
	if got, err := systemdArg("100% $HOME"); err != nil || got != `"100%% $$HOME"` {
		t.Fatalf("systemdArg=%q err=%v", got, err)
	}
	if got, err := systemdArg("plain"); err != nil || got != "plain" {
		t.Fatalf("systemdArg plain=%q err=%v", got, err)
	}

	bad := fullUnitSpec()
	bad.Args = []string{"line1\nline2"}
	if _, err := renderUnit(unitConfig{PodmanBin: "/usr/bin/podman", Spec: bad, UID: 1, GID: 1, HostPorts: unitHostPorts(), EnvFile: "/state/env", FilesDir: "/state/files", DataDir: "/state/data", Secrets: buildSecretPlan(bad.ResourceUID, bad)}); err == nil {
		t.Fatal("newline in argument accepted")
	}

	named := fullUnitSpec()
	named.Name = "bad\nname %x"
	unit = renderTestUnit(t, named, false, false)
	line := ""
	for _, l := range strings.Split(unit, "\n") {
		if strings.HasPrefix(l, "Description=") {
			line = l
		}
	}
	if line == "" || strings.Contains(line, "\n") || !strings.Contains(line, "bad name") || !strings.Contains(line, "%%x") {
		t.Fatalf("description not sanitized: %q", line)
	}
}

func unitHostPorts() map[string]int { return map[string]int{"postgres": 15000} }

func TestRenderUnitHardenedEdgeWithoutIdentitySidecar(t *testing.T) {
	spec := fullUnitSpec()
	spec.HostNetwork = false
	spec.HostLoopback = true
	spec.NativeTLS = true
	spec.ReadOnlyRootFS = true
	spec.NoNewPrivileges = true
	spec.DisableIdentitySidecar = true
	spec.Tmpfs = []string{"/tmp:size=256m,mode=1777,noexec,nosuid,nodev"}
	spec.Ports = nil
	spec.VolumeOwner = "10001:10001"
	spec.User = "10001:10001"
	unit := renderTestUnit(t, spec, true, false)
	for _, want := range []string{
		"--network pasta:--map-host-loopback=169.254.1.2",
		"--read-only",
		"--security-opt no-new-privileges:true",
		"--tmpfs /tmp:size=256m,mode=1777,noexec,nosuid,nodev",
		"--user 10001:10001",
		"/state/data/data:/var/lib/postgresql/data:rw",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("hardened unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "minicloud-"+spec.ResourceUID+"-msi") || strings.Contains(unit, "minicloud-sidecar") {
		t.Fatalf("disabled identity sidecar still rendered:\n%s", unit)
	}
	if strings.Contains(unit, "s3cret") || strings.Contains(unit, "top-secret") {
		t.Fatalf("secret leaked in hardened unit:\n%s", unit)
	}
}

func TestRenderUnitWorkloadSidecarUsesScopedSecretsAndVolumes(t *testing.T) {
	spec := fullUnitSpec()
	spec.SecretEnv = map[string]string{"POSTGRES_PASSWORD": "app-secret"}
	spec.Sidecars = []cloudruntime.Sidecar{{
		Name:    "db",
		Image:   "docker.io/library/mariadb:11.4@sha256:" + strings.Repeat("a", 64),
		Command: []string{"/usr/local/bin/docker-entrypoint.sh"},
		Args:    []string{"mariadbd", "--port=3306"},
		Env:     map[string]string{"MARIADB_DATABASE": "syncin"},
		SecretEnv: map[string]string{
			"MARIADB_ROOT_PASSWORD": "db-secret",
		},
		Volumes:       []cloudruntime.Volume{{Name: "db", ContainerPath: "/var/lib/mysql"}},
		Capabilities:  []string{"CAP_CHOWN", "CAP_FOWNER"},
		CPUMillicores: 1000,
		MemoryMB:      512,
	}}
	unit := renderTestUnit(t, spec, true, true)
	uid := spec.ResourceUID
	assertOrdered(t, unit, []string{
		"ExecStartPre=", "--name", "minicloud-" + uid + "-msi",
		"ExecStartPre=", "podman", "run", "-d", "--pod", "minicloud-" + uid + "-pod",
		"--name", "minicloud-" + uid + "-db",
		"--label", "minicloud.resource=" + uid, "--label", "minicloud.role=sidecar",
		"--cap-drop=ALL", "--cap-add", "CHOWN", "--cap-add", "FOWNER",
		"--user", "1001:1001", "--memory", "512m", "--cpus", "1.000",
		"--env", "MARIADB_DATABASE=syncin",
		"--secret", "minicloud-" + uid + "-sidecar-db-env-MARIADB_ROOT_PASSWORD,type=env,target=MARIADB_ROOT_PASSWORD",
		"--volume", "/state/data/db:/var/lib/mysql:rw,Z",
		"--entrypoint", "/usr/local/bin/docker-entrypoint.sh",
		"docker.io/library/mariadb:11.4@sha256:" + strings.Repeat("a", 64),
		"mariadbd", "--port=3306",
		"ExecStart=", "/usr/bin/podman", "run", "-d",
		"--secret", "minicloud-" + uid + "-env-POSTGRES_PASSWORD,type=env,target=POSTGRES_PASSWORD",
	})
	appPart := unit[strings.Index(unit, "ExecStart="):]
	if strings.Contains(appPart, "sidecar-db-env-MARIADB_ROOT_PASSWORD") {
		t.Fatalf("sidecar secret mounted in application container:\n%s", appPart)
	}
	prePart := unit[:strings.Index(unit, "ExecStart=")]
	if strings.Contains(prePart, "-env-POSTGRES_PASSWORD") {
		t.Fatalf("application secret mounted in sidecar:\n%s", prePart)
	}
	for _, secret := range []string{"app-secret", "db-secret"} {
		if strings.Contains(unit, secret) {
			t.Fatalf("secret %q leaked in unit:\n%s", secret, unit)
		}
	}
}

func TestRenderUnitWorkloadSidecarUserOverrideAndFiles(t *testing.T) {
	spec := fullUnitSpec()
	spec.Sidecars = []cloudruntime.Sidecar{{
		Name: "snikket", Image: "docker.io/snikket/snikket-server:stable@sha256:" + strings.Repeat("a", 64),
		User: "0:0", Capabilities: []string{"CAP_CHOWN"},
		Files: []cloudruntime.FileMount{{Path: "/etc/snikket.conf", Content: "cfg", Mode: 0o644}},
	}}
	unit := renderTestUnit(t, spec, true, false)
	for _, want := range []string{
		"--name minicloud-" + spec.ResourceUID + "-snikket",
		"--cap-add CHOWN", "--user 0:0",
		"/state/files/sidecar-snikket/0:/etc/snikket.conf:ro",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("sidecar user/files unit missing %q:\n%s", want, unit)
		}
	}
}

func TestRenderUnitSELinuxLabelsSidecarBinaryAndTLSConfig(t *testing.T) {
	spec := fullUnitSpec()
	uid, gid := parseUserSpec(spec.User, 1001, 1001)
	unit, err := renderUnit(unitConfig{
		PodmanBin:     "/usr/bin/podman",
		Spec:          spec,
		Rootless:      true,
		SELinux:       true,
		UID:           uid,
		GID:           gid,
		HostPorts:     map[string]int{"postgres": 15000},
		EnvFile:       "/state/env",
		FilesDir:      "/state/files",
		DataDir:       "/state/data",
		Secrets:       buildSecretPlan(spec.ResourceUID, spec),
		TLSEnabled:    true,
		TLSConfigPath: "/state/tls/config.json",
		TLSCertDir:    "/state/pki/leaf",
		TLSName:       "minicloud-" + spec.ResourceUID + "-tls",
		SidecarBinary: "/usr/local/bin/minicloud-sidecar",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--volume /usr/local/bin/minicloud-sidecar:/usr/local/bin/minicloud-sidecar:ro,z",
		"--volume /state/tls/config.json:/run/minicloud/tls/config.json:ro,Z",
		"--volume /state/pki/leaf:/run/minicloud/tls/certs:ro,Z",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "minicloud-sidecar:ro ") || strings.Contains(unit, "config.json:ro ") {
		t.Fatalf("sidecar mount missing SELinux labels:\n%s", unit)
	}
}

func TestRenderUnitPublishesPlainPortWithoutTLSSidecarTarget(t *testing.T) {
	spec := fullUnitSpec()
	spec.Ports = []cloudruntime.Port{
		{Name: "mqtt", ContainerPort: 1883, Protocol: "tcp"},
		{Name: "mqtt-stream", ContainerPort: 1883, Protocol: "tcp", BindAddress: "127.0.0.1", NoTLS: true},
	}
	unit, err := renderUnit(unitConfig{
		PodmanBin:     "/usr/bin/podman",
		Spec:          spec,
		Rootless:      true,
		UID:           1001,
		GID:           1001,
		HostPorts:     map[string]int{"mqtt": 15000, "mqtt-stream": 15001},
		EnvFile:       "/state/env",
		FilesDir:      "/state/files",
		DataDir:       "/state/data",
		Secrets:       buildSecretPlan(spec.ResourceUID, spec),
		TLSEnabled:    true,
		TLSConfigPath: "/state/tls/config.json",
		TLSCertDir:    "/state/pki/leaf",
		SidecarBinary: "/usr/local/bin/minicloud-sidecar",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--publish 127.0.0.1:15000:41000/tcp",
		"--publish 127.0.0.1:15001:1883/tcp",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
}

func TestRenderUnitUsesExplicitPortBindAddress(t *testing.T) {
	spec := fullUnitSpec()
	spec.Ports = []cloudruntime.Port{{Name: "http", ContainerPort: 80, Protocol: "tcp", BindAddress: "0.0.0.0"}}
	unit := renderTestUnit(t, spec, false, false)
	if !strings.Contains(unit, "--publish 0.0.0.0:15000:80/tcp") {
		t.Fatalf("explicit bind address not used:\n%s", unit)
	}
	spec.Ports = []cloudruntime.Port{{Name: "http", ContainerPort: 80, Protocol: "tcp", BindAddress: "bad\naddress"}}
	if _, err := renderUnit(unitConfig{PodmanBin: "/usr/bin/podman", Spec: spec, UID: 1, GID: 1, HostPorts: map[string]int{"http": 15000}, EnvFile: "/state/env", FilesDir: "/state/files", DataDir: "/state/data", Secrets: buildSecretPlan(spec.ResourceUID, spec)}); err == nil {
		t.Fatal("invalid bind address accepted")
	}
}

func TestRenderUnitMountsOnlyTrustBundleFileWithSharedSELinuxLabel(t *testing.T) {
	spec := fullUnitSpec()
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: true, SELinux: true,
		UID: 1001, GID: 1001, HostPorts: unitHostPorts(),
		EnvFile: "/state/env", FilesDir: "/state/files", DataDir: "/state/data",
		Secrets:     buildSecretPlan(spec.ResourceUID, spec),
		TrustBundle: "/state/pki/trust-bundle.pem",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unit, "--volume /state/pki/trust-bundle.pem:/etc/minicloud/ca/trust-bundle.pem:ro,z") {
		t.Fatalf("trust bundle must be mounted as a single shared-label file:\n%s", unit)
	}
	if strings.Contains(unit, "--volume /state/pki:/etc/minicloud/ca") {
		t.Fatalf("PKI parent directory must never be bind-mounted into workloads:\n%s", unit)
	}
}

func TestRenderUnitTCPTLSBridgeUsesSidecarBinaryAndTrustBundle(t *testing.T) {
	spec := fullUnitSpec()
	spec.DisableIdentitySidecar = true
	spec.TCPTLSBridges = []cloudruntime.TCPTLSBridge{{
		Name: "mqtt", ListenPort: 18884, TargetHost: "169.254.1.2", TargetPort: 20011, ServerName: "broker.prod.acme.home.lab",
	}}
	uid, gid := parseUserSpec(spec.User, 1001, 1001)
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: true,
		UID: uid, GID: gid, HostPorts: map[string]int{"postgres": 15000},
		EnvFile: "/state/env", FilesDir: "/state/files", DataDir: "/state/data",
		Secrets:       buildSecretPlan(spec.ResourceUID, spec),
		SidecarBinary: "/usr/local/bin/minicloud-sidecar",
		TrustBundle:   "/state/ca/trust-bundle.pem",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertOrdered(t, unit, []string{
		"ExecStartPre=", "--name", "minicloud-" + spec.ResourceUID + "-bridge-mqtt",
		"--env", "MINICLOUD_TLS_BRIDGE_LISTEN=0.0.0.0:18884",
		"--env", "MINICLOUD_TLS_BRIDGE_TARGET=169.254.1.2:20011",
		"--env", "MINICLOUD_TLS_BRIDGE_SERVER_NAME=broker.prod.acme.home.lab",
		"--env", "MINICLOUD_TLS_BRIDGE_CA_FILE=/etc/minicloud/ca/trust-bundle.pem",
		"--volume", "/usr/local/bin/minicloud-sidecar:/usr/local/bin/minicloud-sidecar",
		"--volume", "/state/ca/trust-bundle.pem:/etc/minicloud/ca/trust-bundle.pem:ro",
		"--entrypoint", "/usr/local/bin/minicloud-sidecar", spec.Image, "tcp-tls",
		"ExecStart=",
	})
}

func TestRenderUnitMountsSidecarBinaryForAppEntrypoint(t *testing.T) {
	spec := fullUnitSpec()
	spec.MountSidecarBinary = "/usr/local/bin/minicloud-sidecar"
	spec.Command = []string{"/usr/local/bin/minicloud-sidecar"}
	spec.Args = []string{"vpn-backend"}
	unit := renderTestUnit(t, spec, true, true)
	for _, want := range []string{
		"--volume /usr/local/bin/minicloud-sidecar:/usr/local/bin/minicloud-sidecar:ro,z",
		"--entrypoint /usr/local/bin/minicloud-sidecar docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57 vpn-backend",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	bad := fullUnitSpec()
	bad.MountSidecarBinary = "relative/path"
	if _, err := renderUnit(unitConfig{PodmanBin: "/usr/bin/podman", Spec: bad, UID: 1, GID: 1, HostPorts: unitHostPorts(), EnvFile: "/state/env", FilesDir: "/state/files", DataDir: "/state/data", Secrets: buildSecretPlan(bad.ResourceUID, bad)}); err == nil {
		t.Fatal("relative sidecar binary mount accepted")
	}
}

func TestRenderUnitWorkloadSidecarSupportsFilesUserAndTmpfs(t *testing.T) {
	spec := fullUnitSpec()
	spec.Sidecars = []cloudruntime.Sidecar{{
		Name:  "prosody",
		Image: "docker.io/library/mariadb:11.4@sha256:" + strings.Repeat("a", 64),
		Env:   map[string]string{"XMPP_DOMAIN": "meet.jitsi"},
		Files: []cloudruntime.FileMount{
			{Path: "/prosody-plugins-custom/mod_minicloud_rooms.lua", Content: "local plugin = true", Mode: 0o644},
		},
		User:    "1001:1001",
		Tmpfs:   []string{"/run:size=32M,mode=1777,exec"},
		Volumes: []cloudruntime.Volume{{Name: "prosody-config", ContainerPath: "/config"}},
	}}
	uid, gid := parseUserSpec(spec.User, 1001, 1001)
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: true, SELinux: true,
		UID: uid, GID: gid, HostPorts: unitHostPorts(), EnvFile: "/state/env",
		FilesDir: "/state/files", DataDir: "/state/data", Secrets: buildSecretPlan(spec.ResourceUID, spec),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--name minicloud-" + spec.ResourceUID + "-prosody",
		"--user 1001:1001",
		"--tmpfs /run:size=32M,mode=1777,exec",
		"--volume /state/data/prosody-config:/config:rw,Z",
		"--volume /state/files/sidecar-prosody/0:/prosody-plugins-custom/mod_minicloud_rooms.lua:ro,Z",
		"--env XMPP_DOMAIN=meet.jitsi",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "local plugin = true") || strings.Contains(unit, "sidecar-secret") {
		t.Fatalf("sidecar file content leaked in unit:\n%s", unit)
	}
}

func TestRenderUnitWorkloadSidecarRejectsRootlessUserMismatch(t *testing.T) {
	spec := fullUnitSpec()
	spec.Sidecars = []cloudruntime.Sidecar{{
		Name:  "prosody",
		Image: "docker.io/library/mariadb:11.4@sha256:" + strings.Repeat("a", 64),
		User:  "1000:2000",
	}}
	uid, gid := parseUserSpec(spec.User, 1001, 1001)
	if _, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: true,
		UID: uid, GID: gid, HostPorts: unitHostPorts(), EnvFile: "/state/env",
		FilesDir: "/state/files", DataDir: "/state/data", Secrets: buildSecretPlan(spec.ResourceUID, spec),
	}); err == nil || !strings.Contains(err.Error(), "rootless keep-id") {
		t.Fatalf("mismatched rootless sidecar user err=%v", err)
	}
}

func TestRenderUnitWorkloadSidecarRootfulCustomUserSecretOwnership(t *testing.T) {
	spec := fullUnitSpec()
	spec.Files = nil
	spec.Sidecars = []cloudruntime.Sidecar{{
		Name:  "prosody",
		Image: "docker.io/library/mariadb:11.4@sha256:" + strings.Repeat("a", 64),
		SecretBindings: []cloudruntime.SecretBinding{
			{Name: "internal", Ref: "secret://orders/internal", Mode: 0o600, Path: "internal", ReloadMode: "container-restart"},
		},
		User: "1000:2000",
	}}
	spec.SecretProjection = testProjection(spec.ResourceUID)
	uid, gid := parseUserSpec(spec.User, 1001, 1001)
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: false,
		UID: uid, GID: gid, HostPorts: unitHostPorts(), EnvFile: "/state/env",
		FilesDir: "/state/files", DataDir: "/state/data",
		Secrets:               buildSecretPlan(spec.ResourceUID, spec),
		ProjectionDir:         "/state/projection",
		SidecarBinary:         "/usr/bin/minicloud-sidecar",
		SecretSyncConfigPath:  "/state/secret-sync.json",
		SecretSyncIdentityDir: "/state/msi",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--user 1000:2000",
		"--volume /state/projection:/run/minicloud/secrets:ro",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("rootful sidecar unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "type=mount") {
		t.Fatalf("sidecar secret must be projected, not a Podman file secret:\n%s", unit)
	}
}

func TestRenderUnitRootlessRootAppSidecarsUseMappedContainerUID(t *testing.T) {
	spec := fullUnitSpec()
	spec.User = "0:0"
	spec.Sidecars = []cloudruntime.Sidecar{{
		Name: "proxy", Image: "docker.io/library/nginx:1.27@sha256:" + strings.Repeat("a", 64),
	}}
	unit := renderTestUnit(t, spec, true, false)
	pre := unit[:strings.Index(unit, "ExecStart=")]
	if !strings.Contains(pre, "--userns=keep-id:uid=0,gid=0") {
		t.Fatalf("expected rootless pod userns mapped to 0:0:\n%s", pre)
	}
	if strings.Contains(pre, "--user 1001:1001") {
		t.Fatalf("rootless sidecar must use mapped container UID 0:0, not host UID:\n%s", pre)
	}
	if strings.Count(pre, "--user 0:0") < 2 || strings.Count(unit, "--user 0:0") < 3 {
		t.Fatalf("expected sidecars and app containers to use 0:0:\n%s", unit)
	}
}

func TestRenderUnitSecretProjectionMountAndSidecar(t *testing.T) {
	spec := fullUnitSpec()
	spec.Files = nil
	spec.SecretBindings = []cloudruntime.SecretBinding{
		{Name: "token", Ref: "secret://orders/token", Mode: 0o600, Path: "token", ReloadMode: "file-reload"},
	}
	spec.Sidecars = []cloudruntime.Sidecar{{
		Name:  "db",
		Image: "docker.io/library/mariadb:11.4@sha256:" + strings.Repeat("a", 64),
		SecretBindings: []cloudruntime.SecretBinding{
			{Name: "dbpw", Ref: "secret://orders/dbpw", Mode: 0o600, Path: "dbpw", ReloadMode: "container-restart"},
		},
	}}
	spec.SecretProjection = testProjection(spec.ResourceUID)
	uid := spec.ResourceUID
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: false, SELinux: false,
		UID: 1001, GID: 1001, OwnerUID: 1001, OwnerGID: 1001,
		HostPorts: unitHostPorts(), EnvFile: "/state/env", FilesDir: "/state/files", DataDir: "/state/data",
		Secrets:               buildSecretPlan(spec.ResourceUID, spec),
		ProjectionDir:         "/state/projection",
		SidecarBinary:         "/usr/bin/minicloud-sidecar",
		SecretSyncConfigPath:  "/state/secret-sync.json",
		SecretSyncIdentityDir: "/state/msi",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--name minicloud-" + uid + "-secret-sync",
		"--label minicloud.role=secret-sync",
		"--volume /state/projection:/run/minicloud/secrets:rw",
		"--volume /usr/bin/minicloud-sidecar:/usr/local/bin/minicloud-sidecar:ro",
		"--entrypoint /usr/local/bin/minicloud-sidecar",
		"secret-sync",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	// The application container and the workload sidecar each mount the
	// projected volume read-only (one each), plus the secret-sync sidecar rw.
	if got := strings.Count(unit, "--volume /state/projection:/run/minicloud/secrets:ro"); got != 2 {
		t.Fatalf("expected 2 read-only projection mounts (app + db sidecar), got %d:\n%s", got, unit)
	}
	if !strings.Contains(unit, "--name minicloud-"+uid+"-db") {
		t.Fatalf("workload sidecar db not rendered:\n%s", unit)
	}
	// Bindings must never be rendered as Podman file secrets (type=mount).
	if strings.Contains(unit, "type=mount") {
		t.Fatalf("binding leaked as podman mount secret:\n%s", unit)
	}
	if strings.Contains(unit, "secret://orders/token") || strings.Contains(unit, "s3cret") {
		t.Fatalf("binding ref or secret value leaked in unit:\n%s", unit)
	}
}

func TestRenderUnitNoSecretProjectionWithoutBindings(t *testing.T) {
	spec := fullUnitSpec()
	spec.Files = nil
	unit := renderTestUnit(t, spec, false, false)
	if strings.Contains(unit, "secret-sync") {
		t.Fatalf("secret-sync sidecar rendered without bindings:\n%s", unit)
	}
	if strings.Contains(unit, "/run/minicloud/secrets") {
		t.Fatalf("projection mount rendered without bindings:\n%s", unit)
	}
}

func TestRenderUnitSecretProjectionRequiresHostSidecarBinary(t *testing.T) {
	spec := fullUnitSpec()
	spec.Files = nil
	spec.DisableIdentitySidecar = true
	spec.SecretBindings = []cloudruntime.SecretBinding{
		{Name: "token", Ref: "secret://orders/token", Path: "token"},
	}
	spec.SecretProjection = testProjection(spec.ResourceUID)
	if _, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: false,
		UID: 1001, GID: 1001, HostPorts: unitHostPorts(),
		EnvFile: "/state/env", FilesDir: "/state/files", DataDir: "/state/data",
		Secrets:              buildSecretPlan(spec.ResourceUID, spec),
		ProjectionDir:        "/state/projection",
		SecretSyncConfigPath: "/state/secret-sync.json",
	}); err == nil || !strings.Contains(err.Error(), "binaire sidecar requis") {
		t.Fatalf("missing host sidecar binary must fail closed, err=%v", err)
	}
}

func TestRenderUnitPublishesUDPPortRange(t *testing.T) {
	spec := fullUnitSpec()
	spec.Ports = append(spec.Ports, cloudruntime.Port{
		Name: "turn-relay", ContainerPort: 49200, ContainerPortEnd: 49400,
		HostPort: 49200, HostPortEnd: 49400, Protocol: "udp", BindAddress: "0.0.0.0", NoTLS: true,
	})
	uid, gid := parseUserSpec(spec.User, 1001, 1001)
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: true, UID: uid, GID: gid,
		HostPorts: map[string]int{"postgres": 15000, "turn-relay": 49200}, EnvFile: "/state/env",
		FilesDir: "/state/files", DataDir: "/state/data", Secrets: buildSecretPlan(spec.ResourceUID, spec),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unit, "--publish 0.0.0.0:49200-49400:49200-49400/udp") {
		t.Fatalf("unit missing UDP relay range publish:\n%s", unit)
	}
}

func TestRenderUnitDevicesAndRegistryAuthFile(t *testing.T) {
	spec := fullUnitSpec()
	spec.Devices = []string{"/dev/fuse"}
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: true, SELinux: false,
		UID: 1001, GID: 1001, OwnerUID: 1001, OwnerGID: 1001,
		HostPorts: map[string]int{"postgres": 15000}, EnvFile: "/state/env",
		FilesDir: "/state/files", DataDir: "/state/data", AuthFile: "/state/auth.json",
		Secrets: buildSecretPlan(spec.ResourceUID, spec),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--device /dev/fuse", "Environment=REGISTRY_AUTH_FILE=/state/auth.json"} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	unit2, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: fullUnitSpec(), Rootless: true, SELinux: false,
		UID: 1001, GID: 1001, OwnerUID: 1001, OwnerGID: 1001,
		HostPorts: map[string]int{"postgres": 15000}, EnvFile: "/state/env",
		FilesDir: "/state/files", DataDir: "/state/data",
		Secrets: buildSecretPlan("x", fullUnitSpec()),
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(unit2, "REGISTRY_AUTH_FILE") || strings.Contains(unit2, "--device") {
		t.Fatalf("unexpected authfile/device in default unit:\n%s", unit2)
	}
}
