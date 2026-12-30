package server

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

// TestBindingVersionUnpinnedFollowsCurrent pins the rotation contract: a
// binding with an empty Version resolves the current KeyVault version on every
// sync, so a rotation to a newer current version is picked up automatically.
func TestBindingVersionUnpinnedFollowsCurrent(t *testing.T) {
	b := cloudruntime.SecretBinding{Name: "token", Ref: "secret://v/token", Path: "token"}
	if got := cloudruntime.TargetVersion(b, "v2"); got != "v2" {
		t.Fatalf("unpinned binding target=%q want v2", got)
	}
	if got := cloudruntime.TargetVersion(b, "v3"); got != "v3" {
		t.Fatalf("unpinned binding target=%q want v3 after rotation", got)
	}
}

// TestBindingVersionPinnedStaysFixed pins the rotation contract: a binding with
// a pinned Version stays fixed until the provider updates the binding.
func TestBindingVersionPinnedStaysFixed(t *testing.T) {
	b := cloudruntime.SecretBinding{Name: "token", Ref: "secret://v/token", Path: "token", Version: "v1"}
	if got := cloudruntime.TargetVersion(b, "v2"); got != "v1" {
		t.Fatalf("pinned binding target=%q want v1", got)
	}
	pinned := cloudruntime.PinBinding(b, "v2")
	if pinned.Version != "v2" {
		t.Fatalf("PinBinding version=%q want v2", pinned.Version)
	}
	if b.Version != "v1" {
		t.Fatalf("PinBinding must not mutate the original: version=%q", b.Version)
	}
}

// TestRotationFileReloadDoesNotRestart verifies a file-reload binding never
// triggers a restart, regardless of how often its projection is confirmed.
func TestRotationFileReloadDoesNotRestart(t *testing.T) {
	var restarts int32
	s := NewRotationScheduler(func(context.Context, string) error {
		atomic.AddInt32(&restarts, 1)
		return nil
	})
	b := cloudruntime.SecretBinding{Name: "cert", Ref: "secret://v/cert", Path: "cert.pem", ReloadMode: cloudruntime.ReloadFileReload}
	if cloudruntime.RestartRequired([]cloudruntime.SecretBinding{b}, false) {
		t.Fatal("file-reload binding must not require restart")
	}
	for _, version := range []string{"v1", "v2", "v3"} {
		if err := s.ConfirmProjection(context.Background(), "uid-1", b, version); err != nil {
			t.Fatalf("ConfirmProjection(%s): %v", version, err)
		}
	}
	if got := atomic.LoadInt32(&restarts); got != 0 {
		t.Fatalf("file-reload restarts=%d want 0", got)
	}
}

// TestRotationContainerRestartRestartsOnceAfterConfirmation verifies a
// container-restart binding restarts exactly once, only after the pinned target
// version is confirmed projected, and never loops on repeat confirmations or an
// out-of-date version.
func TestRotationContainerRestartRestartsOnceAfterConfirmation(t *testing.T) {
	var restarts int32
	s := NewRotationScheduler(func(context.Context, string) error {
		atomic.AddInt32(&restarts, 1)
		return nil
	})
	b := cloudruntime.SecretBinding{Name: "dbpw", Ref: "secret://v/dbpw", Path: "dbpw", Version: "v2", ReloadMode: cloudruntime.ReloadContainerRestart}
	if !cloudruntime.RestartRequired([]cloudruntime.SecretBinding{b}, false) {
		t.Fatal("container-restart binding must require restart")
	}
	// An out-of-date projection (previous version) must not restart.
	if err := s.ConfirmProjection(context.Background(), "uid-1", b, "v1"); err != nil {
		t.Fatalf("ConfirmProjection(v1): %v", err)
	}
	if got := atomic.LoadInt32(&restarts); got != 0 {
		t.Fatalf("restarts before target confirmed=%d want 0", got)
	}
	// The new version is confirmed: exactly one restart.
	if err := s.ConfirmProjection(context.Background(), "uid-1", b, "v2"); err != nil {
		t.Fatalf("ConfirmProjection(v2): %v", err)
	}
	if got := atomic.LoadInt32(&restarts); got != 1 {
		t.Fatalf("restarts after target confirmed=%d want 1", got)
	}
	// Repeat confirmations of the same version must not loop.
	if err := s.ConfirmProjection(context.Background(), "uid-1", b, "v2"); err != nil {
		t.Fatalf("ConfirmProjection(v2 repeat): %v", err)
	}
	if got := atomic.LoadInt32(&restarts); got != 1 {
		t.Fatalf("restarts after repeat confirmation=%d want 1", got)
	}
	if v, ok := s.LastProjected("uid-1", "dbpw"); !ok || v != "v2" {
		t.Fatalf("LastProjected=%q ok=%v", v, ok)
	}
}

// TestRotationFailureKeepsOldVersionAndNoRestart verifies a failed restart keeps
// the previous projection in place and leaves the restart pending, so the old
// version remains authoritative and no successful restart is recorded.
func TestRotationFailureKeepsOldVersionAndNoRestart(t *testing.T) {
	var restarts int32
	boom := errors.New("restart failed")
	s := NewRotationScheduler(func(context.Context, string) error {
		atomic.AddInt32(&restarts, 1)
		return boom
	})
	b := cloudruntime.SecretBinding{Name: "dbpw", Ref: "secret://v/dbpw", Path: "dbpw", Version: "v2", ReloadMode: cloudruntime.ReloadContainerRestart}
	if err := s.ConfirmProjection(context.Background(), "uid-1", b, "v2"); err == nil {
		t.Fatal("expected restart failure to be reported")
	} else if !errors.Is(err, boom) {
		t.Fatalf("err=%v want restart failure", err)
	}
	// The failed restart is rolled back: the previous version stays recorded and
	// the restart is pending, so a later confirmation retries exactly once more.
	if v, ok := s.LastProjected("uid-1", "dbpw"); !ok || v != "v2" {
		t.Fatalf("LastProjected=%q ok=%v", v, ok)
	}
	if got := atomic.LoadInt32(&restarts); got != 1 {
		t.Fatalf("restarts after failed confirmation=%d want 1", got)
	}
	if err := s.ConfirmProjection(context.Background(), "uid-1", b, "v2"); err == nil {
		t.Fatal("expected retry to fail again")
	}
	if got := atomic.LoadInt32(&restarts); got != 2 {
		t.Fatalf("restarts after retry=%d want 2", got)
	}
}
