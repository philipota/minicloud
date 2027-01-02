#!/usr/bin/env bash
# Purge les artefacts de build locaux. Sans --keep-release, dist/ est vidé ;
# avec --keep-release VERSION, seule l'archive de cette version est conservée.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

keep_release=""
if [ "${1:-}" = "--keep-release" ]; then
  keep_release="${2:?version requise après --keep-release}"
fi

# Répertoires générés par les builds (ignorés par git).
rm -rf portal/.svelte-kit site dist/bin
rm -f /tmp/minicloud-portal-ci.log

if [ -n "$keep_release" ]; then
  mkdir -p dist
  find dist -maxdepth 1 -type f -name 'minicloud-*.tar.gz' ! -name "minicloud-${keep_release}-*.tar.gz" -delete
  find dist -maxdepth 1 -type f ! -name "minicloud-${keep_release}-*.tar.gz" ! -name 'minicloud-SHA256SUMS' -delete
  if [ -f dist/minicloud-SHA256SUMS ]; then
    tmp="$(mktemp)"
    while read -r sum name; do
      [ -n "${name:-}" ] || continue
      if [ -f "dist/${name}" ]; then printf '%s  %s\n' "$sum" "$name" >>"$tmp"; fi
    done < dist/minicloud-SHA256SUMS
    mv "$tmp" dist/minicloud-SHA256SUMS
  fi
else
  rm -rf dist
fi

# Purge uniquement les images Podman pendantes (aucun tag) ; les images
# nommées, actives, référencées ou toolchains OCI épinglées ne sont jamais
# supprimées par la purge de build.
if command -v podman >/dev/null 2>&1; then
  podman image prune -f --filter dangling=true >/dev/null 2>&1 || true
fi
