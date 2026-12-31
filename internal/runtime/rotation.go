package runtime

import "context"

// Reload modes for a projected secret binding. They mirror the reloadMode JSON
// field of SecretBinding and drive the container-restart policy on rotation.
const (
	// ReloadFileReload marks a file secret the application reloads itself (or
	// reads on every use): the secret-sync sidecar projects the new version and
	// no container restart is required.
	ReloadFileReload = "file-reload"
	// ReloadContainerRestart marks a secret that is only read at startup (or an
	// env-only secret): the sidecar projects the new version and the runtime
	// restarts the unit after the projection is confirmed.
	ReloadContainerRestart = "container-restart"
)

// RestartRequired reports whether rotating the given projected bindings or an
// env-only secret requires a container restart. file-reload bindings alone
// never restart; a container-restart binding or an env-only secret does.
func RestartRequired(bindings []SecretBinding, envOnly bool) bool {
	if envOnly {
		return true
	}
	for _, b := range bindings {
		if b.ReloadMode == ReloadContainerRestart {
			return true
		}
	}
	return false
}

// TargetVersion returns the version a binding should project. An unpinned
// binding (Version == "") follows the current KeyVault version on every sync; a
// pinned binding keeps its Version until a provider updates it explicitly.
func TargetVersion(b SecretBinding, current string) string {
	if b.Version == "" {
		return current
	}
	return b.Version
}

// PinBinding returns a copy of b pinned to version. Providers pin a binding
// after a coordinated rotation so the sidecar projects the exact new version
// before a container restart is issued.
func PinBinding(b SecretBinding, version string) SecretBinding {
	b.Version = version
	return b
}

// Restarter is an optional runtime capability to restart an existing resource's
// unit without applying a new specification. It is used after a
// container-restart secret rotation is confirmed projected.
type Restarter interface {
	Restart(ctx context.Context, resourceUID string) error
}
