#!/usr/bin/env bash
# Installation hôte de quadletman (idempotente, --dry-run supporté).
set -euo pipefail
DRY_RUN=false
if [[ "${1:-}" == "--dry-run" ]]; then DRY_RUN=true; fi
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

QUADLETMAN_VERSION="${QUADLETMAN_VERSION:-0.31.0}"
echo "quadletman ${QUADLETMAN_VERSION}: service hôte système"
if $DRY_RUN; then
  echo "[dry-run] installer le paquet/service quadletman ${QUADLETMAN_VERSION}"
  echo "[dry-run] installer quadletman.env.example vers /etc/quadletman/quadletman.env (placeholders)"
  echo "[dry-run] activer quadletman.service (écoute locale uniquement)"
  exit 0
fi

sudo install -d -m 0755 /etc/quadletman
if [ ! -f /etc/quadletman/quadletman.env ]; then
  sudo install -m 0640 "${REPO_DIR}/host/quadletman/quadletman.env.example" /etc/quadletman/quadletman.env
fi
if command -v systemctl >/dev/null 2>&1; then
  sudo systemctl daemon-reload
  sudo systemctl enable --now quadletman.service 2>/dev/null || true
fi
echo "quadletman: installation terminée"
