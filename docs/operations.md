# Exploitation

## Installation / mise à jour en une commande

```bash
cd /home/app/github/arp-homelab
cp .env.example .env   # optionnel : personnaliser domaines, ports, images
./install.sh           # installe ou met à jour (idempotent)
# ou
make install
```

Pour afficher uniquement le plan sans rien modifier :

```bash
./install.sh --dry-run
```

La commande est idempotente : relancer `./install.sh` après un `git pull`
met à jour les configs/Quadlets, ne régénère pas les secrets existants et ne
supprime rien de l'ancienne stack.

## Release GitHub et auto-update de l'installateur

Préparation d'une release :

```bash
git tag v0.1.0 && git push --tags   # déclenche .github/workflows/release.yml
python3 scripts/package_release.py  # ou en local : dist/arp-homelab-<version>.tar.gz + SHA256SUMS
```

Installation / mise à jour depuis GitHub Releases :

```bash
# HOMELAB_GITHUB_REPO=owner/repo dans ~/.config/arp-homelab/install.env
# ou --github-repo owner/repo
./install-release.sh --github-repo owner/arp-homelab
# mises à jour suivantes : même commande, l'installateur se met à jour lui-même
/opt/arp-homelab/current/install-release.sh

./install-release.sh --rollback            # release précédente
./install-release.sh --version v0.1.0      # release précise
./install-release.sh --no-self-update      # mode dépôt local (git pull + install.sh)
```

Fonctionnement : GitHub Releases + archive `.tar.gz` + `SHA256SUMS` vérifié ;
installation dans `/opt/arp-homelab/releases/<tag>` et lien symbolique
`/opt/arp-homelab/current` (sudo requis, `arp` a les droits). La config
persistante vit dans `~/.config/arp-homelab/install.env` (créée depuis
`.env.example` si absente ; ne contient aucun secret réel).

## Mise à jour, rollback et historique (outils standards)

On ne réimplémente pas de gestionnaire de releases maison : on s'appuie sur
les mécanismes natifs **Git + Podman auto-update + systemd**.

### Configs et unités (Git = source de vérité et historique)

```bash
git pull && ./install.sh      # mettre à jour configs/Quadlets/unités (idempotent)
make status                   # état services/timers/certificats/disque (lecture seule)
make doctor                   # même diagnostic en JSON
make logs                     # journal utilisateur en direct
git checkout <tag-ou-commit>  # choisir une version
./install.sh                  # réappliquer cette version
git log --oneline --decorate  # historique des releases
```

Un tag Git par release (ex. `v2026.12.17`) suffit pour rollbacker :
`git checkout v... && ./install.sh`. Les secrets existants ne sont pas
régénérés/écrasés et les données ne sont pas touchées.

### Images de conteneurs (Podman auto-update natif)

- Chaque Quadlet porte `AutoUpdate=registry` (images distantes) ou
  `AutoUpdate=local` (image Caddy locale).
- `podman-auto-update.timer` (timer systemd livré par Podman, drop-in
  `host/systemd/podman-auto-update.timer.d/override.conf` pour l'horaire)
  exécute `podman auto-update` ; en cas d'échec de redémarrage de l'unité,
  Podman revient automatiquement à l'image précédente (`--rollback` est le
  comportement par défaut).
- `make check-updates` → `podman auto-update --dry-run` pour voir les mises à
  jour disponibles sans rien appliquer.
- Pour un rollback d'image manuel : épingler l'ancien tag/digest dans `.env`
  puis `./install.sh` (ou `podman auto-update` selon le besoin). Pour un
  rollback fiable, ajouter un `HealthCmd=`/sdnotify et `Notify=healthy` au
  Quadlet du service concerné.
- Ne pas purger toutes les images (`podman system prune -a`) : conserver les
  anciennes images permet le rollback Podman.

### Données et sauvegardes

- Les migrations de base de données doivent suivre le modèle
  **expand/contract** (compatible N et N-1) pour qu'un rollback d'image
  fonctionne sans restauration de base.
- Sauvegardes : utiliser un outil standard (**restic** ou **borgmatic**)
  pour les volumes/données et `pg_dump` pour PostgreSQL ; ces sauvegardes
  sont hors du périmètre du dépôt infra et ne sont pas réimplémentées ici.
- Un rollback de configuration/image ne restaure pas les données : elles
  relèvent de la sauvegarde.

## Validation

```bash
make check      # scan anti-secrets + tests + validation du dépôt
make ci         # CI locale complète, identique à GitHub Actions
make hooks      # active le hook pre-push (lance make ci avant chaque push)
```

En local (Fedora 45, OS cible), toujours valider avec `make ci` avant de
pousser pour économiser les minutes GitHub Actions (compte gratuit). La CI
GitHub tourne sur le runner gratuit `ubuntu-latest`, avec un seul job, sans
matrice ni dépendances ajoutées, déclenché sur `push` vers `main`,
`pull_request` et `workflow_dispatch`, avec annulation des runs obsolètes
(`concurrency`) et timeout 10 min. Elle exécute le même
`scripts/ci_local.sh` que la CI locale Fedora. Le workflow `release` ne
tourne que sur les tags `v*`.

## Secrets

- Générés localement dans `~/.config/arp-homelab/secrets/` (`chmod 600`),
  jamais dans Git, jamais affichés. Chaque secret fait 64 octets de hasard
  cryptographique (`secrets.token_urlsafe(64)`, ~86 caractères / 512 bits),
  généré une seule fois puis conservé tel quel aux mises à jour suivantes.
- Montés dans les conteneurs via Podman secrets / `/run/secrets/...`.
- Secrets applicatifs à terme dans Vaultwarden + vaultwarden-secrets-api avec
  clés API à scope par application.

## Certificats et rotation automatique

- **Let's Encrypt (public)** : renouvellement automatique Caddy.
- **Interne (Caddy côté client)** : ACME step-ca automatique.
- **Services internes + PostgreSQL** : `arp-homelab-cert-renew.timer`
  (2×/jour + jitter) → `scripts/cert_renew.py`, seuil < 1/3 ou < 30 jours,
  écriture atomique, reload ciblé ; PostgreSQL via `SELECT pg_reload_conf()`.
- **Racine/intermédiaires** : rotation avec chevauchement et mise à jour
  atomique du bundle de confiance `~/.config/arp-homelab/ca/step-ca-root.crt`.
- **Profil actuel** : ECDSA P-384 (CA) / P-256 (feuilles), aligné sur
  Let's Encrypt ; bascule automatique ML-DSA-87 / hybride quand Let's Encrypt
  activera le post-quantique.
- **SSH** : OpenSSH >= 10.6, KEX `mlkem768x25519-sha256`, signatures
  `ssh-mldsa44-ed25519`.

## Confiance CA interne (clients LAN)

Les composants de la plateforme montent déjà le bundle step-ca. Pour les
clients LAN qui accèdent à `*.home.lab` (navigateurs, CLI), importer
`~/.config/arp-homelab/ca/step-ca-root.crt` dans le magasin de confiance du
client. Les domaines publics `ar-philipot.fr` utilisent Let's Encrypt.

## PostgreSQL TLS

- `ssl=on`, `pg_hba.conf` uniquement `hostssl`.
- Tous les clients : `sslmode=verify-full` + bundle step-ca.
- Aucune connexion en clair tolérée.

## Bascule depuis l'ancienne stack

L'installation ne lit, ne copie et ne modifie aucun fichier de `~/src`, aucun
crontab ni conteneur existant. La bascule finale (arrêt de l'ancienne stack,
reprise des ports 53/80/443) reste une décision manuelle explicite.

## Propriété des données et comptes applicatifs

- `HOMELAB_DATA_DIR` est créé et possédé par `app:app` (mode `0700`) ; l'install
  refuse de tourner en `root`/`sudo`.
- Images dont le processus tourne en root : mapping rootless par défaut
  (`conteneur 0 → app`).
- Images dont le compte applicatif n'est pas root : `UserNS=keep-id:uid=<uid>,gid=<gid>`
  injecté automatiquement (inspection de l'image) ou via `USERNS_<SERVICE>`
  (ex. `USERNS_POSTGRES=keep-id:uid=999,gid=999` car l'entrypoint postgres drop
  vers uid 999).
- Contrôle post-install : tout fichier de la zone de données hors `app:app`
  fait échouer le déploiement.
- Les `*.env.example` sont rendus en fichiers `.env` locaux (mode `0600`, hors
  Git) à partir des secrets générés localement ; les templates `.tpl` ne
  contiennent jamais de valeur secrète.

## Pare-feu et journaux

- firewalld ouvre HTTP/HTTPS + ports Caddy + VPN ; DNS et Cockpit sont limités
  au `LAN_CIDR` par rich rules.
- Les conteneurs loguent vers `journald` (`LogDriver=journald`) pour éviter la
  croissance illimitée des fichiers de logs Podman ; Caddy conserve son fichier
  JSON dédié pour CrowdSec.

## Limites connues (à traiter avant bascule réelle)

- `scripts/step_ca_init.sh` initialise step-ca (racine/intermédiaire/ACME) ;
  l'émission initiale des certificats par service et les sidecars TLS restent
  à finaliser/valider sur l'hôte.
- Sidecars terminateurs TLS à déployer pour les applications qui ne parlent pas
  HTTPS nativement (blocage principal restant).
- Forgejo : créer la source OIDC en base (`forgejo admin auth add-oauth`) puis
  retirer le `forward_auth` Caddy.
- Étendre `HealthCmd=`/`Notify=healthy` aux autres Quadlets (déjà fait pour
  Caddy, PostgreSQL et le site statique) pour rendre le rollback Podman
  auto-update fiable sur chaque service.
- Sauvegardes restic/borgmatic + `pg_dump` à planifier.

## Durcissement sécurité complémentaire

- Les secrets référencés par `/run/secrets/...` (Authelia, Forgejo, ActiveMQ Artemis,
  Sync-in, CrowdSec) sont créés en Podman secrets par `./install.sh` et montés
  en lecture seule dans les conteneurs concernés.
- Les interfaces d'administration passant par Authelia (`technitium`,
  `wg-easy`, `lldap`, `quadletman`, `artemis`, `crowdsec`,
  `vaultwarden-secrets-api`) exigent `two_factor` **et** l'appartenance au
  groupe LLDAP `admins` (à créer dans LLDAP).
- `HealthCmd=` + `Notify=healthy` ajoutés à Caddy, PostgreSQL et Nginx statique
  pour un rollback Podman auto-update fiable ; à étendre aux autres images
  selon leurs outils disponibles.
- Rétention journald limitée par `host/journald/99-arp-homelab.conf`
  (`SystemMaxUse=1G`, `MaxRetentionSec=1month`).

## Runtime : terminaison TLS interne et administration

- **internal-tls** (bloc `02-ingress`) est un Caddy interne qui obtient ses
  certificats par ACME step-ca et expose `https://<service>.home.lab:443`.
  Le Caddy principal fait `reverse_proxy https://internal-tls.home.lab:443`
  (validation step-ca) ; `internal-tls` relaie ensuite en HTTP vers les
  applications sur `homelab-net`. PostgreSQL, LDAP/LDAPS, ActiveMQ Artemis/TLS et les
  flux de données restent en TLS direct. Ce choix pragmatique homelab évite
  un sidecar par application tout en gardant Caddy→composant en HTTPS signé
  step-ca.
- `scripts/step_ca_init.sh` initialise la CA au premier déploiement (expansion
  `~` corrigée) ; `scripts/cert_renew.py` renouvelle réellement via step-cli.
- Le timer systemd `arp-homelab-cert-renew` pointe vers le chemin réel du
  dépôt/release (`@REPO_DIR@` rendu à l'installation).
- `make status` couvre maintenant `internal-tls`.

### Bootstrap runtime complété

- `scripts/cert_bootstrap.sh` (appelé par `./install.sh` après démarrage des
  unités) émet les certificats TLS directs **PostgreSQL** et **LLDAP/LDAPS**
  via `step ca certificate` (provisioner admin, clé locale) si absents.
- Les alias DNS `<service>.home.lab` des UIs HTTP sont portés par le gateway
  `internal-tls` (plus par les conteneurs applicatifs) afin que les challenges
  ACME HTTP-01/TLS-ALPN de step-ca arrivent bien sur `internal-tls` ; les
  alias `postgres.home.lab`, `lldap.home.lab` et `step-ca.home.lab` restent
  portés par leurs services (flux TLS directs). L'UI LLDAP utilise
  `lldap-ui.home.lab` pour éviter le conflit avec LDAP/LDAPS.
- L'émission/renouvellement des certificats UIs est entièrement déléguée à
  Caddy ACME (gateway `internal-tls`), et les certificats directs
  PostgreSQL/LLDAP sont renouvelés par `cert_renew.py`.

## Sauvegardes (restic standard)

- Copier `host/backup/backup.env.example` vers `/etc/arp-homelab/backup.env`
  (`0600`), définir `RESTIC_REPOSITORY` et `RESTIC_PASSWORD_FILE` (fichier
  `chmod 600`).
- `scripts/backup.sh` exécute `pg_dumpall` (via `podman exec postgres`) puis
  `restic backup` des données + configs, avec rétention
  `--keep-daily 7 --keep-weekly 4 --keep-monthly 6 --prune`.
- Le timer `arp-homelab-backup.timer` (02:30 + jitter) est activé
  automatiquement si `restic` est installé sur l'hôte.
- Restauration : `restic restore latest --target /` (ou cible dédiée) puis
  `install.sh` pour régénérer les unités.

## Alerting (Gotify)

- Copier `host/notify/notify.env.example` vers `/etc/arp-homelab/notify.env`
  (`0600`) et y placer l'URL Gotify + le chemin du token (`chmod 600`).
- Chaque Quadlet déclare `OnFailure=arp-homelab-notify@%n.service` ; en cas
  d'échec d'unité, `scripts/notify_failure.sh` envoie une notification Gotify.
- `make backup` lance `scripts/backup.sh` (restic + pg_dumpall) ;
  `make logs` suit le journal (`journalctl -f`).

## Segmentation réseau optionnelle

- `HOMELAB_ENABLE_DATA_NETWORK=false` par défaut (homelab simple, réseau
  plat `homelab-net`).
- Passer à `true` + `HOMELAB_DATA_NETWORK=homelab-data` sépare l'edge (Caddy)
  du reste : Caddy reste sur `homelab-net`, `internal-tls` et `step-ca` sont
  dual-homed, et toutes les autres applications/données migrent sur
  `homelab-data` (réseau créé par `quadlet/homelab-data.network`).
- `cert_bootstrap.sh` utilise alors automatiquement `homelab-data` pour
  joindre step-ca.

## ActiveMQ Artemis (MQTT5 / TLS / WSS)

- Broker MQTT 3.1/3.1.1/5.0 avec QoS 0/1/2, TLS direct `8883`
  (`ARTEMIS_MQTT_PORT`) et MQTT over WebSocket/TLS `8884`
  (`ARTEMIS_WSS_PORT`), ports ouverts uniquement au `LAN_CIDR` via firewalld.
- Certificats step-ca émis par `cert_bootstrap.sh` + conversion PKCS12 pour
  Artemis ; renouvellement via `cert_renew.py` (régénère aussi `server.p12`).
- `journal-type NIO` obligatoire en rootless (AIO `io_getevents` interdit par
  seccomp) ; image épinglée `apache/activemq-artemis:2.44.0` (tag Docker Hub
  disponible vérifié) ; test runtime réel `test_runtime_artemis.py` valide le
  démarrage des accepteurs MQTT 8883/8884 et la propriété `app:app`.
- Cluster prêt dans `config/artemis/broker.xml.tpl` (bloc `cluster-connections`
  commenté pour un second nœud).
- Console web Hawtio exposée via Caddy/Authelia (`artemis.ar-philipot.fr` et
  `artemis.home.lab`) ; module OIDC JAAS configuré dans
  `config/artemis/login.config.tpl` (JWT Authelia pour les clients, en
  complément de mTLS step-ca).
