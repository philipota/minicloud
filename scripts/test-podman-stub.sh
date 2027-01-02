#!/usr/bin/env bash
# Creates a lightweight podman executable in the CI cache for Go tests that only
# probe LookPath and otherwise use fake runners. The real Podman remains the host
# container runtime.
set -euo pipefail
dir="${1:?cache dir required}"
mkdir -p "$dir"
printf '%s\n' '#!/bin/sh' 'echo "podman is provided by the host runtime; tests use fake runners" >&2' 'exit 1' >"$dir/podman"
chmod 755 "$dir/podman"
