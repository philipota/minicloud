#!/usr/bin/env bash
# Restauration standard via restic (aucun format maison). Usage:
#   ./scripts/restore.sh [snapshot-id] [--target /]
set -euo pipefail
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="$REPO_DIR/.env"
[[ -f "$ENV_FILE" ]] || ENV_FILE="$REPO_DIR/.env.example"
set -a; # shellcheck disable=SC1090
. "$ENV_FILE"; set +a
[[ -f /etc/arp-homelab/backup.env ]] && { set -a; . /etc/arp-homelab/backup.env; set +a; }
if ! command -v restic >/dev/null 2>&1; then echo "restic absent" >&2; exit 2; fi
[[ -z "${RESTIC_REPOSITORY:-}" || -z "${RESTIC_PASSWORD_FILE:-}" ]] && { echo "restic non configuré" >&2; exit 2; }
SNAP="${1:-latest}"
TARGET="${2:-/}"
if [[ "$1" == "--target" ]]; then SNAP="latest"; TARGET="${2:-/}"; fi
restic restore "$SNAP" --target "$TARGET"
echo "Restauration terminée vers $TARGET. Relancer : $REPO_DIR/install.sh"
