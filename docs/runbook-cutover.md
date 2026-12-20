# Runbook — bascule depuis l'ancienne stack

## Prérequis

- `make ci` vert sur la machine (Fedora 45).
- Sauvegarde restic configurée et exécutée (`make backup`).
- Groupe LLDAP `admins` créé avec au moins un compte admin.
- Accès console/SSH de secours testé (ne pas casser le seul chemin d'accès).

## Étapes

1. **Préparation** : `./install.sh --dry-run` ; vérifier `make status`.
2. **DNS/TLS** : pointer `*.ar-philipot.fr` (ou les sous-domaines choisis) vers
   le N100 ; confirmer `https://auth.ar-philipot.fr`, `vpn.ar-philipot.fr`, etc.
3. **Certificats** : s'assurer que `step_ca_init.sh`/`cert_bootstrap.sh` ont
   généré la racine (`~/.config/arp-homelab/ca/step-ca-root.crt`) et les
   certificats PostgreSQL/LLDAP/Artemis/Silo (`make status`).
4. **Coupure de l'ancienne stack** : arrêter les conteneurs/scripts cron
   existants **après** validation de la nouvelle stack (les ports 53/80/443
   et le NAT box `80→8000`/`443→4430` restent compatibles avec Caddy).
5. **Bascule** : `git tag v<date> && git push` ; `./install.sh` ; vérifier
   `make status`, `make check-health`.
6. **Validation OIDC/Authelia** : login MFA sur chaque application, admin
   sur technitium/wg-easy et accès console ActiveMQ Artemis via groupe `admins`
   (forward_auth) ; tester les clients MQTT5 QoS2 sur 8883/8884 avec les
   comptes locaux `artemis.env`, puis avec un JWT Authelia (`aud=artemis`,
   rôle `admins` ou groupe LLDAP `mqtt`) placé dans le champ password MQTT.
   Pour Silo : vérifier `https://silo.ar-philipot.fr` (OIDC Authelia, compte
   du groupe `admins`), `https://s3.ar-philipot.fr` (SigV4 avec une clé dédiée)
   et `make silo-init` (politique IAM `admins` présente).
   Pour le portail : vérifier `https://portal.ar-philipot.fr` (OIDC Authelia),
   le tableau de bord, les logs et une action systemd autorisée via
   `portal-agent`, et l'absence d'actions/logs pour un compte `users`.
7. **Rollback** : `git checkout <tag> && ./install.sh` (config) ;
   `podman auto-update` gère le rollback d'images (healthchecks requis).

## Restauration de données

`make restore SNAP=latest TARGET=/` (restic) puis `./install.sh`.
