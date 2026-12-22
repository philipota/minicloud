package unix

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/account"

	cloudruntime "github.com/philipota/arp-homelab/cloud/internal/runtime"
)

type fakeRunner struct {
	calls []string
	out   string
}

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return []byte(f.out), nil
}

type fakePreparer struct{ prepared []string }

func (f *fakePreparer) Prepare(ctx context.Context, image, rootfs string) error {
	f.prepared = append(f.prepared, image+"->"+rootfs)
	return os.MkdirAll(rootfs, 0o755)
}

func TestDriverEnsureObserveDeleteIsolation(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{out: "active\n"}
	prep := &fakePreparer{}
	d, err := New(Config{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), RuntimeBin: "crun", Runner: runner, Preparer: prep})
	if err != nil {
		t.Fatal(err)
	}
	spec := cloudruntime.ServiceSpec{ResourceUID: "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d", Name: "orders", Image: "docker.io/library/postgres:17", Env: map[string]string{"POSTGRES_DB": "orders"}, SecretEnv: map[string]string{"POSTGRES_PASSWORD": "s3cret"}, Ports: []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}}, Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}}, CPUMillicores: 250, MemoryMB: 256}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if !obs.Running || obs.HostPorts["postgres"] < 15000 || obs.Unit == "" {
		t.Fatalf("obs=%+v", obs)
	}
	unitRaw, _ := os.ReadFile(obs.Unit)
	if strings.Contains(string(unitRaw), "s3cret") {
		t.Fatalf("secret leaked in unit: %s", unitRaw)
	}
	if !strings.Contains(string(unitRaw), "ExecStart=crun run --bundle") || !strings.Contains(string(unitRaw), "Slice=minicloud.slice") {
		t.Fatalf("unit bad: %s", unitRaw)
	}
	cfgPath := filepath.Join(dir, "resources", spec.ResourceUID, "bundle", "config.json")
	st, _ := os.Stat(cfgPath)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("config perm=%o", st.Mode().Perm())
	}
	cfgRaw, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(cfgRaw), "s3cret") {
		t.Fatal("secret env missing from bundle config")
	}
	secretFile := filepath.Join(dir, "resources", spec.ResourceUID, "secrets", "POSTGRES_PASSWORD")
	st, err = os.Stat(secretFile)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("secret file err=%v mode=%v", err, st)
	}
	obs2, err := d.Observe(context.Background(), spec.ResourceUID)
	if err != nil || !obs2.Running {
		t.Fatalf("observe=%+v err=%v", obs2, err)
	}
	if err := d.Delete(context.Background(), spec.ResourceUID); err != nil {
		t.Fatal(err)
	}
	if err := d.Delete(context.Background(), spec.ResourceUID); err != nil {
		t.Fatalf("second delete: %v", err)
	}
	if _, err := os.Stat(obs.Unit); !os.IsNotExist(err) {
		t.Fatalf("unit not removed: %v", err)
	}
}

func TestDriverPortStabilityAndDistinctResources(t *testing.T) {
	dir := t.TempDir()
	mk := func() *Driver {
		d, err := New(Config{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), RuntimeBin: "crun", Runner: &fakeRunner{out: "active\n"}, Preparer: &fakePreparer{}})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := mk()
	base := cloudruntime.ServiceSpec{Image: "docker.io/library/postgres:17", Ports: []cloudruntime.Port{{Name: "p", ContainerPort: 5432}}}
	a := base
	a.ResourceUID = "11111111-1111-7111-8111-111111111111"
	b := base
	b.ResourceUID = "22222222-2222-7222-8222-222222222222"
	oa, _ := d.Ensure(context.Background(), a)
	ob, _ := d.Ensure(context.Background(), b)
	if oa.HostPorts["p"] == ob.HostPorts["p"] {
		t.Fatalf("port collision: %+v %+v", oa, ob)
	}
	oa2, _ := mk().Ensure(context.Background(), a)
	if oa2.HostPorts["p"] != oa.HostPorts["p"] {
		t.Fatalf("port not stable: %d vs %d", oa.HostPorts["p"], oa2.HostPorts["p"])
	}
}

func TestUnpackLayerExtractsAndRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	if err := UnpackTar(tarWithFile("etc/app.conf", "hello"), root); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "etc/app.conf"))
	if err != nil || string(raw) != "hello" {
		t.Fatalf("file=%q err=%v", raw, err)
	}
	if err := UnpackTar(tarWithFile("../escape", "bad"), root); err == nil {
		t.Fatal("traversal accepted")
	}
}

func TestDriverBackupRestoreDataDir(t *testing.T) {
	dir := t.TempDir()
	d, err := New(Config{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), RuntimeBin: "crun", Runner: &fakeRunner{out: "active\n"}, Preparer: &fakePreparer{}})
	if err != nil {
		t.Fatal(err)
	}
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{ResourceUID: uid, Name: "orders", Image: "docker.io/library/postgres:17", Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}}, Ports: []cloudruntime.Port{{Name: "p", ContainerPort: 5432}}}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	dataFile := filepath.Join(dir, "resources", uid, "data", "data", "orders.txt")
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
	raw, _ := os.ReadFile(dataFile)
	if string(raw) != "before" {
		t.Fatalf("restore=%q", raw)
	}
}

func TestDriverMountsFilesAndSecretFiles(t *testing.T) {
	dir := t.TempDir()
	d, err := New(Config{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), RuntimeBin: "crun", Runner: &fakeRunner{out: "active\n"}, Preparer: &fakePreparer{}})
	if err != nil {
		t.Fatal(err)
	}
	uid := "11111111-1111-7111-8111-111111111111"
	spec := cloudruntime.ServiceSpec{ResourceUID: uid, Name: "app", Image: "docker.io/library/nginx:1.29", User: "1000:2000", WorkingDir: "/app", Files: []cloudruntime.FileMount{
		{Path: "/etc/app/config.txt", Content: "mode=prod", Mode: 0o644},
		{Path: "/run/secrets/token", Content: "top-secret", Secret: true},
	}}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	cfgRaw, _ := os.ReadFile(filepath.Join(dir, "resources", uid, "bundle", "config.json"))
	cfg := string(cfgRaw)
	if !strings.Contains(cfg, `"/etc/app/config.txt"`) || !strings.Contains(cfg, `"/run/secrets/token"`) || !strings.Contains(cfg, `"cwd": "/app"`) || !strings.Contains(cfg, `"uid": 1000`) || !strings.Contains(cfg, `"gid": 2000`) {
		t.Fatalf("config incomplete: %s", cfg)
	}
	secretPath := filepath.Join(dir, "resources", uid, "files", "1")
	st, err := os.Stat(secretPath)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("secret file err=%v mode=%v", err, st)
	}
	normalPath := filepath.Join(dir, "resources", uid, "files", "0")
	st, _ = os.Stat(normalPath)
	if st.Mode().Perm() != 0o644 {
		t.Fatalf("normal file mode=%o", st.Mode().Perm())
	}
}

func TestDriverHostNetworkCapabilitiesConfig(t *testing.T) {
	dir := t.TempDir()
	d, err := New(Config{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), RuntimeBin: "crun", Runner: &fakeRunner{out: "active\n"}, Preparer: &fakePreparer{}})
	if err != nil {
		t.Fatal(err)
	}
	spec := cloudruntime.ServiceSpec{
		ResourceUID: "control-plane-db-test", Name: "db", Image: "docker.io/library/postgres:17",
		HostNetwork: true, Capabilities: []string{"CAP_CHOWN", "CAP_SETUID", "CAP_SETGID"},
		Ports: []cloudruntime.Port{{Name: "db", ContainerPort: 5432, HostPort: 25433}},
	}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "resources", spec.ResourceUID, "bundle", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Linux struct {
			Namespaces []struct{ Type string } `json:"namespaces"`
			Resources  struct {
				Capabilities map[string][]string `json:"capabilities,omitempty"`
			} `json:"resources"`
		} `json:"linux"`
		Process struct {
			Capabilities map[string][]string `json:"capabilities"`
		} `json:"process"`
	}
	// The OCI runtime config places capabilities under process.
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(cfg.Process.Capabilities["effective"], ",")
	if !strings.Contains(joined, "CAP_CHOWN") || !strings.Contains(joined, "CAP_SETUID") {
		t.Fatalf("capabilities missing: %s", raw)
	}
	for _, ns := range cfg.Linux.Namespaces {
		if ns.Type == "network" {
			t.Fatalf("host network spec must not create network namespace: %s", raw)
		}
	}
}

func TestDriverDefaultsContainerProcessAndFilesToOwner(t *testing.T) {
	cur, err := account.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	runner := &fakeRunner{out: "active\n"}
	prep := &fakePreparer{}
	d, err := New(Config{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), RuntimeBin: "crun", OwnerUser: cur.User, OwnerGroup: cur.Group, Runner: runner, Preparer: prep})
	if err != nil {
		t.Fatal(err)
	}
	spec := cloudruntime.ServiceSpec{
		ResourceUID: "owner-test", Name: "app", Image: "docker.io/library/nginx:1.29",
		Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		Files:   []cloudruntime.FileMount{{Path: "/etc/app.conf", Content: "ok", Mode: 0o600, Secret: true}},
	}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	resDir := filepath.Join(dir, "resources", spec.ResourceUID)
	raw, err := os.ReadFile(filepath.Join(resDir, "bundle", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Process struct {
			User struct {
				UID int `json:"uid"`
				GID int `json:"gid"`
			} `json:"user"`
		} `json:"process"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Process.User.UID != cur.UID || cfg.Process.User.GID != cur.GID {
		t.Fatalf("process user=%+v want %d:%d", cfg.Process.User, cur.UID, cur.GID)
	}
	for _, path := range []string{
		resDir,
		filepath.Join(resDir, "data", "data"),
		filepath.Join(resDir, "files"),
		filepath.Join(resDir, "files", "0"),
	} {
		if !account.Owns(path, cur) {
			t.Fatalf("%s is not owned by %s (%d:%d)", path, cur.User, cur.UID, cur.GID)
		}
	}
}
