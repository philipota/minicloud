package backends

import (
	"context"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/runtime/local"
)

type nopRunner struct{}

func (nopRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return nil, nil
}

func TestOpenReturnsBackupCapableLocalRuntime(t *testing.T) {
	dir := t.TempDir()
	rt, err := Open(Options{StateDir: dir, RuntimeBin: "/usr/bin/podman", Runner: nopRunner{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rt.(cloudruntime.BackupManager); !ok {
		t.Fatal("default backend must expose BackupManager")
	}
	var _ local.Runner = nopRunner{}
}
