#!/usr/bin/env bash
# Installateur auto-mis à jour depuis GitHub Releases.
# Usage : ./install-release.sh [--github-repo owner/repo] [--version vX.Y.Z]
#         [--rollback] [--no-self-update] [--dry-run] [--skip-host]
set -euo pipefail
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec "${PYTHON:-python3}" "$REPO_DIR/scripts/installer.py" --here "$REPO_DIR" "$@"
