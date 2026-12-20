#!/usr/bin/env bash
# Émet les certificats TLS directs (PostgreSQL, LLDAP, Artemis, Silo) via step-ca si absents.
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
CA_URL="https://step-ca.${INTERNAL_DOMAIN:-home.lab}:${STEP_CA_PORT:-9000}"
IMAGE="${IMAGE_STEP_CLI:-docker.io/smallstep/step-cli:0.31.0}"
if [[ "${HOMELAB_ENABLE_DATA_NETWORK:-false}" == "true" ]]; then NET="${HOMELAB_DATA_NETWORK:-homelab-data}"; else NET="${HOMELAB_NETWORK:-homelab-net}"; fi

issue_if_missing() {
  local svc="$1" name="$2"
  shift 2
  local crt="$CONFIG_DIR/certs/$svc/server.crt" key="$CONFIG_DIR/certs/$svc/server.key"
  local extra=(--san "$name") san
  for san in "$@"; do extra+=(--san "$san"); done
  if [[ -f "$crt" && -f "$key" ]]; then return 0; fi
  mkdir -p "$CONFIG_DIR/certs/$svc"
  podman run --rm --user 0 --network "$NET" \
    -v "$DATA_DIR/step-ca:/home/step:z" \
    -v "$CONFIG_DIR/ca:/ca:ro,z" \
    -v "$CONFIG_DIR/certs:/certs:z" \
    -v "$SECRETS_DIR:/secrets:ro,z" \
    -e STEPPATH=/home/step "$IMAGE" \
    step ca certificate "$name" "/certs/$svc/server.crt" "/certs/$svc/server.key" \
      "${extra[@]}" \
      --provisioner admin \
      --provisioner-password-file /secrets/step_ca_provisioner_password \
      --ca-url "$CA_URL" --root /ca/step-ca-root.crt
  chmod 0600 "$key"
}

# Attend que step-ca soit prêt (démarrage systemd)
ready=false
for _ in $(seq 1 30); do
  if podman run --rm --user 0 --network "$NET" \
    -v "$CONFIG_DIR/ca:/ca:ro,z" -e STEPPATH=/home/step "$IMAGE" \
    step ca health --ca-url "$CA_URL" --root /ca/step-ca-root.crt >/dev/null 2>&1; then
    ready=true
    break
  fi
  sleep 2
done
if [[ "$ready" != "true" ]]; then
  echo "ERREUR: step-ca injoignable sur $CA_URL (vérifier step-ca.service et homelab-net)" >&2
  exit 1
fi

issue_if_missing postgres "postgres.${INTERNAL_DOMAIN:-home.lab}"
issue_if_missing lldap "lldap.${INTERNAL_DOMAIN:-home.lab}"
issue_if_missing artemis "artemis.${INTERNAL_DOMAIN:-home.lab}"
issue_if_missing silo "silo.${INTERNAL_DOMAIN:-home.lab}" "s3.${INTERNAL_DOMAIN:-home.lab}"
mkdir -p "$CONFIG_DIR/certs/silo/CAs"
ln -sfn server.crt "$CONFIG_DIR/certs/silo/public.crt"
ln -sfn server.key "$CONFIG_DIR/certs/silo/private.key"
# Keystore PKCS12 pour Artemis (MQTTS 8883 + WSS 8884)
KEY_PASS_FILE="$SECRETS_DIR/artemis_key_password"
if [[ -f "$CONFIG_DIR/certs/artemis/server.crt" && -f "$KEY_PASS_FILE" && ! -f "$CONFIG_DIR/certs/artemis/server.p12" ]]; then
  openssl pkcs12 -export -name artemis \
    -in "$CONFIG_DIR/certs/artemis/server.crt" \
    -inkey "$CONFIG_DIR/certs/artemis/server.key" \
    -out "$CONFIG_DIR/certs/artemis/server.p12" \
    -passout "file:$KEY_PASS_FILE"
  chmod 0600 "$CONFIG_DIR/certs/artemis/server.p12"
fi
