package server

import (
	"context"
	"sync"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

// RestartFunc restarts a resource's container/unit. It is the seam the rotation
// scheduler uses so tests can count restarts without a real runtime.
type RestartFunc func(ctx context.Context, resourceUID string) error

// RotationScheduler coordinates container restarts for secret rotations. It
// records the last projected version per binding and issues at most one restart
// per rotation, only after the rotated version is confirmed projected, so an
// unconfirmed or failed projection never restarts and a restart never loops.
//
// A binding is identified by its resource UID and name; bookkeeping is
// in-memory and scoped to a single control-plane process.
type RotationScheduler struct {
	mu      sync.Mutex
	restart RestartFunc
	// projected records the last version the secret-sync sidecar confirmed for
	// each binding, keyed by "uid\x00name".
	projected map[string]string
	// restarted records the target version for which a restart was already
	// issued, keyed by "uid\x00name". A repeat confirmation of the same version
	// is a no-op; a new target version resets it so the next rotation restarts
	// exactly once.
	restarted map[string]string
}

// NewRotationScheduler builds a scheduler. restart may be nil for unit tests
// that only assert the restart decision; a nil restart records the intent and
// never fails.
func NewRotationScheduler(restart RestartFunc) *RotationScheduler {
	return &RotationScheduler{
		restart:   restart,
		projected: map[string]string{},
		restarted: map[string]string{},
	}
}

// ConfirmEnvRotation records an env-only secret rotation and issues the single
// container restart immediately: an env-only secret has no projected file to
// wait for, so its "projection confirmation" is the Podman secret rotation
// itself. The version (the rotated central-secret version) dedupes the restart
// so a retried confirmation never restarts twice for the same rotation.
//
// This restart-before-confirmation ordering is also what makes
// container-restart *file* bindings correct: the restart re-runs the blocking
// `secret-sync --once` ExecStartPre, which re-syncs the projected files before
// the application starts again. Do not remove that `--once` re-sync (or the
// ExecStartPre ordering) without first changing this coordination, or a
// container-restart file rotation would silently stop converging.
func (s *RotationScheduler) ConfirmEnvRotation(ctx context.Context, resourceUID, name, version string) error {
	binding := cloudruntime.PinBinding(cloudruntime.SecretBinding{
		Name: name, ReloadMode: cloudruntime.ReloadContainerRestart,
	}, version)
	return s.ConfirmProjection(ctx, resourceUID, binding, version)
}

// ConfirmProjection records that the secret-sync sidecar projected version for
// a binding. For a container-restart binding whose pinned target version is now
// confirmed, it issues exactly one restart; later confirmations of the same
// version are a no-op and the previous version stays projected (rollback-safe).
// When a required restart fails, it is left pending so a later confirmation can
// retry it, and the error is returned to the caller.
func (s *RotationScheduler) ConfirmProjection(ctx context.Context, resourceUID string, binding cloudruntime.SecretBinding, version string) error {
	s.mu.Lock()
	key := resourceUID + "\x00" + binding.Name
	s.projected[key] = version
	restart := false
	if binding.ReloadMode == cloudruntime.ReloadContainerRestart {
		target := cloudruntime.TargetVersion(binding, version)
		if target != "" && version == target && s.restarted[key] != target {
			s.restarted[key] = target
			restart = true
		}
	}
	fn := s.restart
	s.mu.Unlock()

	if !restart {
		return nil
	}
	if fn == nil {
		return nil
	}
	if err := fn(ctx, resourceUID); err != nil {
		// Rollback the restart marker: the previous projection stays in place
		// and the rotation can be retried on a later confirmation.
		s.mu.Lock()
		if s.restarted[key] == version {
			delete(s.restarted, key)
		}
		s.mu.Unlock()
		return err
	}
	return nil
}

// LastProjected returns the last version confirmed projected for a binding, and
// whether any projection has been recorded. It is used by tests and metrics.
func (s *RotationScheduler) LastProjected(resourceUID, name string) (version string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.projected[resourceUID+"\x00"+name]
	return v, ok
}
