#!/usr/bin/env bash
# Run prek hooks without any host prek/git toolchain: extract the prek binary
# from its pinned OCI image and execute it inside the pinned Go (Debian+git) image.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/oci-toolchains.env
source "$ROOT/scripts/oci-toolchains.env"
ENGINE="${CONTAINER_ENGINE:-podman}"
CACHE_ROOT="${GO_CACHE_ROOT:-$HOME/.cache/minicloud}"
PREK_DIR="$CACHE_ROOT/prek-tool"
mkdir -p "$PREK_DIR" "$CACHE_ROOT/go-mod" "$CACHE_ROOT/go-build" "$CACHE_ROOT/prek-home"
if [ ! -x "$PREK_DIR/prek" ]; then
  cid="$("$ENGINE" create "$PREK_IMAGE")"
  "$ENGINE" cp "$cid:/prek" "$PREK_DIR/prek" >/dev/null
  "$ENGINE" rm "$cid" >/dev/null
  chmod 755 "$PREK_DIR/prek"
fi
if [ "$ENGINE" = "podman" ]; then
  USER_FLAGS=(--userns=keep-id --user "$(id -u):$(id -g)")
  LABEL_RW=":Z" LABEL_RO=":ro,Z"
else
  USER_FLAGS=(--user "$(id -u):$(id -g)")
  LABEL_RW="" LABEL_RO=":ro"
fi
cd "$ROOT"
MOUNTS=(-v "$ROOT:$ROOT$LABEL_RW")
COMMON_DIR="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
if [ -n "$COMMON_DIR" ] && [ -d "$COMMON_DIR" ]; then
  case "$COMMON_DIR" in
    "$ROOT"/*) ;;
    *) MOUNTS+=(-v "$COMMON_DIR:$COMMON_DIR$LABEL_RO") ;;
  esac
fi
exec "$ENGINE" run --rm "${USER_FLAGS[@]}" --network host \
  "${MOUNTS[@]}" \
  -v "$PREK_DIR:/opt/prek$LABEL_RO" \
  -v "$CACHE_ROOT/prek-home:/prek-home$LABEL_RW" \
  -v "$CACHE_ROOT/go-mod:/gomodcache$LABEL_RW" \
  -v "$CACHE_ROOT/go-build:/gocache$LABEL_RW" \
  -w "$ROOT" -e HOME=/prek-home -e GOMODCACHE=/gomodcache -e GOCACHE=/gocache \
  "$GO_IMAGE" /opt/prek/prek "$@"
