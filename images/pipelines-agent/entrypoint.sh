#!/bin/sh
set -eu
export HOME="${HOME:-/data}"
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/data/run}"
export XDG_DATA_HOME="${XDG_DATA_HOME:-/data/.local/share}"
export XDG_CONFIG_HOME="${XDG_CONFIG_HOME:-/data/.config}"
export TMPDIR="${TMPDIR:-/data/tmp}"
mkdir -p "$XDG_RUNTIME_DIR" "$XDG_DATA_HOME" "$XDG_CONFIG_HOME" "$TMPDIR" /run/podman
chmod 700 "$XDG_RUNTIME_DIR"
rm -f /run/podman/podman.sock

# Nested rootless Podman: prefer the configured overlay/fuse-overlayfs storage
# and fall back to vfs when the host kernel does not support it.
STORAGE_FLAGS=""
if ! podman info >/dev/null 2>&1; then
  STORAGE_FLAGS="--storage-driver=vfs"
fi

podman $STORAGE_FLAGS --cgroup-manager=cgroupfs --events-backend=file \
  system service --timeout=0 unix:///run/podman/podman.sock >/data/podman-service.log 2>&1 &
podman_pid=$!
i=0
while [ ! -S /run/podman/podman.sock ]; do
  i=$((i + 1))
  if [ "$i" -gt 100 ]; then
    echo "podman service failed to start" >&2
    cat /data/podman-service.log >&2 || true
    exit 1
  fi
  sleep 0.1
done
cleanup() {
  kill "$podman_pid" 2>/dev/null || true
}
trap cleanup TERM INT EXIT
/usr/bin/dumb-init -- /bin/forgejo-runner "$@" &
runner_pid=$!
wait "$runner_pid"
