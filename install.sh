#!/usr/bin/env bash
# Point d'entrée unique d'installation et de mise à jour idempotente.
set -euo pipefail
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec "${PYTHON:-python3}" "$REPO_DIR/scripts/bootstrap.py" --repo "$REPO_DIR" "$@"
