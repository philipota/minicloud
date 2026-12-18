#!/usr/bin/env bash
# Initialisation réelle de step-ca (racine, intermédiaire, provisioner ACME).
# Idempotent : ne fait rien si la CA existe déjà dans le volume de données.
set -euo pipefail
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="${1:-$REPO_DIR/.env}"
if [[ ! -f "$ENV_FILE" ]]; then ENV_FILE="$REPO_DIR/.env.example"; fi
set -a; # shellcheck disable=SC1090
. "$ENV_FILE"; set +a

expand_tilde() { case "$1" in "~") printf '%s\n' "$HOME" ;; "~"/*) printf '%s\n' "$HOME/${1#~/}" ;; *) printf '%s\n' "$1" ;; esac; }
DATA_DIR="$(expand_tilde "${HOMELAB_DATA_DIR:-$HOME/.local/share/arp-homelab}")"
CONFIG_DIR="$(expand_tilde "${HOMELAB_CONFIG_DIR:-$HOME/.config/arp-homelab}")"
SECRETS_DIR="$(expand_tilde "${HOMELAB_SECRETS_DIR:-$HOME/.config/arp-homelab/secrets}")"
if [[ -f "$DATA_DIR/step-ca/config/ca.json" ]]; then
  exit 0
fi
mkdir -p "$DATA_DIR/step-ca" "$CONFIG_DIR/ca"
podman run --rm   -v "$DATA_DIR/step-ca:/home/step:Z"   -v "$SECRETS_DIR:/secrets:ro,Z"   -e STEPPATH=/home/step   "${IMAGE_STEP_CLI:-docker.io/smallstep/step-cli:0.31.0}"   step ca init --deployment-type standalone --name arp-homelab     --dns "step-ca.${INTERNAL_DOMAIN:-home.lab}"     --address "0.0.0.0:${STEP_CA_PORT:-9000}"     --provisioner admin     --password-file /secrets/step_ca_password     --provisioner-password-file /secrets/step_ca_provisioner_password
podman run --rm   -v "$DATA_DIR/step-ca:/home/step:Z"   -v "$SECRETS_DIR:/secrets:ro,Z"   -e STEPPATH=/home/step   "${IMAGE_STEP_CLI:-docker.io/smallstep/step-cli:0.31.0}"   step ca provisioner add acme --type ACME     --ca-config /home/step/config/ca.json     --password-file /secrets/step_ca_password
podman run --rm --entrypoint sh   -v "$DATA_DIR/step-ca:/home/step:Z"   "${IMAGE_STEP_CLI:-docker.io/smallstep/step-cli:0.31.0}"   -c 'cat /home/step/certs/root_ca.crt' > "$CONFIG_DIR/ca/step-ca-root.crt"
chmod 0644 "$CONFIG_DIR/ca/step-ca-root.crt"
