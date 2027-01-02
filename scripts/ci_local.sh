#!/usr/bin/env bash
# CI locale MiniCloud (produit Go + portail SvelteKit + provider OpenTofu).
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# Build-only toolchains run from pinned OCI images; never depend on host
# Node/npm installations.
PORTAL_NODE_IMAGE="${PORTAL_NODE_IMAGE:-docker.io/library/node:22-bookworm@sha256:43ec2f95b8038531965a53e6f0ac513eaf732ca2e94684e3f68f8720884201a7}"

if [ ! -f go.mod ]; then
  echo "ERREUR: go.mod absent à la racine du dépôt MiniCloud" >&2
  exit 1
fi

echo "== syntaxe shell =="
bash -n scripts/scan-secrets.sh scripts/ci_local.sh

if command -v shellcheck >/dev/null 2>&1; then
  echo "== shellcheck (erreurs uniquement) =="
  shellcheck --severity=error scripts/scan-secrets.sh scripts/ci_local.sh
else
  echo "shellcheck absent : ignoré localement"
fi

echo "== scan anti-secrets =="
./scripts/scan-secrets.sh .

echo "== tests et vet Go (MiniCloud) =="
go test ./internal/integration -run 'Conformance|AdminSurface'
go test ./...
go vet ./...

echo "== tests et vet Go (provider OpenTofu) =="
(cd provider-opentofu && go test ./... && go vet ./...)

echo "== portail SvelteKit (image OCI Node épinglée) =="
if ! command -v podman >/dev/null 2>&1; then
  echo "ERREUR: podman requis pour exécuter le portail via l'image OCI Node" >&2
  exit 1
fi
podman run --rm --userns=keep-id --user "$(id -u):$(id -g)" --network host \
  -v "$ROOT:/work:Z" -w /work/portal -e HOME=/tmp -e npm_config_cache=/tmp/npm-cache -e CI=1 \
  "$PORTAL_NODE_IMAGE" sh -c 'npm ci --no-audit --no-fund >/dev/null && npm run check && npm run build && npm test' 

echo "== hooks prek (pre-commit) =="
if command -v prek >/dev/null 2>&1; then
  prek run --all-files --stage pre-commit
else
  echo "prek absent : hooks ignorés localement"
fi

echo "== exemple OpenTofu (format si tofu disponible) =="
if command -v tofu >/dev/null 2>&1; then
  for example_dir in examples/homelab/bootstrap examples/homelab/platform; do
    if [ -d "$example_dir" ]; then
      (cd "$example_dir" && tofu fmt -check -diff)
    fi
  done
else
  echo "tofu absent : format exemple ignoré localement"
fi

echo "CI locale: OK"
