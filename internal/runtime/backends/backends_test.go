package backends

import (
	"context"
	"strings"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/runtime/local"
)

type nopRunner struct{}

func (nopRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return nil, nil
}

func TestResolveNamePrecedence(t *testing.T) {
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "")
	if got := ResolveName("", ""); got != LocalSystemdPodman {
		t.Fatalf("got=%q", got)
	}
	if got := ResolveName("local-systemd-podman", "k3s"); got != LocalSystemdPodman {
		t.Fatalf("explicit=%q", got)
	}
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "k3s")
	if got := ResolveName("", "local-systemd-podman"); got != K3s {
		t.Fatalf("env=%q", got)
	}
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "")
	if got := ResolveName("", "local-systemd-podman"); got != "local-systemd-podman" {
		t.Fatalf("persisted=%q", got)
	}
}

func TestValidateNameAcceptsK3sAndRejectsUnknown(t *testing.T) {
	if got, err := ValidateName("k3s"); err != nil || got != K3s {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if _, err := ValidateName("kubernetes"); err == nil || !strings.Contains(err.Error(), "inconnu") {
		t.Fatalf("err=%v", err)
	}
	if got, err := ValidateName(""); err != nil || got != LocalSystemdPodman {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestResolveRejectsPlatformChange(t *testing.T) {
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "")
	_, err := Resolve("k3s", "local-systemd-podman")
	if err == nil || !strings.Contains(err.Error(), "changement") {
		t.Fatalf("err=%v", err)
	}
	got, err := Resolve("", "local-systemd-podman")
	if err != nil || got != LocalSystemdPodman {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestOpenDefaultReturnsBackupCapableRuntime(t *testing.T) {
	dir := t.TempDir()
	rt, err := Open(Options{StateDir: dir, RuntimeBin: "/usr/bin/podman", Runner: nopRunner{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rt.(cloudruntime.BackupManager); !ok {
		t.Fatal("default backend must expose BackupManager")
	}
	rtK3s, err := Open(Options{StateDir: dir, Name: "k3s", Runner: nopRunner{}})
	if err != nil {
		t.Fatalf("k3s open err=%v", err)
	}
	if rtK3s == nil {
		t.Fatal("k3s runtime nil")
	}
	var _ local.Runner = nopRunner{}
}
