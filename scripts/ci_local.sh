#!/usr/bin/env bash
# CI locale MiniCloud (produit Go + portail SvelteKit + provider OpenTofu).
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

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

echo "== portail SvelteKit =="
if command -v npm >/dev/null 2>&1; then
  (cd portal && npm ci --no-audit --no-fund >/dev/null && npm run check && npm run build && npm test)
else
  echo "ERREUR: npm absent (Node 22 requis pour le portail SvelteKit)" >&2
  exit 1
fi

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
