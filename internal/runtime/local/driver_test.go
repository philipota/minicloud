package local

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/account"
	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/pki"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

var (
	_ cloudruntime.Runtime               = (*Driver)(nil)
	_ cloudruntime.BackupManager         = (*Driver)(nil)
	_ cloudruntime.BackupArtifactManager = (*Driver)(nil)
	_ cloudruntime.Execer                = (*Driver)(nil)
)

type fakeRunner struct {
	calls            []string
	active           bool
	secrets          map[string]string
	labels           map[string]string
	failSecretCreate bool
	lastSecretTemp   string
	stdin            []byte
	env              map[string]string
}

func (f *fakeRunner) RunWithEnv(ctx context.Context, env map[string]string, stdin []byte, name string, args ...string) ([]byte, error) {
	f.env = map[string]string{}
	for k, v := range env {
		f.env[k] = v
	}
	f.stdin = append([]byte(nil), stdin...)
	return f.Run(ctx, name, args...)
}

func TestDriverExecArgvAndStdin(t *testing.T) {
	runner := &fakeRunner{}
	d, _ := newTestDriver(t, "", "", runner)
	uid := "res-exec-1"
	_, err := d.Exec(context.Background(), uid, []string{"forgejo", "admin", "user", "list"},
		map[string]string{"FORGEJO_TOKEN": "super-secret-env"}, []byte("stdin-secret"))
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	want := "/usr/bin/podman exec -i --env FORGEJO_TOKEN minicloud-" + uid + " forgejo admin user list"
	if !runner.hasCall(want) {
		t.Fatalf("exec args mismatch, calls=%v want=%q", runner.calls, want)
	}
	if strings.Contains(runner.joined(), "super-secret-env") || strings.Contains(runner.joined(), "stdin-secret") {
		t.Fatalf("secret leaked in argv: %s", runner.joined())
	}
	if string(runner.stdin) != "stdin-secret" {
		t.Fatalf("stdin=%q", runner.stdin)
	}
	if runner.env["FORGEJO_TOKEN"] != "super-secret-env" {
		t.Fatalf("env=%v", runner.env)
	}
	if _, err := d.Exec(context.Background(), "../bad", []string{"id"}, nil, nil); err == nil {
		t.Fatal("invalid resource uid accepted")
	}
	if _, err := d.Exec(context.Background(), uid, nil, nil, nil); err == nil {
		t.Fatal("empty command accepted")
	}
}

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	base := filepath.Base(name)
	if base == "systemctl" {
		for _, a := range args {
			if a == "is-active" {
				if f.active {
					return []byte("active\n"), nil
				}
				return []byte("inactive\n"), nil
			}
		}
		return nil, nil
	}
	if base == "podman" {
		if len(args) >= 2 && args[0] == "secret" {
			switch args[1] {
			case "create":
				if f.failSecretCreate {
					return nil, errors.New("secret create failed")
				}
				if f.secrets == nil {
					f.secrets = map[string]string{}
				}
				if f.labels == nil {
					f.labels = map[string]string{}
				}
				tmpPath := args[len(args)-1]
				secret := args[len(args)-2]
				raw, err := os.ReadFile(tmpPath)
				if err != nil {
					return nil, err
				}
				f.lastSecretTemp = tmpPath
				f.secrets[secret] = string(raw)
				for i, a := range args {
					if a == "--label" && i+1 < len(args) {
						f.labels[secret] = strings.TrimPrefix(args[i+1], "minicloud.resource=")
					}
				}
				return nil, nil
			case "ls":
				for _, a := range args {
					if strings.HasPrefix(a, "label=") || strings.Contains(a, "label=") {
						return nil, errors.New("invalid filter label")
					}
				}
				names := make([]string, 0, len(f.secrets))
				for n := range f.secrets {
					names = append(names, n)
				}
				sort.Strings(names)
				if len(names) == 0 {
					return nil, nil
				}
				return []byte(strings.Join(names, "\n") + "\n"), nil
			case "inspect":
				name := ""
				if len(args) > 2 {
					name = args[2]
				}
				label := f.labels[name]
				raw, _ := json.Marshal(map[string]string{"minicloud.resource": label})
				return raw, nil
			case "rm":
				for _, n := range args[2:] {
					delete(f.secrets, n)
					delete(f.labels, n)
				}
				return nil, nil
			}
		}
	}
	return []byte(strings.TrimSpace(f.out())), nil
}

func (f *fakeRunner) out() string {
	if f.active {
		return "active\n"
	}
	return "inactive\n"
}

func (f *fakeRunner) hasCall(want string) bool {
	for _, c := range f.calls {
		if c == want {
			return true
		}
	}
	return false
}

func (f *fakeRunner) joined() string { return strings.Join(f.calls, "\n") }

func rootlessNow() bool { return os.Geteuid() != 0 }

func systemctlLine(parts ...string) string {
	if rootlessNow() {
		parts = append([]string{"--user"}, parts...)
	}
	return "systemctl " + strings.Join(parts, " ")
}

func newTestDriver(t *testing.T, ownerUser, ownerGroup string, runner *fakeRunner) (*Driver, string) {
	t.Helper()
	dir := t.TempDir()
	d, err := New(Config{
		StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), RuntimeBin: "/usr/bin/podman", SidecarBin: "/usr/local/bin/minicloud-sidecar",
		OwnerUser: ownerUser, OwnerGroup: ownerGroup, Runner: runner,
	})
	if err != nil {
		t.Fatal(err)
	}
	return d, dir
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestDriverEnsureObserveDeleteIsolation(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "orders", Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		Command: []string{"/usr/local/bin/docker-entrypoint.sh"},
		Args:    []string{"postgres", "-p", "15432"},
		Env:     map[string]string{"POSTGRES_DB": "orders"}, SecretEnv: map[string]string{"POSTGRES_PASSWORD": "s3cret"},
		Ports:         []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}},
		Volumes:       []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
		CPUMillicores: 250, MemoryMB: 256,
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	wantUnit := filepath.Join(dir, "systemd", "minicloud-"+uid+".service")
	if !obs.Running || obs.HostPorts["postgres"] < 15000 || obs.Unit != wantUnit {
		t.Fatalf("obs=%+v wantUnit=%s", obs, wantUnit)
	}
	unit := readFile(t, obs.Unit)
	// SELinux labeling (:Z) is only applied on hosts where SELinux is enforced;
	// GitHub runners do not expose /sys/fs/selinux/enforce.
	tlsCertsMount := ":/run/minicloud/tls/certs:ro"
	msiCertMount := ":/run/minicloud/msi:ro"
	if selinuxEnabled() {
		tlsCertsMount += ",Z"
		msiCertMount += ",Z"
	}
	for _, want := range []string{
		"Type=forking",
		"ExecStartPre=/usr/bin/podman pod create --replace --name minicloud-" + uid + "-pod",
		"--name minicloud-" + uid + "-msi",
		"--env MINICLOUD_MSI_CONFIG_FILE=/run/minicloud/msi/config.json",
		"--env MINICLOUD_MSI_IDENTITY_HEADER=minicloud",
		"ExecStart=/usr/bin/podman run -d --pod minicloud-" + uid + "-pod --name minicloud-" + uid,
		"ExecStop=-/usr/bin/podman pod stop --time 10 minicloud-" + uid + "-pod",
		"ExecStopPost=-/usr/bin/podman pod rm -f minicloud-" + uid + "-pod",
		"Restart=always",
		"--secret minicloud-" + uid + "-env-POSTGRES_PASSWORD,type=env,target=POSTGRES_PASSWORD",
		"--memory 256m",
		"--cpus 0.250",
		"--publish 127.0.0.1:" + strconv.Itoa(obs.HostPorts["postgres"]) + ":41000/tcp",
		"--name minicloud-" + uid + "-tls",
		"--label minicloud.role=tls-sidecar",
		tlsCertsMount,
		msiCertMount,
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "s3cret") {
		t.Fatalf("secret leaked in unit:\n%s", unit)
	}
	secretKey := "minicloud-" + uid + "-env-POSTGRES_PASSWORD"
	if runner.secrets[secretKey] != "s3cret" {
		t.Fatalf("secret captured=%q", runner.secrets[secretKey])
	}
	if _, err := os.Stat(runner.lastSecretTemp); !os.IsNotExist(err) {
		t.Fatalf("temp secret file remains: %s", runner.lastSecretTemp)
	}
	secretsDir := filepath.Join(dir, "resources", uid, "secrets")
	if entries, err := os.ReadDir(secretsDir); err != nil || len(entries) != 0 {
		t.Fatalf("secrets dir must not keep plaintext files: entries=%v err=%v", entries, err)
	}
	envPath := filepath.Join(dir, "resources", uid, "env")
	st, err := os.Stat(envPath)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("env mode err=%v st=%v", err, st)
	}
	envRaw := readFile(t, envPath)
	for _, want := range []string{
		"POSTGRES_DB=orders",
		"IDENTITY_ENDPOINT=http://127.0.0.1:42690/msi/token",
		"IDENTITY_HEADER=minicloud",
		"MSI_ENDPOINT=http://127.0.0.1:42690/msi/token",
		"MSI_SECRET=minicloud",
		"AZURE_POD_IDENTITY_AUTHORITY_HOST=http://127.0.0.1:42690",
	} {
		if !strings.Contains(envRaw, want) {
			t.Fatalf("env missing %q: %q", want, envRaw)
		}
	}
	for _, forbidden := range []string{
		"IDENTITY_SERVER_THUMBPRINT=",
		"IMDS_ENDPOINT=",
		"REGION_NAME=",
		"MSAL_FORCE_REGION=",
		"MSAL_DISABLE_REGION=",
		"AZURE_CLIENT_ID=",
		"AZURE_TENANT_ID=",
		"AZURE_CLIENT_SECRET=",
		"POSTGRES_PASSWORD",
		"s3cret",
	} {
		if strings.Contains(envRaw, forbidden) {
			t.Fatalf("env must not contain %q: %q", forbidden, envRaw)
		}
	}
	if !runner.hasCall(systemctlLine("daemon-reload")) ||
		!runner.hasCall(systemctlLine("is-active", "minicloud-"+uid+".service")) ||
		!runner.hasCall(systemctlLine("enable", "--now", "minicloud-"+uid+".service")) {
		t.Fatalf("runner calls missing start path:\n%s", runner.joined())
	}
	runner.active = true
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if !runner.hasCall(systemctlLine("restart", "minicloud-"+uid+".service")) {
		t.Fatalf("runner calls missing restart:\n%s", runner.joined())
	}
	obs2, err := d.Observe(context.Background(), uid)
	if err != nil || !obs2.Running {
		t.Fatalf("observe=%+v err=%v", obs2, err)
	}
	if err := d.Delete(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if !runner.hasCall(systemctlLine("disable", "--now", "minicloud-"+uid+".service")) {
		t.Fatalf("delete did not disable unit:\n%s", runner.joined())
	}
	for _, want := range []string{
		"/usr/bin/podman pod rm -f minicloud-" + uid + "-pod",
		"/usr/bin/podman secret rm " + secretKey,
	} {
		if !runner.hasCall(want) {
			t.Fatalf("delete missing %q:\n%s", want, runner.joined())
		}
	}
	if _, err := os.Stat(obs.Unit); !os.IsNotExist(err) {
		t.Fatalf("unit not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "resources", uid, "data")); err != nil {
		t.Fatalf("persistent data dir must be preserved on delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "resources", uid, "meta.json")); !os.IsNotExist(err) {
		t.Fatalf("runtime metadata not removed: %v", err)
	}
	if _, ok := d.ports.load().Ports[uid+"/postgres"]; ok {
		t.Fatal("port not released")
	}
	if err := d.Delete(context.Background(), uid); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}

func TestDriverPortStabilityAndDistinctResources(t *testing.T) {
	dir := t.TempDir()
	mk := func() *Driver {
		d, err := New(Config{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), RuntimeBin: "/usr/bin/podman", SidecarBin: "/usr/local/bin/minicloud-sidecar", Runner: &fakeRunner{}})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := mk()
	base := cloudruntime.ServiceSpec{Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57", Ports: []cloudruntime.Port{{Name: "p", ContainerPort: 5432}}}
	a := base
	a.ResourceUID = "11111111-1111-7111-8111-111111111111"
	b := base
	b.ResourceUID = "22222222-2222-7222-8222-222222222222"
	oa, err := d.Ensure(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	ob, err := d.Ensure(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	if oa.HostPorts["p"] == ob.HostPorts["p"] {
		t.Fatalf("port collision: %+v %+v", oa, ob)
	}
	oa2, err := mk().Ensure(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	if oa2.HostPorts["p"] != oa.HostPorts["p"] {
		t.Fatalf("port not stable: %d vs %d", oa2.HostPorts["p"], oa.HostPorts["p"])
	}
}

func TestDriverMountsFilesAndSecretFiles(t *testing.T) {
	cur, err := account.Current()
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, cur.User, cur.Group, runner)
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "app", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea", User: "1000:2000", WorkingDir: "/app",
		Files: []cloudruntime.FileMount{
			{Path: "/etc/app/config.txt", Content: "mode=prod", Mode: 0o644},
		},
		SecretBindings: []cloudruntime.SecretBinding{
			{Name: "token", Ref: "secret://app/token", Mode: 0o600, Path: "token", ReloadMode: "file-reload"},
		},
		SecretProjection: testProjection(uid),
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	unit := readFile(t, obs.Unit)
	resDir := filepath.Join(dir, "resources", uid)
	projDir := projectionDirFor(dir, uid)
	for _, want := range []string{
		"--user 1000:2000",
		"--workdir /app",
		"--volume " + filepath.Join(resDir, "files", "0") + ":/etc/app/config.txt:ro",
		"--volume " + projDir + ":/run/minicloud/secrets:ro",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "top-secret") {
		t.Fatalf("secret leaked in unit:\n%s", unit)
	}
	if strings.Contains(unit, "type=mount") {
		t.Fatalf("projected file secret must not become a Podman file secret:\n%s", unit)
	}
	normalPath := filepath.Join(resDir, "files", "0")
	st, err := os.Stat(normalPath)
	if err != nil || st.Mode().Perm() != 0o644 || !account.Owns(normalPath, cur) {
		t.Fatalf("normal file st=%v err=%v", st, err)
	}
	if _, err := os.Stat(filepath.Join(resDir, "files", "1")); !os.IsNotExist(err) {
		t.Fatalf("secret file must not be persisted: %v", err)
	}
	_ = runner
}

func TestDriverStagesWorkloadSidecarFiles(t *testing.T) {
	cur, err := account.Current()
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, cur.User, cur.Group, runner)
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "meet", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		Sidecars: []cloudruntime.Sidecar{{
			Name: "prosody", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
			Files: []cloudruntime.FileMount{
				{Path: "/prosody-plugins-custom/mod_minicloud_rooms.lua", Content: "local ok = true", Mode: 0o644},
			},
			SecretBindings: []cloudruntime.SecretBinding{
				{Name: "internal", Ref: "secret://meet/internal", Mode: 0o600, Path: "internal", ReloadMode: "container-restart"},
			},
		}},
		SecretProjection: testProjection(uid),
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	unit := readFile(t, obs.Unit)
	resDir := filepath.Join(dir, "resources", uid)
	normalPath := filepath.Join(resDir, "files", "sidecar-prosody", "0")
	projDir := projectionDirFor(dir, uid)
	for _, want := range []string{
		"--volume " + normalPath + ":/prosody-plugins-custom/mod_minicloud_rooms.lua:ro",
		"--volume " + projDir + ":/run/minicloud/secrets:ro",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "type=mount") {
		t.Fatalf("sidecar secret must be projected, not a Podman file secret:\n%s", unit)
	}
	if strings.Contains(unit, "local ok = true") || strings.Contains(unit, "internal-secret") {
		t.Fatalf("sidecar file content leaked in unit:\n%s", unit)
	}
	st, err := os.Stat(normalPath)
	if err != nil || st.Mode().Perm() != 0o644 || !account.Owns(normalPath, cur) {
		t.Fatalf("sidecar file st=%v err=%v", st, err)
	}
	raw, err := os.ReadFile(normalPath)
	if err != nil || string(raw) != "local ok = true" {
		t.Fatalf("sidecar file content=%q err=%v", raw, err)
	}
	_ = runner
}

func TestDriverMountsSidecarFilesAndScopedSidecarSecretFiles(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "chat", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		Sidecars: []cloudruntime.Sidecar{{
			Name:  "prosody",
			Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
			Files: []cloudruntime.FileMount{
				{Path: "/etc/prosody/prosody.cfg.lua", Content: "cfg", Mode: 0o644},
			},
			SecretBindings: []cloudruntime.SecretBinding{
				{Name: "secret-lua", Ref: "secret://chat/secret-lua", Mode: 0o600, Path: "secret.lua", ReloadMode: "container-restart"},
			},
		}},
		SecretProjection: testProjection(uid),
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	unit := readFile(t, obs.Unit)
	resDir := filepath.Join(dir, "resources", uid)
	wantPlain := filepath.Join(resDir, "files", "sidecar-prosody", "0") + ":/etc/prosody/prosody.cfg.lua:ro"
	if !strings.Contains(unit, wantPlain) {
		t.Fatalf("unit missing sidecar file mount %q:\n%s", wantPlain, unit)
	}
	projDir := projectionDirFor(dir, uid)
	if !strings.Contains(unit, "--volume "+projDir+":/run/minicloud/secrets:ro") {
		t.Fatalf("unit missing sidecar projection mount:\n%s", unit)
	}
	if strings.Contains(unit, "sidecar-secret-file") || strings.Contains(unit, "type=mount") {
		t.Fatalf("sidecar secret leaked or became a file secret:\n%s", unit)
	}
	if got := readFile(t, filepath.Join(resDir, "files", "sidecar-prosody", "0")); got != "cfg" {
		t.Fatalf("sidecar plain file content=%q", got)
	}
	_ = runner
}

func TestDriverRejectsRootlessSidecarUserMismatch(t *testing.T) {
	cur, err := account.Current()
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	d, _ := newTestDriver(t, cur.User, cur.Group, runner)
	if !d.rootless {
		t.Skip("rootless-only constraint")
	}
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "meet", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		Sidecars: []cloudruntime.Sidecar{{
			Name:  "prosody",
			Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
			User:  strconv.Itoa(cur.UID+1) + ":" + strconv.Itoa(cur.GID+1),
		}},
	}
	if _, err := d.Ensure(context.Background(), spec); err == nil || !strings.Contains(err.Error(), "rootless keep-id") {
		t.Fatalf("rootless sidecar user mismatch err=%v", err)
	}
}

func TestDriverAcceptsRootlessSidecarRootUser(t *testing.T) {
	cur, err := account.Current()
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	d, _ := newTestDriver(t, cur.User, cur.Group, runner)
	if !d.rootless {
		t.Skip("rootless-only constraint")
	}
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "chat", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		Sidecars: []cloudruntime.Sidecar{{
			Name:  "snikket",
			Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
			User:  "0:0",
		}},
	}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatalf("rootless root sidecar rejected: %v", err)
	}
}

func TestSidecarOwnerResolution(t *testing.T) {
	cur, err := account.Current()
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	d, _ := newTestDriver(t, cur.User, cur.Group, runner)
	spec := cloudruntime.ServiceSpec{
		ResourceUID: "11111111-1111-7111-8111-111111111111",
		Name:        "meet",
		Image:       "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		VolumeOwner: "2000:2001",
		User:        "1001:1001",
	}
	explicit := cloudruntime.Sidecar{Name: "prosody", User: "1000:2000"}
	d.rootless = false
	if got := d.sidecarOwnerFor(spec, explicit); got.UID != 1000 || got.GID != 2000 {
		t.Fatalf("rootful explicit sidecar owner=%+v", got)
	}
	defaulted := cloudruntime.Sidecar{Name: "prosody"}
	if got := d.sidecarOwnerFor(spec, defaulted); got.UID != 2000 || got.GID != 2001 {
		t.Fatalf("rootful default sidecar owner=%+v", got)
	}
	d.rootless = true
	if got := d.sidecarOwnerFor(spec, explicit); got.UID != cur.UID || got.GID != cur.GID {
		t.Fatalf("rootless sidecar owner=%+v want current %d:%d", got, cur.UID, cur.GID)
	}
}

func TestDriverSecretEnvPreservesContentVerbatim(t *testing.T) {
	runner := &fakeRunner{}
	d, _ := newTestDriver(t, "", "", runner)
	uid := "11111111-1111-7111-8111-111111111111"
	content := "%n $HOME \"quoted\""
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "app", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		SecretEnv: map[string]string{"TOKEN": content},
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	unit := readFile(t, obs.Unit)
	if strings.Contains(unit, "%n") || strings.Contains(unit, "quoted") {
		t.Fatalf("secret content leaked in unit:\n%s", unit)
	}
	if got := runner.secrets["minicloud-"+uid+"-env-TOKEN"]; got != content {
		t.Fatalf("secret content altered: %q", got)
	}
}

func TestEnsureReplacesAndPrunesSecrets(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{ResourceUID: uid, Name: "app", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		SecretEnv: map[string]string{"A": "one", "B": "two"}}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	spec.SecretEnv = map[string]string{"A": "one-new", "C": "three"}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	nameA := "minicloud-" + uid + "-env-A"
	nameB := "minicloud-" + uid + "-env-B"
	nameC := "minicloud-" + uid + "-env-C"
	if runner.secrets[nameA] != "one-new" || runner.secrets[nameC] != "three" {
		t.Fatalf("secrets=%v", runner.secrets)
	}
	if _, ok := runner.secrets[nameB]; ok {
		t.Fatalf("stale secret B still present: %v", runner.secrets)
	}
	if !runner.hasCall("/usr/bin/podman secret rm " + nameB) {
		t.Fatalf("stale secret not removed:\n%s", runner.joined())
	}
	var meta resourceMeta
	raw, err := os.ReadFile(filepath.Join(dir, "resources", uid, "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	gotNames := append([]string{}, meta.SecretNames...)
	sort.Strings(gotNames)
	wantNames := []string{nameA, nameC}
	sort.Strings(wantNames)
	if strings.Join(gotNames, ",") != strings.Join(wantNames, ",") {
		t.Fatalf("meta secretNames=%v want=%v", gotNames, wantNames)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "resources", uid, "secrets")); err != nil || len(entries) != 0 {
		t.Fatalf("temp secrets remain: entries=%v err=%v", entries, err)
	}
}

func TestEnsureSecretCreateFailureRemovesTempFile(t *testing.T) {
	cur, err := account.Current()
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{failSecretCreate: true}
	d, dir := newTestDriver(t, cur.User, cur.Group, runner)
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{ResourceUID: uid, Name: "app", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		SecretEnv: map[string]string{"TOKEN": "s3cret"}}
	if _, err := d.Ensure(context.Background(), spec); err == nil {
		t.Fatal("expected secret create failure")
	}
	secretsDir := filepath.Join(dir, "resources", uid, "secrets")
	if entries, err := os.ReadDir(secretsDir); err != nil || len(entries) != 0 {
		t.Fatalf("temp secret remains after failure: entries=%v err=%v", entries, err)
	}
	if err := filepath.Walk(filepath.Join(dir, "resources", uid), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		raw, rerr := os.ReadFile(path)
		if rerr == nil && strings.Contains(string(raw), "s3cret") {
			t.Fatalf("plaintext secret persisted in %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteCleansLabelOrphans(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{ResourceUID: uid, Name: "app", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		SecretEnv: map[string]string{"A": "one"}}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	nameA := "minicloud-" + uid + "-env-A"
	orphan := "minicloud-" + uid + "-env-ORPHAN"
	runner.secrets[orphan] = "orphan"
	if runner.labels == nil {
		runner.labels = map[string]string{}
	}
	runner.labels[orphan] = uid
	if err := d.Delete(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if !runner.hasCall("/usr/bin/podman secret rm "+nameA) || !runner.hasCall("/usr/bin/podman secret rm "+orphan) {
		t.Fatalf("orphan secret not removed:\n%s\nremaining=%v", runner.joined(), runner.secrets)
	}
	_ = dir
}

func TestDriverHostNetworkCapabilitiesConfig(t *testing.T) {
	runner := &fakeRunner{}
	d, _ := newTestDriver(t, "", "", runner)
	spec := cloudruntime.ServiceSpec{
		ResourceUID: "control-plane-db-test", Name: "db", Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		HostNetwork: true, Capabilities: []string{"CAP_CHOWN", "CAP_SETUID", "CAP_SETGID"},
		Ports: []cloudruntime.Port{{Name: "db", ContainerPort: 5432, HostPort: 25433}},
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	unit := readFile(t, obs.Unit)
	for _, want := range []string{"--network host", "--cap-add CHOWN", "--cap-add SETUID", "--cap-add SETGID"} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "--publish") {
		t.Fatalf("host network must not publish ports:\n%s", unit)
	}
}

func TestDriverDefaultsContainerProcessAndFilesToOwner(t *testing.T) {
	cur, err := account.Current()
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, cur.User, cur.Group, runner)
	spec := cloudruntime.ServiceSpec{
		ResourceUID: "owner-test", Name: "app", Image: "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea",
		Env:     map[string]string{"APP_MODE": "prod"},
		Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		Files:   []cloudruntime.FileMount{{Path: "/etc/app.conf", Content: "ok", Mode: 0o600}},
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	resDir := filepath.Join(dir, "resources", spec.ResourceUID)
	unit := readFile(t, obs.Unit)
	wantUser := strconv.Itoa(cur.UID) + ":" + strconv.Itoa(cur.GID)
	if !strings.Contains(unit, "--user "+wantUser) {
		t.Fatalf("unit should use owner %s:\n%s", wantUser, unit)
	}
	for _, path := range []string{
		resDir,
		filepath.Join(resDir, "data", "data"),
		filepath.Join(resDir, "files"),
		filepath.Join(resDir, "files", "0"),
		filepath.Join(resDir, "env"),
		filepath.Join(resDir, "resource.json"),
	} {
		if !account.Owns(path, cur) {
			t.Fatalf("%s is not owned by %s (%d:%d)", path, cur.User, cur.UID, cur.GID)
		}
	}
}

func TestDriverCorvusRequiresRootlessAndUsesApplicationAccount(t *testing.T) {
	cur, err := account.Current()
	if err != nil {
		t.Fatal(err)
	}
	spec := edge.CorvusContainerSpec(edge.CorvusRuntimeConfig{SetupToken: "setup-token-test-0123456789"})
	spec.SecretProjection = testProjection(spec.ResourceUID)
	rootful, _ := newTestDriver(t, cur.User, cur.Group, &fakeRunner{})
	rootful.rootless = false
	if _, err := rootful.Ensure(context.Background(), spec); err == nil || !strings.Contains(err.Error(), "rootless") {
		t.Fatalf("rootful Corvus must fail closed, got %v", err)
	}

	runner := &fakeRunner{}
	d, dir := newTestDriver(t, cur.User, cur.Group, runner)
	d.rootless = true
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatalf("Corvus rootless Ensure: %v", err)
	}
	unit := readFile(t, obs.Unit)
	names := deploymentNamesFor(spec)
	wantUser := strconv.Itoa(cur.UID) + ":" + strconv.Itoa(cur.GID)
	projDir := projectionDirFor(dir, spec.ResourceUID)
	for _, want := range []string{
		"--userns=keep-id:uid=" + strconv.Itoa(cur.UID) + ",gid=" + strconv.Itoa(cur.GID),
		"--network pasta:--map-host-loopback=" + cloudruntime.RootlessHostLoopbackAddr,
		"--publish 0.0.0.0:" + strconv.Itoa(edge.DefaultCorvusHTTPPort) + ":80/tcp",
		"--publish 0.0.0.0:" + strconv.Itoa(edge.DefaultCorvusHTTPSPort) + ":443/tcp",
		"--publish 0.0.0.0:" + strconv.Itoa(edge.DefaultCorvusHTTPSPort) + ":443/udp",
		"--publish 0.0.0.0:" + strconv.Itoa(edge.DefaultCorvusMQTTTLSHostPort) + ":" + strconv.Itoa(edge.DefaultCorvusMQTTTLSContainerPort) + "/tcp",
		"--publish 127.0.0.1:9443:9443/tcp",
		"--publish 127.0.0.1:9200:9200/tcp",
		"--user " + wantUser,
		"--volume " + projDir + ":/run/minicloud/secrets:ro",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("Corvus rootless unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "type=mount") {
		t.Fatalf("Corvus setup token must be projected, not a Podman file secret:\n%s", unit)
	}
	if !strings.Contains(unit, "--cap-add NET_BIND_SERVICE") {
		t.Fatalf("Corvus rootless unit must keep pod-local CAP_NET_BIND_SERVICE for internal 80/443:\n%s", unit)
	}
	for _, forbidden := range []string{"--network host", "--user 10001", "uid=10001", "gid=10001", "--publish 0.0.0.0:80:"} {
		if strings.Contains(unit, forbidden) {
			t.Fatalf("Corvus rootless unit must not contain %q:\n%s", forbidden, unit)
		}
	}
	if d.HostLoopbackHost() != cloudruntime.RootlessHostLoopbackAddr || rootful.HostLoopbackHost() != "" {
		t.Fatalf("host loopback mapping rootless=%q rootful=%q", d.HostLoopbackHost(), rootful.HostLoopbackHost())
	}
	dataDir := filepath.Join(d.resourceDirFor(names), "volumes", "data")
	if !account.Owns(dataDir, cur) {
		t.Fatalf("Corvus /data volume %s is not owned by application account %s (%d:%d)", dataDir, cur.User, cur.UID, cur.GID)
	}
}

func TestRenderUnitRootlessAddsNamespacedLowPortCapability(t *testing.T) {
	spec := cloudruntime.ServiceSpec{
		ResourceUID: "low-port-rootless", Name: "web", Image: testImage,
		Ports: []cloudruntime.Port{{Name: "http", ContainerPort: 80, Protocol: "tcp"}},
	}
	if unit := renderTestUnit(t, spec, false, false); strings.Contains(unit, "NET_BIND_SERVICE") {
		t.Fatalf("rootful unit must not auto-add NET_BIND_SERVICE:\n%s", unit)
	}
	unit := renderTestUnit(t, spec, true, false)
	if !strings.Contains(unit, "--cap-add NET_BIND_SERVICE") {
		t.Fatalf("rootless unit with internal port 80 must add namespaced CAP_NET_BIND_SERVICE:\n%s", unit)
	}
	spec.Capabilities = []string{"CAP_NET_BIND_SERVICE"}
	unit = renderTestUnit(t, spec, true, false)
	if strings.Count(unit, "--cap-add") != 1 {
		t.Fatalf("NET_BIND_SERVICE must not be duplicated:\n%s", unit)
	}
}

func TestRenderUnitCorvusRootlessMapsApplicationAccountWithKeepID(t *testing.T) {
	spec := edge.CorvusContainerSpec(edge.CorvusRuntimeConfig{SetupToken: "setup-token-test-0123456789"})
	spec.SecretProjection = testProjection(spec.ResourceUID)
	uid, gid := parseUserSpec(spec.User, 1001, 1001)
	names := deploymentNamesFor(spec)
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: true,
		UID: uid, GID: gid, HostPorts: map[string]int{"http": 8080, "https": 8443, "https-udp": 8443, "mqtt-tls": edge.DefaultCorvusMQTTTLSHostPort, "admin": 9443, "health": 9200},
		EnvFile: "/state/env", FilesDir: "/state/files", DataDir: "/state/data",
		Secrets:               buildSecretPlan(names.SecretPrefix, spec),
		ProjectionDir:         "/state/projection",
		SidecarBinary:         "/usr/bin/minicloud-sidecar",
		SecretSyncConfigPath:  "/state/secret-sync.json",
		SecretSyncIdentityDir: "/state/msi",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--userns=keep-id:uid=1001,gid=1001",
		"--network pasta:--map-host-loopback=169.254.1.2",
		"--publish 0.0.0.0:8080:80/tcp",
		"--publish 0.0.0.0:8443:443/tcp",
		"--publish 0.0.0.0:8443:443/udp",
		"--publish 0.0.0.0:8883:8883/tcp",
		"--publish 127.0.0.1:9443:9443/tcp",
		"--publish 127.0.0.1:9200:9200/tcp",
		"--user 1001:1001",
		"--volume /state/projection:/run/minicloud/secrets:ro",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("Corvus rootless unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "type=mount") {
		t.Fatalf("Corvus setup token must be projected, not a Podman file secret:\n%s", unit)
	}
	if strings.Contains(unit, "10001") {
		t.Fatalf("Corvus rootless unit still references image-default UID 10001:\n%s", unit)
	}
}

func TestDriverBackupRestoreDataDir(t *testing.T) {
	d, dir := newTestDriver(t, "", "", &fakeRunner{})
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{ResourceUID: uid, Name: "orders", Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
		Ports:   []cloudruntime.Port{{Name: "p", ContainerPort: 5432}}}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(dir, "resources", uid, "data", "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dataFile := filepath.Join(dataDir, "orders.txt")
	if err := os.WriteFile(dataFile, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	backupPath, err := d.Backup(context.Background(), uid)
	if err != nil || !strings.HasSuffix(backupPath, ".tar.gz") {
		t.Fatalf("backup=%q err=%v", backupPath, err)
	}
	if err := os.WriteFile(dataFile, []byte("after"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.Restore(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if raw := readFile(t, dataFile); raw != "before" {
		t.Fatalf("restore=%q", raw)
	}
}

func TestBackupArtifactManagerPathValidation(t *testing.T) {
	d, dir := newTestDriver(t, "", "", &fakeRunner{})
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{ResourceUID: uid, Name: "orders", Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}}}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(dir, "resources", uid, "data", "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dataFile := filepath.Join(dataDir, "orders.txt")
	if err := os.WriteFile(dataFile, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	backupPath, err := d.Backup(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	// Restore from an explicit backup path.
	if err := os.WriteFile(dataFile, []byte("after"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.RestoreBackup(context.Background(), uid, backupPath); err != nil {
		t.Fatal(err)
	}
	if raw := readFile(t, dataFile); raw != "before" {
		t.Fatalf("restore=%q", raw)
	}
	// Delete the artifact.
	if err := d.DeleteBackup(context.Background(), uid, backupPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backupPath); !os.IsNotExist(err) {
		t.Fatalf("backup not deleted: %v", err)
	}
	// Paths outside <stateDir>/backups/<uid>/ are rejected (no arbitrary file access).
	outside := filepath.Join(dir, "resources", uid, "data", "data", "orders.txt")
	if err := d.DeleteBackup(context.Background(), uid, outside); err == nil {
		t.Fatal("expected error deleting path outside backup dir")
	}
	if err := d.RestoreBackup(context.Background(), uid, outside); err == nil {
		t.Fatal("expected error restoring path outside backup dir")
	}
	// Traversal via .. resolves outside the backup dir and is rejected.
	traversal := filepath.Join(dir, "backups", uid, "..", "..", "resources", uid, "data", "data", "orders.txt")
	if err := d.DeleteBackup(context.Background(), uid, traversal); err == nil {
		t.Fatal("expected error deleting traversal path")
	}
	// The out-of-scope file must remain untouched.
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file should remain: %v", err)
	}
}

func TestDriverInternalAliasAndNativeTLSLiveMount(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "uid-local-tls-1"
	req := pki.ServerLeafRequest(uid, "home.lab")
	if _, _, _, err := d.pki.EnsureLeaf("tls-"+uid, req, time.Time{}); err != nil {
		t.Fatal(err)
	}
	leafDir, err := d.pki.LeafPath("tls-" + uid)
	if err != nil {
		t.Fatal(err)
	}
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "orders", Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57", NativeTLS: true,
		Env: map[string]string{"MINICLOUD_INTERNAL_HOST": "orders.prod.acme.home.lab"},
		Files: []cloudruntime.FileMount{
			{Path: "/etc/minicloud/pg/tls/fullchain.pem", Content: "old-cert", Mode: 0o644},
			{Path: "/etc/minicloud/pg/tls/key.pem", Content: "old-key", Mode: 0o600},
			{Path: "/etc/minicloud/pg/tls/ca.crt", Content: "old-ca", Mode: 0o644},
			{Path: "/etc/minicloud/pg/pg_hba.conf", Content: "hostssl all all all all", Mode: 0o644},
		},
		Ports: []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}},
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	unit := readFile(t, obs.Unit)
	for _, want := range []string{
		"--add-host orders.prod.acme.home.lab:host-gateway",
		"--volume " + leafDir + ":/etc/minicloud/pg/tls:ro",
		"/etc/minicloud/pg/pg_hba.conf:ro",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "old-key") || strings.Contains(unit, "old-cert") {
		t.Fatalf("static native TLS material leaked in unit:\n%s", unit)
	}
	if _, err := os.Stat(filepath.Join(dir, "resources", uid, "files", "0")); !os.IsNotExist(err) {
		t.Fatalf("static native TLS file should not be written: %v", err)
	}
	if _, exists := runner.secrets["minicloud-"+uid+"-file-1"]; exists {
		t.Fatalf("native TLS key must be mounted live, not copied into a podman secret: %v", runner.secrets)
	}
}

func TestDriverRootlessPrivilegedHostPortsAndVolumeOwnerMapping(t *testing.T) {
	runner := &fakeRunner{}
	d, _ := newTestDriver(t, "", "", runner)
	d.rootless = true
	spec := cloudruntime.ServiceSpec{
		ResourceUID: "r-rootless", Image: testImage, HostNetwork: true,
		User: "10001:10001", VolumeOwner: "10001:10001",
		Ports: []cloudruntime.Port{{Name: "http", ContainerPort: 80, HostPort: 80}},
	}
	if err := d.validateRootlessHostPorts(spec); err == nil {
		t.Fatal("rootless privileged host port accepted")
	}
	spec.Ports[0].HostPort = 18080
	if err := d.validateRootlessHostPorts(spec); err != nil {
		t.Fatalf("rootless high port rejected: %v", err)
	}
	oldPath := unprivilegedPortStartPath
	unprivilegedPortStartPath = filepath.Join(t.TempDir(), "missing-sysctl")
	t.Cleanup(func() { unprivilegedPortStartPath = oldPath })
	if err := d.validateRootlessHostPorts(spec); err == nil || !strings.Contains(err.Error(), "ip_unprivileged_port_start") {
		t.Fatalf("rootless unreadable sysctl must fail closed: %v", err)
	}
	unprivilegedPortStartPath = oldPath
	owner := d.volumeOwnerFor(spec)
	if owner.UID != d.owner.UID || owner.GID != d.owner.GID {
		t.Fatalf("rootless volume owner=%+v want host app owner %+v", owner, d.owner)
	}
	d.rootless = false
	if err := d.validateRootlessHostPorts(spec); err != nil {
		t.Fatalf("rootful validation failed: %v", err)
	}
	owner = d.volumeOwnerFor(spec)
	if owner.UID != 10001 || owner.GID != 10001 {
		t.Fatalf("rootful volume owner=%+v want 10001:10001", owner)
	}
}

func TestDriverReadableLayoutRenameAndZombieCleanup(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "homelab-db",
		Tenant: "Homelab", ServiceType: "paas", Service: "postgresql", Instance: "homelab-db",
		Image:   testImage,
		Ports:   []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}},
		Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	names := deploymentNamesFor(spec)
	resDir := filepath.Join(dir, "pods", "paas", "homelab", "postgresql-homelab-db-0193f4c2")
	if obs.Unit != filepath.Join(dir, "systemd", names.Unit) {
		t.Fatalf("unit=%q want=%q", obs.Unit, filepath.Join(dir, "systemd", names.Unit))
	}
	unit := readFile(t, obs.Unit)
	for _, want := range []string{
		"--name " + names.Pod,
		"--name " + names.App,
		"--name " + names.MSI,
		"--name " + names.TLS,
		"minicloud.tenant=homelab",
		"minicloud.service.type=paas",
		"minicloud.service=postgresql",
		"minicloud.instance=homelab-db",
		filepath.Join(resDir, "volumes", "data") + ":/var/lib/postgresql/data:rw",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "resources", uid)); !os.IsNotExist(err) {
		t.Fatalf("legacy UUID directory should not be used for new deployments: %v", err)
	}
	dataFile := filepath.Join(resDir, "volumes", "data", "orders.txt")
	if err := os.WriteFile(dataFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Rename the resource instance: old unit/pod/container must be removed and
	// data preserved under the new readable path (no zombie deployment).
	renamed := spec
	renamed.Name = "orders"
	renamed.Instance = "orders"
	if _, err := d.Ensure(context.Background(), renamed); err != nil {
		t.Fatal(err)
	}
	newNames := deploymentNamesFor(renamed)
	newDir := filepath.Join(dir, "pods", "paas", "homelab", "postgresql-orders-0193f4c2")
	if readFile(t, filepath.Join(newDir, "volumes", "data", "orders.txt")) != "keep" {
		t.Fatal("data not preserved across readable rename migration")
	}
	if _, err := os.Stat(resDir); !os.IsNotExist(err) {
		t.Fatalf("old deployment directory still exists: %v", err)
	}
	for _, want := range []string{
		systemctlLine("disable", "--now", names.Unit),
		"/usr/bin/podman pod rm -f " + names.Pod,
		"/usr/bin/podman rm -f " + names.App,
	} {
		if !runner.hasCall(want) {
			t.Fatalf("rename cleanup missing %q:\n%s", want, runner.joined())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "systemd", names.Unit)); !os.IsNotExist(err) {
		t.Fatalf("old unit not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "systemd", newNames.Unit)); err != nil {
		t.Fatalf("new unit missing: %v", err)
	}
	// Delete removes metadata but preserves readable volume data.
	if err := d.Delete(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(newDir, "volumes", "data", "orders.txt")) != "keep" {
		t.Fatal("data not preserved after delete")
	}
	if _, err := os.Stat(filepath.Join(newDir, "resource.json")); !os.IsNotExist(err) {
		t.Fatalf("metadata not removed on delete: %v", err)
	}
	if !runner.hasCall("/usr/bin/podman pod rm -f " + newNames.Pod) {
		t.Fatalf("delete did not remove readable pod:\n%s", runner.joined())
	}
}

func TestTolerateRootlessVolumeError(t *testing.T) {
	perm := &os.PathError{Op: "open", Path: "/volumes/data", Err: os.ErrPermission}
	if err := tolerateRootlessVolumeError(true, perm); err != nil {
		t.Fatalf("rootless permission error should be tolerated: %v", err)
	}
	if err := tolerateRootlessVolumeError(false, perm); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("rootful permission error must be returned: %v", err)
	}
	if err := tolerateRootlessVolumeError(true, errors.New("boom")); err == nil {
		t.Fatal("non-permission error must be returned")
	}
}

func TestDriverWorkloadEnvAndRegistryAuthFile(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "app", Image: "registry.home.lab/t/p/app@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		TenantUID: "tenant-uid", ProjectUID: "project-uid",
		Env:           map[string]string{"APP_ENV": "prod"},
		Ports:         []cloudruntime.Port{{Name: "http", ContainerPort: 8080, Protocol: "tcp"}},
		ImagePullAuth: `{"auths":{"registry.home.lab":{"auth":"dXNlcjpwYXNz"}}}`,
		Devices:       []string{"/dev/fuse"},
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if !obs.Running {
		t.Fatal("not running")
	}
	envRaw := readFile(t, filepath.Join(dir, "resources", uid, "env"))
	for _, want := range []string{
		"APP_ENV=prod", "PORT=8080", "MINICLOUD_TENANT_UID=tenant-uid", "MINICLOUD_PROJECT_UID=project-uid",
		"MINICLOUD_REGION=local", "MINICLOUD_CA_BUNDLE=/etc/minicloud/ca/trust-bundle.pem",
		"MINICLOUD_SERVICE_CONNECTORS_FILE=/run/minicloud/service-connectors.json", "MINICLOUD_URL=https://",
	} {
		if !strings.Contains(envRaw, want) {
			t.Fatalf("env missing %q: %q", want, envRaw)
		}
	}
	authPath := filepath.Join(dir, "resources", uid, "auth.json")
	st, err := os.Stat(authPath)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("auth file mode err=%v st=%v", err, st)
	}
	if got := readFile(t, authPath); !strings.Contains(got, "registry.home.lab") {
		t.Fatalf("auth file=%q", got)
	}
	unit := readFile(t, obs.Unit)
	for _, want := range []string{"Environment=REGISTRY_AUTH_FILE=" + authPath, "--device /dev/fuse"} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "dXNlcjpwYXNz") {
		t.Fatalf("auth secret leaked in unit")
	}
	// A subsequent apply without auth removes the stale auth file.
	spec.ImagePullAuth = ""
	spec.Devices = nil
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(authPath); !os.IsNotExist(err) {
		t.Fatalf("stale auth file remains: %v", err)
	}
}
