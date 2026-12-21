#!/usr/bin/env bash
# CI locale identique à GitHub Actions (à lancer avant chaque push).
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "== syntaxe shell =="
bash -n install.sh install-release.sh scripts/scan-secrets.sh scripts/ci_local.sh \
  host/firewalld/arp-homelab.sh host/quadletman/install.sh

if command -v shellcheck >/dev/null 2>&1; then
  echo "== shellcheck (erreurs uniquement) =="
  shellcheck --severity=error install.sh install-release.sh scripts/scan-secrets.sh scripts/ci_local.sh \
    host/firewalld/arp-homelab.sh host/quadletman/install.sh
else
  echo "== shellcheck absent : ignoré localement =="
fi

echo "== compile Python =="
python3 -m compileall -q scripts tests

echo "== scan anti-secrets =="
./scripts/scan-secrets.sh .

echo "== frontend SvelteKit =="
if command -v npm >/dev/null 2>&1; then
  (cd portal/web && npm ci --no-audit --no-fund >/dev/null && npm run check && npm test && npm run build)
else
  echo "ERREUR: npm absent (Node 22 requis pour le frontend SvelteKit)" >&2
  exit 1
fi

echo "== tests portail Go =="
if command -v go >/dev/null 2>&1; then
  (cd portal && go test ./...)
else
  echo "go absent : tests portail ignorés localement"
fi

echo "== tests cloud OpenTofu provider =="
if command -v go >/dev/null 2>&1 && [ -f cloud/provider-opentofu/go.mod ]; then
  (cd cloud/provider-opentofu && go test ./...)
else
  echo "go/provider absent : tests provider ignorés localement"
fi

echo "== build portail cloud =="
if command -v npm >/dev/null 2>&1 && [ -f cloud/portal/package.json ]; then
  (cd cloud/portal && npm ci --no-audit --no-fund >/dev/null && npm run check && npm run build >/dev/null)
else
  echo "npm/cloud portal absent : build portail cloud ignoré localement"
fi

echo "== tests cloud Go =="
if command -v go >/dev/null 2>&1 && [ -f cloud/go.mod ]; then
  (cd cloud && go test ./...)
else
  echo "go/cloud absent : tests cloud ignorés localement"
fi

echo "== tests unitaires + intégration =="
python3 -m unittest discover -s tests

echo "== validation =="
python3 scripts/validate.py

echo "== packaging release (dossier temporaire) =="
TMP_DIST="$(mktemp -d)"
trap 'rm -rf "$TMP_DIST"' EXIT
python3 scripts/package_release.py --output-dir "$TMP_DIST" >/dev/null

echo "== dry-run installation =="
./install.sh --dry-run --skip-host --skip-systemd >/dev/null

echo "CI locale: OK"
