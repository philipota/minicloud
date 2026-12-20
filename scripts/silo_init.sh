#!/usr/bin/env bash
# Initialise Silo : attend le healthcheck puis crée la politique IAM `admins`
# (équivalente à consoleAdmin) utilisée par le claim OIDC groups d'Authelia.
set -euo pipefail
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="${1:-$REPO_DIR/.env}"
if [[ ! -f "$ENV_FILE" ]]; then ENV_FILE="$REPO_DIR/.env.example"; fi
set -a; # shellcheck disable=SC1090
. "$ENV_FILE"; set +a
expand_tilde() { case "$1" in "~") printf '%s\n' "$HOME" ;; "~"/*) printf '%s\n' "$HOME/${1#~/}" ;; *) printf '%s\n' "$1" ;; esac; }
CONFIG_DIR="$(expand_tilde "${HOMELAB_CONFIG_DIR:-$HOME/.config/arp-homelab}")"
CONTAINER="${SILO_CONTAINER:-silo}"
POLICY_FILE="$CONFIG_DIR/silo/admins-policy.json"

if ! command -v podman >/dev/null 2>&1; then
  echo "Silo: podman absent, initialisation ignorée" >&2
  exit 1
fi
if ! podman container exists "$CONTAINER" >/dev/null 2>&1; then
  echo "Silo: conteneur $CONTAINER introuvable, initialisation impossible" >&2
  exit 1
fi
if [[ ! -f "$POLICY_FILE" ]]; then
  echo "Silo: politique manquante: $POLICY_FILE" >&2
  exit 1
fi

ready=false
for _ in $(seq 1 60); do
  if podman exec "$CONTAINER" /usr/bin/silo --certs-dir /certs healthcheck ready >/dev/null 2>&1; then
    ready=true
    break
  fi
  sleep 1
done
if [[ "$ready" != "true" ]]; then
  echo "Silo: conteneur $CONTAINER non prêt (healthcheck)" >&2
  exit 1
fi

if podman exec "$CONTAINER" sh -ec '
  port="${MINIO_ADDRESS##*:}"
  host="${SILO_INTERNAL_HOST:-silo.home.lab}"
  MC_HOST_silo="https://${MINIO_ROOT_USER}:$(cat /run/secrets/silo_root_password)@${host}:${port}"
  export MC_HOST_silo
  mcli --resolve "${host}:${port}=127.0.0.1" admin policy info silo admins >/dev/null 2>&1
'; then
  echo "Silo: politique admins déjà présente"
  exit 0
fi

podman cp "$POLICY_FILE" "$CONTAINER:/tmp/arp-homelab-admins-policy.json"
trap 'podman exec "$CONTAINER" rm -f /tmp/arp-homelab-admins-policy.json >/dev/null 2>&1 || true' EXIT
podman exec "$CONTAINER" sh -ec '
  port="${MINIO_ADDRESS##*:}"
  host="${SILO_INTERNAL_HOST:-silo.home.lab}"
  MC_HOST_silo="https://${MINIO_ROOT_USER}:$(cat /run/secrets/silo_root_password)@${host}:${port}"
  export MC_HOST_silo
  mcli --resolve "${host}:${port}=127.0.0.1" admin policy create silo admins /tmp/arp-homelab-admins-policy.json >/dev/null
'
echo "Silo: politique admins créée"
