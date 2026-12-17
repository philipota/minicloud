# Cockpit

Cockpit est une application hôte Fedora (non conteneurisée).

- Accès restreint à la zone LAN/VPN (`LAN_CIDR`), port 9090 via firewalld.
- Ne pas exposer Cockpit directement sur Internet ; l'accès distant passe par
  Caddy + Authelia ou par le VPN WireGuard.
- Aucune configuration de Cockpit n'est copiée depuis l'ancienne stack.
