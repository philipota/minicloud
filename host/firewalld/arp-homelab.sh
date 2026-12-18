#!/usr/bin/env bash
# Ouvre uniquement les ports nécessaires sur firewalld (hôte Fedora).
# DNS et Cockpit sont restreints au LAN/VPN via rich rules.
set -euo pipefail

DRY_RUN=false
if [[ "${1:-}" == "--dry-run" ]]; then DRY_RUN=true; fi

CADDY_HTTP_PORT="${CADDY_HTTP_PORT:-8000}"
CADDY_HTTPS_PORT="${CADDY_HTTPS_PORT:-4430}"
VPN_PORT="${VPN_PORT:-51820}"
LAN_CIDR="${LAN_CIDR:-192.168.1.0/24}"

run() {
  if $DRY_RUN; then
    echo "[dry-run] firewall-cmd $*"
  else
    sudo firewall-cmd "$@"
  fi
}

# Accès public HTTP/HTTPS et VPN
run --permanent --add-service=http
run --permanent --add-service=https
run --permanent --add-port="${CADDY_HTTP_PORT}/tcp"
run --permanent --add-port="${CADDY_HTTPS_PORT}/tcp"
run --permanent --add-port="${VPN_PORT}/udp"

# DNS et Cockpit : LAN/VPN uniquement (pas d'exposition publique)
run --permanent --remove-service=dns 2>/dev/null || true
run --permanent --remove-service=cockpit 2>/dev/null || true
run --permanent --add-rich-rule="rule family=ipv4 source address=${LAN_CIDR} service name=dns accept"
run --permanent --add-rich-rule="rule family=ipv4 source address=${LAN_CIDR} service name=cockpit accept"
run --reload

echo "firewalld: http, https, ${CADDY_HTTP_PORT}/tcp, ${CADDY_HTTPS_PORT}/tcp, ${VPN_PORT}/udp ; dns+cockpit restreints à ${LAN_CIDR}"
