#!/usr/bin/env bash
# Ouvre uniquement les ports nécessaires sur firewalld (hôte Fedora).
set -euo pipefail

DRY_RUN=false
if [[ "${1:-}" == "--dry-run" ]]; then DRY_RUN=true; fi

CADDY_HTTP_PORT="${CADDY_HTTP_PORT:-8000}"
CADDY_HTTPS_PORT="${CADDY_HTTPS_PORT:-4430}"
VPN_PORT="${VPN_PORT:-51820}"

run() {
  if $DRY_RUN; then
    echo "[dry-run] firewall-cmd $*"
  else
    sudo firewall-cmd "$@"
  fi
}

run --permanent --add-service=http
run --permanent --add-service=https
run --permanent --add-service=dns
run --permanent --add-service=cockpit
run --permanent --add-port="${CADDY_HTTP_PORT}/tcp"
run --permanent --add-port="${CADDY_HTTPS_PORT}/tcp"
run --permanent --add-port="${VPN_PORT}/udp"
run --reload

echo "firewalld: http, https, dns, cockpit, ${CADDY_HTTP_PORT}/tcp, ${CADDY_HTTPS_PORT}/tcp, ${VPN_PORT}/udp"
