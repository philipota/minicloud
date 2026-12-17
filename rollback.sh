#!/usr/bin/env bash
# Rollback vers la release précédente (ou --to <release-id>).
set -euo pipefail
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec "${PYTHON:-python3}" "$REPO_DIR/scripts/lifecycle.py" --repo "$REPO_DIR" rollback "$@"
