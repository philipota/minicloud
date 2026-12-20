#!/usr/bin/env bash
# Sauvegarde standard : restic (chiffré) + pg_dumpall. Ne réinvente pas de
# format de sauvegarde ; échoue proprement si restic n'est pas configuré.
set -euo pipefail
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="${1:-$REPO_DIR/.env}"
if [[ ! -f "$ENV_FILE" ]]; then ENV_FILE="$REPO_DIR/.env.example"; fi
set -a; # shellcheck disable=SC1090
. "$ENV_FILE"; set +a
if [[ -f /etc/arp-homelab/backup.env ]]; then set -a; . /etc/arp-homelab/backup.env; set +a; fi
if ! command -v restic >/dev/null 2>&1; then
  echo "restic absent : sauvegarde ignorée (installer restic sur l'hôte)" >&2
  exit 2
fi
if [[ -z "${RESTIC_REPOSITORY:-}" || -z "${RESTIC_PASSWORD_FILE:-}" ]]; then
  echo "RESTIC_REPOSITORY / RESTIC_PASSWORD_FILE non configurés (/etc/arp-homelab/backup.env)" >&2
  exit 2
fi
expand_tilde() { case "$1" in "~") printf '%s\n' "$HOME" ;; "~"/*) printf '%s\n' "$HOME/${1#~/}" ;; *) printf '%s\n' "$1" ;; esac; }
DATA_DIR="$(expand_tilde "${HOMELAB_DATA_DIR:-$HOME/.local/share/arp-homelab}")"
CONFIG_DIR="$(expand_tilde "${HOMELAB_CONFIG_DIR:-$HOME/.config/arp-homelab}")"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
DUMP="$TMP_DIR/postgres.sql.gz"
if podman container exists postgres >/dev/null 2>&1; then
  podman exec postgres pg_dumpall -U postgres | gzip > "$DUMP"
  chmod 0600 "$DUMP"
fi
ARGS=(backup --tag arp-homelab)
# Si le dépôt restic est hébergé par Silo lui-même, exclure les données Silo
# pour éviter une sauvegarde récursive du dépôt dans le volume qu'il contient.
if [[ "${RESTIC_REPOSITORY:-}" == s3:* && "${RESTIC_REPOSITORY:-}" == *"s3.${INTERNAL_DOMAIN:-home.lab}"* ]]; then
  ARGS+=(--exclude "$DATA_DIR/silo")
fi
for p in "$DATA_DIR" "$CONFIG_DIR"; do
  [[ -e "$p" ]] && ARGS+=("$p")
done
[[ -s "$DUMP" ]] && ARGS+=("$DUMP")
restic "${ARGS[@]}"
restic forget --tag arp-homelab --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --prune
