#!/usr/bin/env bash
# Scan anti-secrets MiniCloud : n'affiche jamais la valeur détectée, seulement fichier:ligne.
set -uo pipefail

if [ "$#" -eq 0 ]; then
  set -- .
fi

PATTERNS=(
  '-----BEGIN [A-Z ]*PRIVATE KEY-----'
  'ghp_[A-Za-z0-9]{20,}'
  'github_pat_[A-Za-z0-9_]{20,}'
  'sk-[A-Za-z0-9]{16,}'
  'AKIA[0-9A-Z]{16}'
  'xox[baprs]-[A-Za-z0-9-]{10,}'
  '(password|passwd|secret|api[_-]?key|token|client_secret)[[:space:]]*[:=][[:space:]]*["'"'"']?[A-Za-z0-9!@#$%^&*_.+-]{8,}'
)

EXCLUDES=(
  --exclude-dir=.git
  --exclude-dir=.superpowers
  --exclude-dir=.agents
  --exclude-dir=.opencode
  --exclude-dir=swaggerui
  --exclude-dir=__pycache__
  --exclude-dir=.venv
  --exclude-dir=node_modules
  --exclude-dir=.svelte-kit
  --exclude-dir=build
  --exclude-dir=graphify-out
  --exclude-dir=site
  --exclude-dir=target
  --exclude-dir=obj
  --exclude-dir=docs
  --exclude='*.pyc'
  --exclude='*.png'
  --exclude='*.jpg'
  --exclude='*.webp'
)

found=0
for target in "$@"; do
  for pat in "${PATTERNS[@]}"; do
    files=$(grep -RIlE "${EXCLUDES[@]}" "$pat" "$target" 2>/dev/null || true)
    while IFS= read -r f; do
      [ -z "$f" ] && continue
      case "$f" in
        *scripts/scan-secrets.sh) continue ;;
      esac
      echo "Secret potentiel détecté (motif: ${pat%%\{*}) dans:"
      grep -nE "$pat" "$f" 2>/dev/null | cut -d: -f1 | while IFS= read -r ln; do
        echo "  ${f}:${ln}"
      done
      found=1
    done <<< "$files"
  done
done

if [ "$found" -ne 0 ]; then
  echo "ÉCHEC: secret potentiel détecté (valeurs masquées)." >&2
  exit 1
fi
echo "Scan anti-secrets: OK"
