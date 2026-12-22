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
- **Profil actuel validé** : ECDSA P-256 (CA et feuilles, défaut step-ca 0.31), aligné sur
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

## Silo S3 (pgsty/silo)

- **Image** : `docker.io/pgsty/silo:RELEASE.2026-12-16T00-00-00Z`
  (`IMAGE_SILO`, tag de release épinglé, `AutoUpdate=registry`).
- **Endpoints** :
  - console : `https://silo.ar-philipot.fr` (public) et
    `https://silo.home.lab` (interne). OIDC natif Authelia (`client_id=silo`),
    politique `admins` = MFA + groupe LLDAP `admins` ; pas de `forward_auth`.
  - API S3 : `https://s3.ar-philipot.fr` (public) et
    `https://s3.home.lab` (interne). TLS Let's Encrypt côté public, TLS
    step-ca natif côté Silo ; les signatures SigV4 utilisent le `Host`
    d'origine, préservé par Caddy. Aucun port n'est publié sur l'hôte.
- **TLS** : `scripts/cert_bootstrap.sh` émet `certs/silo/server.crt` avec les
  SAN `silo.home.lab` et `s3.home.lab`, crée les liens `public.crt` /
  `private.key` attendus par Silo et le volume `/certs` est monté en
  lecture seule. `arp-homelab-cert-renew.timer` renouvelle le certificat
  puis redémarre `silo.service` (écriture atomique + rollback Podman).
- **Comptes et OIDC** :
  - utilisateurs admin : groupe LLDAP `admins`, connexion console via
    Authelia (MFA + consentement implicite, issuer public partagé) ;
  - politique IAM Silo `admins` : créée automatiquement par
    `scripts/silo_init.sh` à l'installation (ou `make silo-init`), elle
    reprend les droits `consoleAdmin` (S3 + admin + KMS + tables) ;
  - compte root de secours : `silo-admin` + Podman secret
    `silo_root_password` (512 bits, monté dans `/run/secrets`, jamais dans Git) ;
    le secret client OIDC est haché en PBKDF2 dans Authelia et stocké dans
    `silo.env` local `0600` (limitation upstream : Silo n'accepte pas
    `*_FILE` pour le secret OIDC).
- **Utilisation S3** : créer un bucket et une clé d'accès/secret par
  application dans la console Silo (ne pas utiliser le compte root pour les
  applications, ne pas rendre de bucket anonyme sans besoin). Exemple de
  cible restic : `RESTIC_REPOSITORY=s3:https://s3.home.lab/arp-homelab` avec
  `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_DEFAULT_REGION` et
  `SSL_CERT_FILE=~/.config/arp-homelab/ca/step-ca-root.crt` (voir
  `host/backup/backup.env.example`).
- **Données et sauvegarde** : volume `~/.local/share/arp-homelab/silo`
  (`app:app 0700`, mapping rootless conteneur 0 → `app`). Si restic cible
  Silo, `scripts/backup.sh` exclut automatiquement `$HOMELAB_DATA_DIR/silo`
  (sinon le dépôt restic serait sauvegardé dans le volume qui le contient) ;
  prévoir une copie offsite du bucket/dépôt (ex. `rclone crypt` vers pCloud).
- **Santé et logs** : healthcheck natif
  `/usr/bin/silo --certs-dir /certs healthcheck ready` ; logs en `journald`
  (`LogDriver=journald`), aucune rotation de fichiers propre à Silo.
- **Validation** : `systemctl --user status silo.service`,
  `podman logs silo`, `curl --cacert ~/.config/arp-homelab/ca/step-ca-root.crt
  https://silo.home.lab/api/v1/login`, `make silo-init`, puis connexion
  console via Authelia avec un compte du groupe `admins` et test
  d'écriture/lecture S3 avec une clé dédiée.

## Portail mini-cloud (SvelteKit + API REST Go + opérations)

- **Image** : `localhost/arp-portal:0.1.0` (`IMAGE_PORTAL`), construite
  localement par `scripts/build_portal.sh` à partir de `portal/Containerfile`
  (multi-stage Node 22 build frontend SvelteKit → Go → distroless non-root).
  `./install.sh` reconstruit l'image avant d'installer les unités.
  `AutoUpdate=local`, `ReadOnly=true`, `DropCapability=ALL`,
  `NoNewPrivileges=true`.
- **Accès** : `https://portal.ar-philipot.fr` (public) et
  `https://portal.home.lab` (interne), sans `forward_auth` : le portail est un
  client OIDC natif Authelia (PKCE S256, state, nonce), `authorization_policy:
  two_factor`, groupes `admins`/`users` lus dans l'ID token validé.
- **Interface SvelteKit** : frontend Svelte 5/TypeScript/Tailwind compilé
  statiquement dans `portal/web/build` et embarqué dans le binaire Go. Pages
  Vue d'ensemble (KPIs, services à surveiller, métriques CPU/RAM/swap/disques),
  Services (recherche/filtres instantanés, grille/liste), Fiche service
  (accès, état, logs et opérations admin avec confirmation), Architecture
  (schéma SVG interactif zoom/pan/sélection + vue Archify multi-niveaux
  Contexte, Blocs logiques, Déploiement détaillé, Flux SSO & passkeys embarquée
  depuis `docs/archify/arp-homelab-*.json` et
  `portal/web/static/architecture-archify*.html`), Identité & groupes
  (Authelia : fournisseur OIDC, passkeys/MFA, rôle et groupes ; LLDAP :
  groupes, membres et utilisateurs en lecture seule, admin-only) et Compte
  (identité, Passkeys & MFA, thème, déconnexion, OpenAPI, GraphQL). Le catalogue n'est plus
  modifiable via l'interface ; il est alimenté par
  `config/portal/catalog.json.tpl` puis persisté dans `portal.json`, et fusionné
  au démarrage pour propager les URLs publiques SSO et les nouveaux services
  sans écraser les données existantes. Les boutons « Ouvrir » ciblent l'URL
  publique (session SSO partagée) ; les URLs internes restent visibles sur la
  fiche détail. Les logs et actions sont réservés aux admins.
- **API REST** : `/api/v1/me` (avec `passkeys_url`), `/api/v1/services`
  (lecture seule), `/api/v1/status`, `/api/v1/system`, `/api/v1/units`,
  `/api/v1/units/{unit}/action`, `/api/v1/units/{unit}/logs`,
  `/api/v1/architecture`, `/api/v1/identity`, `/api/v1/directory/users`,
  `/api/v1/directory/groups`, OpenAPI généré par **Huma v2**
  (`/api/v1/openapi.json` / `.yaml`) et Swagger UI locale `/api/docs`
  (`swagger-ui-dist 5.34.0` vendorisé, jeton CSRF injecté pour les essais
  admin). **API GraphQL unifiée** : `POST /api/v1/graphql`, avec les requêtes
  du portail et la mutation `unitAction` (mêmes actions start/stop/restart/
  reload + force que REST, profondeur de requête limitée à 10). La page `/identity` expose Authelia (identité centralisée) et
  LLDAP (AD/groupes) en lecture seule ; l'annuaire détaillé est admin-only.
  Session HttpOnly, mutations admin + `X-CSRF-Token`, contrôle d'origine,
  validation stricte, corps limité à 64 Kio, CSP stricte (hash du script
  inline SvelteKit calculé au démarrage). Aucun endpoint de
  création/modification du catalogue.
- **Proxys SSO LLDAP / Artemis** : le même binaire/conteneur ouvre deux
  listeners internes utilisés par `internal-tls` :
  - `17171` pour `lldap-ui` (session admin LLDAP via
    `lldap_admin_password`) ;
  - `17172` pour `artemis.home.lab` (login JAAS Hawtio admin via
    `artemis_admin_password`, cookie `JSESSIONID` injecté).
  Les deux exigent `Remote-User`/`Remote-Groups` (groupe `admins`) issus de
  `forward_auth` ; les deux secrets ne sont montés que dans `portal`
  (`/run/secrets`, `0444`).
- **Opérations réelles** : le conteneur n'accède **ni au socket Podman ni à
  D-Bus**. Il appelle `portal-agent` via le socket Unix
  `${HOMELAB_DATA_DIR}/portal-agent/agent.sock` monté sur `/run/portal-agent`
  avec le jeton Podman secret `portal_agent_token`. Agent :
  `host/systemd/arp-homelab-portal-agent.service` +
  `scripts/portal_agent.py`, exécuté en `systemd --user`.
  - actions : `start`, `restart`, `reload` sur les unités autorisées ;
    `stop` et `restart` interdits sur les unités protégées (`step-ca`, `caddy`,
    `internal-tls`, `authelia`, `lldap`, `postgres`, `portal`, agent) sauf
    `force: true` explicite depuis l'interface/API (confirmation admin,
    audit) ;
  - métriques système : CPU, load average, RAM, swap, utilisation des
    partitions clés (`/`, `/boot`, `/home`, données applicatives, `/var`) ;
  - logs : `journalctl --user` borné à 500 lignes ;
  - allowlist par défaut : services du catalogue ; audit JSON dans `journald` ;
  - socket mode `0600`, répertoire `0700`, jeton vérifié en temps constant.
- **Données** : `~/.local/share/arp-homelab/portal/portal.json` (catalogue
  persistant, écriture atomique `0600`, inclus dans restic) ; seed rendu depuis
  `config/portal/catalog.json.tpl` via
  `~/.config/arp-homelab/portal/catalog.json` et re-fusionné au démarrage
  (URLs, descriptions, tags, nouveaux services du seed).
- **Santé** : `HealthCmd=/portal healthcheck` ; logs conteneur en `journald`.
- **Validation** : `./install.sh` puis `make status` ; se connecter à
  `https://portal.ar-philipot.fr` (compte `admins` + MFA), enregistrer une
  passkey depuis « Passkeys & MFA » puis tester une connexion sans mot de
  passe ; vérifier que les apps du catalogue s'ouvrent sans nouvelle
  authentification (dont LLDAP UI via le proxy SSO), tester une action non
  destructive (ex. redémarrer un service applicatif) et consulter les logs ;
  vérifier qu'un compte `users` ne voit ni les logs ni les actions et que le
  CSRF/Origine invalides sont refusés. Tests : `cd portal && go test ./...` et
  `python3 -m unittest tests.test_portal tests.test_portal_agent
  tests.test_runtime_sso`.

## SSO de bout en bout (session Authelia partagée)

Objectif : une fois connecté au portail (`portal.ar-philipot.fr`, MFA
Authelia), cliquer sur « Ouvrir » dans le catalogue amène directement à
l'application, sans redemander mot de passe ni MFA.

- **Cookie de session partagé** : Authelia configure `authelia_session` sur
  le domaine `ar-philipot.fr` (12 h, inactivité 1 h). Toutes les applications
  publiques (`*.ar-philipot.fr`) reçoivent le même cookie.
- **Consentement implicite** : chaque client OIDC Authelia déclare
  `consent_mode: implicit`. La session MFA du portail suffit pour obtenir un
  code d'autorisation dans Vaultwarden, Gotify, Sync-in, wg-easy, Technitium,
  Silo, Artemis et le portail lui-même.
- **Issuer public accessible en interne** : `auth.ar-philipot.fr` est un
  `NetworkAlias` de `internal-tls`, qui sert un certificat step-ca pour ce nom
  et relaie vers Authelia. Les conteneurs clients joignent donc l'issuer
  public avec leur bundle de confiance existant (`SSL_CERT_FILE` /
  `NODE_EXTRA_CA_CERTS` / `PORTAL_CA_FILE`). Le `forward_auth` Caddy cible
  aussi `https://auth.ar-philipot.fr` via `internal-tls` (et non plus le port
  interne 9091).
- **Politique d'accès** : la règle `group:admins` + MFA est évaluée avant la
  règle publique générale `*.ar-philipot.fr` (elle-même en `two_factor`).
  Les interfaces admin `lldap-ui.ar-philipot.fr`, `crowdsec.ar-philipot.fr`,
  `quadletman.ar-philipot.fr` et `vaultwarden-secrets-api.ar-philipot.fr`
  sont exposées sur le domaine public derrière `forward_auth` ; les routes
  internes `*.home.lab` restent disponibles.
- **Forgejo** : `ENABLE_REVERSE_PROXY_AUTHENTICATION=true` avec les en-têtes
  Authelia `Remote-User` / `Remote-Email` / `Remote-Name`,
  auto-enregistrement du compte au premier accès et formulaire local désactivé
  (`ENABLE_INTERNAL_SIGNIN=false`). Pour une installation neuve, créer
  l'administrateur avec le futur nom LLDAP avant le premier clic :
  `podman exec forgejo forgejo admin user create --admin --username <user>
  --email <email> --random-password`.
- **Silo** : `MINIO_IDENTITY_OPENID_CONFIG_URL` utilise l'issuer public
  `https://auth.ar-philipot.fr/.well-known/openid-configuration` pour
  partager le cookie public avec le portail.
- **LLDAP UI** : la route passe par un proxy SSO intégré au portail
  (`PORTAL_LLDAP_PROXY_LISTEN_ADDR`, port `LLDAP_SSO_PROXY_PORT=17171`).
  Caddy transmet `Remote-User` / `Remote-Groups` après `forward_auth` ; le
  proxy n'accepte que les requêtes de `internal-tls` (`PORTAL_LLDAP_PROXY_ALLOWED_SOURCE`),
  vérifie le groupe `admins`, ouvre une session administrateur LLDAP
  avec le secret Podman `lldap_admin_password` et l'injecte côté serveur
  (aucun mot de passe LLDAP demandé dans le navigateur). Le conteneur
  `portal` monte ce secret en lecture seule (`0444`) ; le port du proxy reste
  interne à `homelab-net`.
- **Artemis / console Hawtio** : seconde route SSO intégrée au portail
  (`PORTAL_ARTEMIS_PROXY_LISTEN_ADDR`, port `ARTEMIS_SSO_PROXY_PORT=17172`).
  Le proxy n'accepte que les requêtes de `internal-tls`
  (`PORTAL_ARTEMIS_PROXY_ALLOWED_SOURCE`). Après `forward_auth` (groupe
  `admins`), le proxy se connecte réellement à
  Hawtio via `POST /console/auth/login` avec le compte administrateur Artemis
  (secret Podman `artemis_admin_password` monté uniquement dans `portal`,
  `0444`), récupère le cookie de session `JSESSIONID` et l'injecte côté
  serveur ; le navigateur n'a plus de login local. Les modules JAAS du broker
  (`OIDCLoginModule` MQTT + `PropertiesLoginModule`, rôles `management.xml`)
  restent inchangés et actifs, ainsi que les comptes MQTT OIDC/locaux.
- **Passkeys / WebAuthn** : Authelia active `webauthn.enable_passkey_login`,
  `experimental_enable_passkey_uv_two_factors` (une passkey avec vérification
  utilisateur — PIN/biométrie — satisfait directement `two_factor`),
  `display_name: 'ARP Cloud'` et `user_verification: required`. L'entrée
  « Passkeys & MFA » du portail ouvre
  `https://auth.ar-philipot.fr/settings/two-factor-authentication` pour
  enregistrer, renommer ou supprimer passkeys et TOTP. Le RP WebAuthn est
  `auth.ar-philipot.fr` : privilégier l'URL publique pour enregistrer et
  utiliser les passkeys (le nom interne `authelia.home.lab` a une autre
  origine WebAuthn). La connexion sans mot de passe se fait sur la page de
  login Authelia via le bouton passkey ; garder au moins un TOTP/passkey de
  secours. La gestion administrateur en CLI reste possible via
  `authelia storage user webauthn list|delete` dans l'image Authelia.
- **Validation runtime** : `python3 -m unittest tests.test_runtime_sso` lance
  PostgreSQL, LLDAP, Authelia (config de production) et un Caddy
  `forward_auth` via `internal-tls` ; il vérifie une seule connexion
  mot de passe + TOTP, l'autorisation silencieuse de plusieurs clients OIDC
  (`portal`, `vaultwarden`, `silo`), l'exposition du challenge passkey
  (`/api/firstfactor/passkey`, `rpId=auth.ar-philipot.fr`,
  `userVerification=required`), l'API de gestion des credentials WebAuthn,
  et la transmission de `Remote-User` sur un autre sous-domaine public.
  Tests unitaires des proxys SSO :
  `cd portal && go test ./internal/lldapproxy ./internal/hawtioproxy`.
- **Limites applicatives** : CrowdSec et vaultwarden-secrets-api sont des API
  sans interface web ; les liens `*.home.lab` ont un cookie de domaine
  distinct (session LAN/VPN séparée). La déconnexion du portail détruit la
  session portail, pas le cookie SSO Authelia : se déconnecter aussi sur
  `https://auth.ar-philipot.fr` pour fermer toutes les sessions.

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

- `scripts/step_ca_init.sh` initialise step-ca (racine/intermédiaire/ACME),
  `cert_bootstrap.sh` émet les certificats directs PostgreSQL/LLDAP/Artemis/Silo ;
  le gateway `internal-tls` termine TLS pour les applications HTTP (Silo utilise
  TLS natif step-ca).
- Forgejo : SSO web via `forward_auth` + en-têtes de confiance Authelia
  (`ENABLE_REVERSE_PROXY_AUTHENTICATION`) ; la source OIDC en base n'est plus
  nécessaire pour le navigateur. Créer l'admin initial avec le futur nom LLDAP
  si l'instance est neuve (voir section SSO).
- ActiveMQ Artemis : OIDC natif Hawtio incompatible avec Authelia 4.39
  (`typ: at+jwt` refusé par Hawtio 4.7/Nimbus) ; la console est désormais
  ouverte sans login navigateur par le proxy SSO du portail qui effectue un
  vrai login JAAS admin côté serveur (sécurité broker/roles conservée). Flux
  authorization code + PKCE + TOTP MFA réel Authelia automatisé
  (`test_runtime_artemis_authelia_oidc.py`, avec overrides de test policy
  two_factor/sans refresh_token et mapping lldap_admin=admin) ; `iss` non
  épinglé par OIDCLoginModule 2.57.
- LLDAP UI : SSO via le proxy intégré au portail (voir section SSO) ; le
  conteneur `portal` porte le secret `lldap_admin_password` pour ouvrir la
  session administrateur LLDAP côté serveur.
- Caddy : le plugin bouncer CrowdSec du Containerfile n'est pas encore câblé
  dans le Caddyfile (CrowdSec collecte les logs ; son API/console est exposée
  derrière Authelia sans UI web dédiée dans cette stack).

## Durcissement sécurité complémentaire

- Les secrets référencés par `/run/secrets/...` (Authelia, Forgejo, Sync-in,
  CrowdSec) sont créés en Podman secrets par `./install.sh` et montés en
  lecture seule dans les conteneurs concernés. ActiveMQ Artemis reçoit ses
  identifiants locaux via `artemis.env` (fichier local `0600` hors Git).
- Les interfaces d'administration passant par Authelia (`technitium`,
  `wg-easy`, `lldap-ui`, `quadletman`, `artemis`, `crowdsec`,
  `vaultwarden-secrets-api`, `silo`) exigent `two_factor` **et**
  l'appartenance au groupe LLDAP `admins` (à créer dans LLDAP), y compris
  lorsqu'elles sont exposées sur le domaine public ; la règle admin précède la
  règle générale du domaine public. Pour Silo, l'OIDC natif impose la
  politique Authelia `admins` (MFA + groupe) et le claim `groups` alimente la
  politique IAM Silo `admins`.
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
- `make status` couvre `internal-tls`.

### Bootstrap runtime complété

- `scripts/cert_bootstrap.sh` (appelé par `./install.sh` après démarrage de
  step-ca et avant le reste des applications) émet les certificats TLS directs
  **PostgreSQL**, **LLDAP/LDAPS**, **ActiveMQ Artemis** et **Silo**
  (`silo.home.lab` + SAN `s3.home.lab`) via `step ca certificate`
  (provisioner admin, clé locale) si absents, crée les liens Silo
  `public.crt`/`private.key`, et génère le PKCS12 Artemis.
- Les alias DNS `<service>.home.lab` des UIs HTTP sont portés par le gateway
  `internal-tls` (plus par les conteneurs applicatifs) afin que les challenges
  ACME HTTP-01/TLS-ALPN de step-ca arrivent bien sur `internal-tls` ; les
  alias `postgres.home.lab`, `lldap.home.lab` et `step-ca.home.lab` restent
  portés par leurs services (flux TLS directs). Silo est aussi un flux TLS
  direct : ses certificats couvrent `silo.home.lab` et `s3.home.lab`, et les
  routes Caddy pointent directement sur `https://silo:<port>` avec
  `tls_server_name` step-ca (sans `internal-tls`) pour préserver le `Host`
  des signatures S3. L'UI LLDAP utilise `lldap-ui.home.lab` pour éviter le
  conflit avec LDAP/LDAPS.
- L'émission/renouvellement des certificats UIs est entièrement déléguée à
  Caddy ACME (gateway `internal-tls`), et les certificats directs
  PostgreSQL/LLDAP/Artemis/Silo sont renouvelés par `cert_renew.py`.

## Sauvegardes (restic standard)

- Copier `host/backup/backup.env.example` vers `/etc/arp-homelab/backup.env`
  (`0600`), définir `RESTIC_REPOSITORY` et `RESTIC_PASSWORD_FILE` (fichier
  `chmod 600`).
- `scripts/backup.sh` exécute `pg_dumpall` (via `podman exec postgres`) puis
  `restic backup` des données + configs, avec rétention
  `--keep-daily 7 --keep-weekly 4 --keep-monthly 6 --prune`.
- Cible S3 locale Silo possible : `RESTIC_REPOSITORY=s3:https://s3.home.lab/arp-homelab`
  + clés S3 dédiées + `SSL_CERT_FILE` vers la racine step-ca ; dans ce cas
  `$HOMELAB_DATA_DIR/silo` est exclu du snapshot pour éviter la récursion.
  Pour une copie hors site, synchroniser le dépôt/bucket avec `rclone crypt`
  vers pCloud (pCloud n'est pas S3-compatible).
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

## Image Caddy

`IMAGE_CADDY=docker.io/library/caddy:2.10` (image officielle épinglée,
validée en runtime). `containers/caddy/Containerfile` reste fourni pour un
build local avec le plugin CrowdSec, mais le bouncer n'est pas encore câblé
dans le Caddyfile ; CrowdSec consomme les logs Caddy et son UI est interne.

## ActiveMQ Artemis (MQTT5 / TLS / WSS / OIDC)

- Broker MQTT 3.1/3.1.1/5.0 avec QoS 0/1/2, TLS direct `8883`
  (`ARTEMIS_MQTT_PORT`) et MQTT over WebSocket/TLS `8884`
  (`ARTEMIS_WSS_PORT`), ports ouverts uniquement au `LAN_CIDR` via firewalld.
- Image officielle épinglée : `docker.io/apache/artemis:2.57.0` (namespace
  `apache/artemis`, entrypoint et layout `/opt/artemis` validés). Le tag
  historique `apache/activemq-artemis` reste bloqué en 2.44.
- `journal-type NIO` obligatoire en rootless (AIO `io_getevents` interdit par
  seccomp). L'entrypoint crée l'instance au premier démarrage avec
  `--http-host 0.0.0.0 --http-port 8161` puis réapplique les templates
  (`broker*.xml`, `login.config`, `jolokia-access.xml`, `management.xml`,
  `artemis.profile` rôles Hawtio) à chaque démarrage.
- Authentification MQTT (domaine JAAS `activemq`) :
  - **OIDCLoginModule (Artemis 2.54+)** : le client MQTT place un **JWT
    Authelia dans le champ password** (username ignoré ; callback JAAS
    `JwtCallback` validé). Options : provider interne
    `https://authelia.${INTERNAL_DOMAIN}`, `audience="artemis"`,
    `caCertificate` = racine step-ca,
    `requiredClaims="aud,iss,sub,exp,preferred_username"`,
    `identityPaths="preferred_username"`, `rolesPaths="groups"`,
    `roleMapping="admins=admin,mqtt=mqtt"`.
  - **PropertiesLoginModule sufficient en fallback** : compte `admin` (rôles
    `admin` + `amq` pour Hawtio) et compte MQTT local `mqtt` (rôle `mqtt`).
  - Client OIDC Authelia `artemis` (`scopes: [openid, profile, email, groups]`,
    policy `admins`, PKCE, redirect URIs console public/interne + loopback
    `http://127.0.0.1:8765/callback`) pour émettre les JWT `aud=artemis`.
    L'entrée cookie interne `${INTERNAL_DOMAIN}` d'Authelia permet le
    discovery `https://authelia.${INTERNAL_DOMAIN}` avec le bon issuer.
- Console web Hawtio (Artemis 2.57) :
  - **Rôles et fonctions d'administration** : `HAWTIO_ROLES='amq,admin,mqtt'`
    (profil Artemis patché depuis `ARTEMIS_HAWTIO_ROLES`) et
    `management.xml` autorise les rôles `amq,admin,mqtt` sur les MBeans
    `org.apache.activemq.artemis` (list/get/is/set/browse/count/*). Validé en
    runtime avec les comptes locaux `admin` et `mqtt` : création/suppression
    d'adresses et files, listes/browse, gestion des utilisateurs
    (`addUser`/`removeUser`), rechargement de configuration ; un rôle non
    autorisé (`viewer`) reste refusé (403).
  - La console reste protégée en amont par Caddy + Authelia `forward_auth`
    (groupe `admins`, MFA) et le port 8161 n'est pas publié sur l'hôte.
    Politique Jolokia restreinte aux domaines de la console (`ignore-scheme`
    car TLS terminé par Caddy).
  - **OIDC natif Hawtio non activé** : tenté avec Authelia 4.39, mais Hawtio
    4.7 (Nimbus) rejette les access tokens JWT RFC9068 d'Authelia à cause de
    l'en-tête `typ: at+jwt` (`JOSE header typ (type) at+jwt not allowed`) ;
    de plus les access tokens Authelia par défaut sont opaques. La console
    utilise donc les comptes locaux `admin`/`mqtt` (rôles complets via
    `management.xml`) et la protection Authelia en amont. Les claims
    `preferred_username`/`groups` sont réinjectés dans l'ID token Authelia via
    `claims_policies.directory_claims` (requis par Artemis 4.39+ pour MQTT et
    les autres clients OIDC).
- **Cluster 2 nœuds validé** : `config/artemis/broker-cluster.xml.tpl`
  (accepteur CORE `61616` interne à `homelab-net`, connecteurs statiques
  auto/peer, `cluster-connection` ON_DEMAND, `cluster-user`/`cluster-password`).
  Activer `ARTEMIS_CLUSTER_ENABLED=true` avec `ARTEMIS_NODE_NAME`,
  `ARTEMIS_NODE_HOST`, `ARTEMIS_PEER_HOST` distincts et le secret
  `artemis_cluster_password` partagé ; le mode par défaut reste mono-nœud.
  Test runtime réel à 2 conteneurs : bridge de cluster connecté et messages
  MQTT5 QoS2 publiés sur nœud 1 reçus sur abonné nœud 2 (et inversement).
  Le port CORE 61616 n'est pas publié sur l'hôte (trafic interne au bridge
  Podman homelab-net, comme le flux internal-tls→apps HTTP).
- Certificats step-ca émis par `cert_bootstrap.sh` (`artemis.home.lab`) et
  convertis en PKCS12 `server.p12` (`artemis_key_password`, 0600). Le
  renouvellement `cert_renew.py` régénère le PKCS12 après `step ca renew` puis
  recharge `artemis.service`.
- **Limite de sécurité constatée upstream** : OIDCLoginModule 2.57 ne rejette
  pas un JWT dont le claim `iss` diffère de l'URL provider si signature/JWKS,
  audience, exp et claims requis sont valides. Le provider reste fixé dans
  `login.config` et l'origine est authentifiée par HTTPS + `caCertificate`
  step-ca ; à surveiller lors des montées de version Artemis.
- Alertes : `OnFailure=arp-homelab-notify@%n.service` (Gotify) et healthcheck
  `/bin/bash -c 'exec 3<>/dev/tcp/127.0.0.1/8161'` sur le port console.

## Validation runtime des patterns

- step-ca : `scripts/step_ca_init.sh` copie le mot de passe CA dans
  `step-ca/secrets/password` (attendu par l'image officielle) ; le service
  démarre, `/health` répond, l'ACME émet les certificats.
- `cert_bootstrap.sh` émet PostgreSQL/LLDAP/Artemis/Silo avec le certificat
  root step-ca ; les certificats incluent la chaîne intermédiaire.
- Caddy (`internal-tls` et principal) utilise
  `/etc/arp-homelab/ca/step-ca-root.crt` (monté par le Quadlet, et non
  `/etc/caddy/step-ca-root.crt`), obtention ACME step-ca validée.
- PostgreSQL : `Exec=postgres -c config_file=/etc/postgresql/custom/postgresql.conf`
  et montage du script d'init dans `/docker-entrypoint-initdb.d` ; `ssl=on`,
  `hostssl` uniquement, `sslmode=verify-full` validé avec le bundle step-ca,
  création des rôles/bases vérifiée.
- LLDAP : `UID=0`/`GID=0` dans le conteneur rootless (le root du namespace
  correspond à l'utilisateur hôte `app`) pour rester propriétaire `app:app`,
  lire `server.key` 0600 et exposer LDAPS sur `LLDAP_LDAPS_PORT=636`
  (`LLDAP_LDAPS_OPTIONS__PORT`). Bind LDAPS `uid=admin,ou=people,...` validé.
- Authelia : secrets clients OIDC hachés en PBKDF2-SHA512 (fichiers `*_hash`
  montés dans Authelia, secrets en clair conservés uniquement pour les clients) ;
  `Entrypoint=/app/authelia` évite le `chown` root de l'entrypoint
  sur `/config` en lecture seule ; notifier fichiers dans le volume inscriptible
  `/var/lib/authelia` ; validation config, connexion PostgreSQL TLS, bind LDAP
  et endpoint OIDC discovery validés en runtime. Le cookie public
  `${PUBLIC_DOMAIN}` (SSO portail/applications) et le cookie interne
  `${INTERNAL_DOMAIN}` (issuer `https://authelia.${INTERNAL_DOMAIN}` pour
  Artemis) sont configurés ; un jeton RS256 signé avec la clé JWKS Authelia
  est accepté par OIDCLoginModule Artemis en TLS et WSS ; le flux authorization
  code + PKCE + TOTP réel Authelia est automatisé et accepté par Artemis MQTT
  QoS2. Le flux SSO multi-applications est validé par
  `tests/test_runtime_sso.py`.
- SELinux : les volumes partagés entre plusieurs conteneurs/scripts
  (racine step-ca, logs Caddy/CrowdSec, volume step-ca, certs directs)
  utilisent `:z`/`:ro,z` (label partagé) ; `:Z` sur un volume partagé
  relabellise et casse l'accès des autres conteneurs.
- Unités réseau : `quadlet/homelab-net.network` génère
  `homelab-net-network.service` (aligné sur les `Requires=` et l'ordre de
  démarrage) ; `homelab-data.network` génère `homelab-data-network.service`.
