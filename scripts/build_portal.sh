#!/usr/bin/env bash
# Construit l'image locale du portail Go (rootless Podman).
set -euo pipefail
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="${1:-$REPO_DIR/.env}"
DRY_RUN="${2:-false}"
if [[ ! -f "$ENV_FILE" ]]; then ENV_FILE="$REPO_DIR/.env.example"; fi
set -a; # shellcheck disable=SC1090
. "$ENV_FILE"; set +a
IMAGE="${IMAGE_PORTAL:-localhost/arp-portal:0.1.0}"
if [[ "$IMAGE" != localhost/* && "$IMAGE" != /* ]]; then
  echo "Image portail distante ($IMAGE) : build local ignoré"
  exit 0
fi
if [[ "$DRY_RUN" == "true" || "$DRY_RUN" == "--dry-run" ]]; then
  echo "[dry-run] podman build -t $IMAGE -f $REPO_DIR/portal/Containerfile $REPO_DIR/portal"
  exit 0
fi
if ! command -v podman >/dev/null 2>&1; then
  echo "ERREUR: podman absent pour construire le portail" >&2
  exit 1
fi
podman build -t "$IMAGE" -f "$REPO_DIR/portal/Containerfile" "$REPO_DIR/portal"
