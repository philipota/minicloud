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
	if got := ResolveName("", "local-systemd-podman"); got != "k3s" {
		t.Fatalf("env=%q", got)
	}
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "")
	if got := ResolveName("", "local-systemd-podman"); got != LocalSystemdPodman {
		t.Fatalf("persisted=%q", got)
	}
}

func TestValidateNameAcceptsOnlyLocalAndRejectsRemovedK3s(t *testing.T) {
	if got, err := ValidateName("local-systemd-podman"); err != nil || got != LocalSystemdPodman {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if _, err := ValidateName("k3s"); err == nil || !strings.Contains(err.Error(), "non supporté") {
		t.Fatalf("err=%v", err)
	}
	if _, err := ValidateName("kubernetes"); err == nil || !strings.Contains(err.Error(), "non supporté") {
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
	if _, err := Open(Options{StateDir: dir, Name: "k3s", Runner: nopRunner{}}); err == nil || !strings.Contains(err.Error(), "non supporté") {
		t.Fatalf("removed k3s backend accepted: %v", err)
	}
	var _ local.Runner = nopRunner{}
}
