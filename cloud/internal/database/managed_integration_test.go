package database

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/account"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

func TestManagedDatabaseContainersWithPodman(t *testing.T) {
	if os.Getenv("MINICLOUD_TEST_MANAGED_CONTAINERS") != "1" {
		t.Skip("MINICLOUD_TEST_MANAGED_CONTAINERS non défini")
	}
	if _, err := exec.LookPath("podman"); err != nil {
		t.Skip("podman absent")
	}
	for _, mode := range []string{"postgresql", "mariadb"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			parsed, err := Parse(mode)
			if err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := ln.Addr().(*net.TCPAddr).Port
			_ = ln.Close()
			creds := managedCredentials{App: "apppasswordtest", Root: "rootpasswordtest"}
			spec, err := BuildManagedSpec(t.TempDir(), parsed, port, creds)
			if err != nil {
				t.Fatal(err)
			}
			dataDir := filepath.Join(t.TempDir(), "data")
			if err := os.MkdirAll(dataDir, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = exec.Command("podman", "unshare", "rm", "-rf", dataDir).Run()
			})
			name := "minicloud-it-" + mode
			owner, err := account.Current()
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"run", "--rm", "-d", "--name", name, "--network", "host",
				"--userns=keep-id:uid=" + strconv.Itoa(owner.UID) + ",gid=" + strconv.Itoa(owner.GID),
				"--user", strconv.Itoa(owner.UID) + ":" + strconv.Itoa(owner.GID)}
			for _, cap := range spec.Capabilities {
				args = append(args, "--cap-add", strings.TrimPrefix(cap, "CAP_"))
			}
			for k, v := range spec.Env {
				args = append(args, "-e", k+"="+v)
			}
			for k, v := range spec.SecretEnv {
				args = append(args, "-e", k+"="+v)
			}
			for _, vol := range spec.Volumes {
				args = append(args, "-v", dataDir+":"+vol.ContainerPath+":Z")
			}
			if len(spec.Command) > 0 {
				args = append(args, "--entrypoint", spec.Command[0])
			}
			args = append(args, spec.Image)
			args = append(args, spec.Args...)
			_ = exec.Command("podman", "rm", "-f", name).Run()
			if out, err := exec.Command("podman", args...).CombinedOutput(); err != nil {
				t.Fatalf("podman run: %v: %s", err, out)
			}
			defer exec.Command("podman", "rm", "-f", name).Run()
			dsn := ManagedDSN(parsed.Info.Engine, port, creds.App)
			deadline := time.Now().Add(90 * time.Second)
			var lastErr error
			for time.Now().Before(deadline) {
				st, err := store.OpenConfig(store.Config{Driver: parsed.Info.Driver, DSN: dsn, MaxOpenConns: 2, MaxIdleConns: 1})
				if err == nil {
					lastErr = st.Ping(ctx)
					_ = st.Close()
					if lastErr == nil {
						entries, rerr := os.ReadDir(dataDir)
						if rerr != nil || len(entries) == 0 {
							lastErr = fmt.Errorf("volume managé vide: %w", rerr)
							continue
						}
						if !account.Owns(dataDir, owner) || !account.Owns(filepath.Join(dataDir, entries[0].Name()), owner) {
							lastErr = fmt.Errorf("fichiers générés non possédés par %d:%d", owner.UID, owner.GID)
							continue
						}
						return
					}
				} else {
					lastErr = err
				}
				time.Sleep(time.Second)
			}
			logs, _ := exec.Command("podman", "logs", name).CombinedOutput()
			t.Fatalf("managed %s not ready on %d: %v\n%s", mode, port, lastErr, fmt.Sprintf("%s", logs))
		})
	}
}
