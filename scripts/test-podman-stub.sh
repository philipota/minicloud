#!/usr/bin/env bash
# Creates a lightweight podman executable in the CI cache for Go tests that only
# probe LookPath and otherwise use fake runners. The real Podman remains the host
# container runtime. Image GC sees an empty local image store in the sandbox.
set -euo pipefail
dir="${1:?cache dir required}"
mkdir -p "$dir"
cat >"$dir/podman" <<'STUB'
#!/bin/sh
case "$*" in
  "images --format json") printf '[]\n' ;;
  "ps -aq --all") ;;
  inspect\ --format\ \{\{.Image\}\}*) ;;
  *) echo "podman is provided by the host runtime; tests use fake runners" >&2; exit 1 ;;
esac
STUB
chmod 755 "$dir/podman"
