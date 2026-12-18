#!/usr/bin/env bash
# Notification d'échec d'unité systemd via Gotify (optionnel, sans secret en clair).
set -euo pipefail
UNIT="${1:-unknown}"
ENV_FILE="/etc/arp-homelab/notify.env"
if [[ -f "$ENV_FILE" ]]; then
  set -a; # shellcheck disable=SC1090
  . "$ENV_FILE"; set +a
fi
URL="${GOTIFY_URL:-}"
TOKEN_FILE="${GOTIFY_TOKEN_FILE:-}"
if [[ -z "$URL" || -z "$TOKEN_FILE" || ! -f "$TOKEN_FILE" ]]; then exit 0; fi
TOKEN="$(cat "$TOKEN_FILE")"
curl -fsS -X POST "$URL/message"   -H "X-Gotify-Key: $TOKEN"   -F "title=arp-homelab: $UNIT en échec"   -F "message=Unité $UNIT en échec sur $(hostname)" >/dev/null || true
