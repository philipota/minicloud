# Administration MiniCloud

Ce guide couvre l'installation, le cycle de vie, l'exposition réseau
(DNS/ingress/TLS/ACME), l'identité, les secrets, les sauvegardes et le
diagnostic de MiniCloud.

## 1. Prérequis et permissions

- Linux avec **systemd** et **Podman** (`podman` dans le `PATH`, sans
  dépendance Quadlet ; version testée 6.2.1), avec **cgroups v2**, les
  namespaces utilisateur et `subuid`/`subgid` configurés pour le compte
  applicatif. Chaque charge (et base managée locale) est un **Podman pod
  rootless** écrit par MiniCloud dans une unité systemd utilisateur
  (`systemctl --user`), contenant le conteneur applicatif et le **sidecar MSI**
  jumeau (même namespace réseau, aucun port sidecar publié), avec des **Podman
  secrets** (`podman secret`).
- `minicloudctl system install` lancé **sans root** installe le service
  utilisateur `minicloudd.service` (`WantedBy=default.target`), active
  automatiquement `loginctl enable-linger <compte>` pour que le service et les
  pods démarrent sans session utilisateur ouverte, et utilise
  `--userns=keep-id`. Le mode rootful reste disponible uniquement comme
  compatibilité explicite ; les conteneurs par défaut sont rootless.
- Les répertoires d'état sont en `0700`, les fichiers sensibles (`secrets.key`,
  `bootstrap.json`, `setup.token`, `install.json`, clés TLS privées) en `0600`.
  En rootless, le state-dir et le préfixe d'installation doivent appartenir au
  compte applicatif (par exemple `~/.local/share/minicloud` et
  `~/.local/opt/minicloud`).
- Les fichiers générés par les conteneurs (volumes de données, fichiers montés,
  données des bases managées, sauvegardes/restaurations) appartiennent au compte
  Unix configurable **`app`** par défaut (`--app-user`/`--app-group`).
- Ports typiques en rootless : API `127.0.0.1:8443`, ingress interne HTTPS
  `127.0.0.1:18081`, edge Corvus publié sur des ports hauts (`8080/tcp` HTTP,
  `8443/tcp+udp` HTTPS par défaut, configurables via `--edge-http-port` /
  `--edge-https-port`, et `8883/tcp` pour le stream MQTT TLS public,
  configurable via `--edge-mqtt-tls-port`), admin/health uniquement sur
  `127.0.0.1:9443` et `127.0.0.1:9200`. Aucun port hôte `80` ou `443` n'est
  requis ; si le DNS est activé sur le port `53`, utilisez un port haut, un
  forwarder, ou une exception privilégiée explicite.
- **Terminaison TLS publique** : `--tls-termination corvus` (défaut) laisse
  Corvus terminer TLS, gérer ACME, le WAF, les rate limits, bans et en-têtes ;
  `--tls-termination minicloud` configure Corvus en passthrough TCP/TLS brut
  et confie à MiniCloud la gestion des certificats publics ACME et le routage
  L7 (avec perte des fonctions L7 Corvus et sans HTTP/3 UDP). Dans les deux
  modes, après terminaison publique, toutes les communications entre pods
  utilisent des certificats émis et renouvelés par la CA interne MiniCloud :
  HTTPS vérifié Corvus → ingress, TLS du bridge L4 intra-pod → sidecar cible
  pour MQTT, HTTPS ingress → sidecars internes, TLS natif pour les bases SQL.
  Seul le saut sidecar TLS → conteneur applicatif dans le même pod reste en
  clair sur loopback.
- Pour ACME : si l'hôte n'expose pas `80`/`443`, configurez un provider
  **DNS-01**, un certificat statique (`--tls-cert`/`--tls-key`) ou un terminateur
  TLS/NAT devant les ports hauts de Corvus.
- Ne placez jamais de secret dans Git, un fichier `terraform.tfvars.example`,
  une capture ou un ticket. Utilisez des variables d'environnement ou des
  fichiers `0600` hors dépôt.

### Base de données du control plane

La base du control plane est choisie à l'installation (`--database`) :
`sqlite`, `mariadb`, `postgresql`, `mariadb-external`, `postgresql-external`
ou `tidb-external`. Tous les modes utilisent l'ORM typé **Ent** (schémas Go,
`Schema.Create`) : aucun SQL brut n'est écrit dans le code applicatif.

| Mode | Fonctionnement | Portée |
| --- | --- | --- |
| `sqlite` | SQLite WAL local, partageable entre plusieurs processus MiniCloud du même hôte | mono-hôte, multi-processus local |
| `mariadb` / `postgresql` | base de travail locale entièrement gérée par le backend d'exécution (`local-systemd-podman` : unité systemd dédiée + Podman secrets, image épinglée, volume sous `state-dir`, port loopback dédié, identifiants générés, healthcheck) | mono-hôte |
| `mariadb-external` / `postgresql-external` | connexion à un serveur ou cluster existant par DSN ; **hors gestion** MiniCloud (aucun conteneur démarré/observé/supprimé) | base externe ; `minicloudd` reste mono-nœud |
| `tidb-external` | connexion à un cluster TiDB existant via le protocole MySQL ; **hors gestion** MiniCloud | base externe ; `minicloudd` reste mono-nœud |

Exemples :

```bash
# SQLite local multi-processus (défaut)
sudo minicloudctl system install --archive ... --database sqlite

# PostgreSQL managé localement par MiniCloud
sudo minicloudctl system install --archive ... --database postgresql

# PostgreSQL externe (DSN dans un fichier 0600)
sudo minicloudctl system install --archive ... --database postgresql-external \
  --database-dsn-file /etc/minicloud/postgres.dsn

# TiDB externe
sudo minicloudctl system install --archive ... --database tidb-external \
  --database-dsn-file /etc/minicloud/tidb.dsn
```

Le DSN externe n'est jamais écrit dans `bootstrap.json` ou `install.json` :
MiniCloud le conserve dans `<state-dir>/database.dsn` (`0600`) ou utilise
`MINICLOUD_DATABASE_URL`. Les bases locales managées utilisent
`<state-dir>/database.json` et des identifiants générés dans
`<state-dir>/database.credentials.json` (`0600`) ; leur unité systemd est
ordonnée avant `minicloudd.service`. La base de travail locale est gérée par le
backend d'exécution `local-systemd-podman` ; les modes `*-external` restent de
simples DSN hors gestion, jamais migrés lors d'un changement de plateforme.
Le mode k3s n'est pas supporté actuellement (voir le
[brouillon k3s](drafts/k3s-multinode.md)).

### Plateforme d'exécution

Le backend d'exécution est toujours **`local-systemd-podman`** (non configurable) :

- unités systemd générées par MiniCloud créant un **Podman pod** aux noms
  lisibles par l'ops : `minicloud-<type>-<tenant>-<service>-<instance>-<uid-court>`
  pour le conteneur applicatif, suffixe `-pod` pour le pod, `-msi` et `-tls`
  pour les sidecars, `.service` pour l'unité systemd (par exemple
  `minicloud-paas-homelab-postgresql-orders-0193f4c2-pod`). Les sidecars
  applicatifs optionnels partagent le réseau du pod (par exemple la base
  MariaDB interne de Sync-in). Podman secrets scopés par conteneur, volumes
  hôtes lisibles sous
  `<state-dir>/pods/<type>/<tenant>/<service>-<instance>-<uid-court>/volumes/...`
  et bundle de confiance interne monté en lecture seule. Les pods portent les
  labels `minicloud.resource`, `minicloud.role`, `minicloud.deployment`,
  `minicloud.tenant`, `minicloud.service.type`, `minicloud.service` et
  `minicloud.instance`. Les specs sans métadonnées de déploiement (base de
  contrôle locale) conservent le nom historique `minicloud-<uid>` ; les
  anciens déploiements `resources/<uid>` sont migrés au prochain `Ensure` vers
  le nouveau nom et le nouveau dossier, avec arrêt/suppression de l'ancienne
  unité et du pod précédents et conservation des volumes.

`MINICLOUD_SYSTEMD_DIR` surcharge le répertoire des unités générées pour les
tests ou environnements particuliers. Les réflexions sur un futur mode k3s
multi-nœuds sont conservées comme [brouillon non supporté](drafts/k3s-multinode.md).

> **Périmètre HA : mono-nœud.** MiniCloud exécute les workloads via systemd et
> Podman sur l'hôte local et son control plane est prévu pour un déploiement
> mono-nœud. Une panne de la machine arrête le control plane et ses workloads ;
> la continuité repose sur les redémarrages systemd, les sauvegardes, snapshots
> et rollbacks. Une vraie HA multi-nœuds nécessiterait un orchestrateur
> distribué (k3s/Kubernetes ou équivalent), du placement de workloads et un
> stockage partagé, ce qui est hors scope actuellement.

### Images OCI épinglées par digest SHA-256

Toutes les images de conteneurs utilisées ou déclarées dans MiniCloud doivent
être immuables : `registre/nom:tag@sha256:<64 caractères hexadécimaux>` (ou
`registre/nom@sha256:<64 hex>`). Les tags seuls, `latest`, les digests
malformés et les images sans digest sont refusés au niveau du runtime, de
l’admission des providers et du schéma JSON des ressources — y compris pour
une `container-app` personnalisée ou un override d’image dans une spec.

Les références par défaut sont centralisées dans `internal/images/images.go` et
couvrent PostgreSQL/MariaDB, Valkey, Memcached, ActiveMQ Artemis, MinIO,
Forgejo, Sync-in (`syncin/server:2.7.1`), wg-easy, LibreDB Studio, Caddy et
Corvus. Le détail des digests, les attestations et les SBOM sont documentés
dans [la chaîne d'approvisionnement](supply-chain/images.md). Un exemple
minimal pour une `container-app` :

```json
{"image":"docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d","port":80}
```

### Propriétaire des fichiers générés par les conteneurs

MiniCloud exécute les processus conteneur avec l'UID/GID du compte Unix
configuré (`--app-user`, `--app-group`, variables `MINICLOUD_APP_USER` /
`MINICLOUD_APP_GROUP`, champs `appUser`/`appGroup` de `bootstrap.json`). Par
défaut, à l'installation, ce compte est **`app`** (son groupe primaire si
`--app-group` est omis). Le compte est résolu au démarrage ; une erreur claire
est retournée s'il n'existe pas.

Cette règle couvre :
- les volumes lisibles `pods/<type>/<tenant>/<service>-<instance>-<uid-court>/volumes/...`
  (et l'ancien emplacement `resources/<uid>/data` lorsqu'il est encore
  présent), les fichiers montés en lecture seule et les secrets de conteneur,
  qui sont `chown`és vers le compte configuré avant le démarrage ;
- les bases managées MariaDB/PostgreSQL : le processus de base tourne avec ce
  compte et le volume `resources/control-plane-db-*/data` lui appartient ;
- les archives de sauvegarde Runtime et la restauration des volumes, qui
  réappliquent ce propriétaire.

Une seule exception est à connaître :

- **`container-app` avec `spec.User` explicite** : le processus utilise l'UID/GID
  demandé et peut créer des fichiers sous cet UID. Sans override (cas nominal
  et exemple homelab), il reste sur `app`.

**Corvus edge** tourne en pod rootless isolé : `--userns=keep-id` ramène le
compte applicatif et le volume `/data` sur `app:app`. En mode
`tls_termination = corvus`, Corvus conserve ses écouteurs internes 80/443 dans
le namespace réseau dédié du pod ; Podman les publie sur les ports hauts de
l'hôte (`--edge-http-port`, `--edge-https-port`). Le port interne `8883` est
publié sur `0.0.0.0:8883/tcp` (`--edge-mqtt-tls-port`, standard MQTT TLS) pour
les streams MQTT TLS (NAT externe `8883 → 8883` côté box). En mode
`tls_termination = minicloud`, Corvus n'expose plus ses écouteurs HTTP/HTTPS
internes 80/443 : des streams TCP bruts sont publiés sur les mêmes ports hôtes
`8080/8443/8883` et relayés vers les listeners publics loopback de MiniCloud
(`127.0.0.1:18080` HTTP, `18081` HTTPS, `18082` MQTT TLS) ; MiniCloud gère les
certificats publics ACME et termine TLS. Admin et health écoutent dans le pod
et ne sont publiés que sur le loopback hôte `127.0.0.1:9443` /
`127.0.0.1:9200`. Le réseau pasta est créé avec
`--map-host-loopback=169.254.1.2` pour que Corvus joigne l'ingress MiniCloud
sans exposer ce dernier. En mode `corvus`, l'ingress est servi en HTTPS avec
un certificat de la CA interne (`ingress.<internalDomain>`) et Corvus vérifie
ce certificat via `backend_tls` ; le stream MQTT termine TLS public dans
Corvus puis transmet en clair uniquement au bridge L4 du même pod
(`minicloud-sidecar tcp-tls`), qui reprend une session TLS CA interne vers le
sidecar TLS du broker. La racine reste en lecture seule, `cap_drop: ALL`,
`no-new-privileges` et tmpfs `/tmp` sont conservés ; `CAP_NET_BIND_SERVICE`
reste limité au user namespace rootless du pod pour lier ses ports internes
80/443 (aucun privilège sur les ports de l'hôte).

![Propriété des fichiers générés par les conteneurs : compte app, volumes hôtes, rootful, rootless, Corvus et override container-app](assets/diagrams/edge-ownership.svg)

Tous les conteneurs passent par **Podman** : chaque ressource et chaque base
managée possède une unité systemd `minicloud-<uid>.service` écrite par
MiniCloud (sans Quadlet ni script wrapper). L'unité crée le pod avec
`podman pod create --replace`, démarre les sidecars en `ExecStartPre` puis le
conteneur applicatif avec `podman run -d --pod ...`, et s'arrête via
`ExecStop=-podman pod stop --time 10 minicloud-<uid>-pod`,
`ExecStopPost=-podman pod rm -f minicloud-<uid>-pod`, `Restart=always`,
`RestartSec=2s` et `KillMode=mixed`. Les volumes sont montés depuis
`<state-dir>/resources/<uid>/data` (option SELinux `,Z` si active), et les
ports sont publiés sur `127.0.0.1` (ou sur les ports hauts configurés pour
l'edge Corvus). Le binaire partagé `minicloud-sidecar` est monté avec le label
SELinux partagé `,z` pour rester lisible par tous les pods ; les fichiers de
configuration et certificats propres à un pod gardent le label privé `,Z`.

Les variables non secrètes sont écrites dans
`<state-dir>/resources/<uid>/env` (`0600`) et transmises par `--env-file`.
Les valeurs secrètes ne sont jamais écrites dans l'unité, les arguments, les
logs ou le fichier `env`. Les **secrets env-only** (`SecretEnv`) restent des
Podman secrets montés en variable d'environnement, recréés au prochain
`Ensure` et non inclus dans les sauvegardes de volumes :
`--secret <nom>,type=env,target=<VAR>`. Les **secrets fichiers**
(`secrets[].path`) ne sont plus des Podman secrets `type=mount` : ils sont
projetés par le sidecar `secret-sync` du pod dans le volume partagé monté en
lecture seule sous `/run/minicloud/secrets/<chemin relatif>` (voir
[secret-projection.md](operations/secret-projection.md)). La rotation d'un
secret fichier `file-reload` ne redémarre pas le pod ; un secret
`container-restart` ou env-only planifie un unique restart après confirmation
de la projection. En rootless, le driver ajoute
automatiquement `CAP_NET_BIND_SERVICE` au user namespace du pod lorsqu'un
conteneur écoute un port interne < 1024 (par exemple Caddy sur 80) : cette
capacité reste confinée au namespace réseau du pod et n'accorde aucun accès
aux ports privilégiés de l'hôte. Par défaut, MiniCloud et son runtime
Podman tournent en rootless sous le compte configuré ; le driver ajoute
`--userns=keep-id:uid=<uid>,gid=<gid>` et `--user <appUid>:<appGid>` pour que
les fichiers du volume restent possédés par `app`. Les unités sont dans
`~/.config/systemd/user`, pilotées par `systemctl --user`, et le service
`minicloudd.service` comme ses pods survivent à la fermeture de session grâce
à `loginctl enable-linger <compte>` activé par l'installateur. Un `spec.User`
explicite dans une `container-app` reste prioritaire pour ce conteneur et peut
produire des fichiers possédés par cet UID.

Le compte n'est jamais écrit dans les secrets ; seuls les noms de compte sont
stockés dans `bootstrap.json` et `install.json`.

**Adaptations rootless des services applicatifs** (validées par le test réel
opt-in `MINICLOUD_TEST_ROOTLESS_SERVICES=1` sur Podman rootless) :

- **Sync-in / `storage/drive`** : l'entrypoint amont exige root (`PUID`/`PGID`)
  et une base MySQL/MariaDB. Le pod démarre donc le serveur Node direct sous
  l'UID applicatif, attend la base et applique les migrations, stocke les
  fichiers dans le volume `/app/data`, et embarque un sidecar MariaDB 11.4 dans
  le même namespace réseau (`127.0.0.1:3306`, volume `db`, secret
  `MARIADB_ROOT_PASSWORD`). Les secrets du sidecar sont scopés et ne sont pas
  montés dans le conteneur applicatif. La gestion des espaces, des
  administrateurs et de l'OIDC n'utilise plus d'outil `drive-admin` absent de
  l'image : le provider crée un compte de contrôle interne (`minicloud-internal`,
  mot de passe généré stocké comme secret Podman) puis pilote l'API HTTP
  officielle Sync-in (utilisateurs, espaces/quotas, listes de contrôle) derrière
  le terminateur TLS interne, avec CSRF et vérification 2FA pour les suppressions.
  La configuration OIDC (`SYNCIN_AUTH_PROVIDER=oidc`, issuer, client, secret,
  redirect URI et scopes) est rendue dans l'environnement Sync-in au démarrage.
- **Forgejo / `dev/git`** : le superviseur s6 de l'image refuse d'écrire ses
  verrous en non-root. Le conteneur démarre donc `gitea web` directement sous
  l'UID applicatif après création de l'arborescence `/data` et application des
  variables `FORGEJO__*` via `environment-to-ini` ; `HOME` pointe vers
  `/data/git`.
- **wg-easy / `network/vpn`** : l'image v15 est configurée avec `INIT_*` et
  `INSECURE=true` derrière le terminateur TLS du pod. Le conteneur reçoit
  `CAP_NET_ADMIN` limité au user namespace rootless du pod, un shim `wg-quick`
  retire son ré-appel `sudo`, et les règles `iptables`/`ip6tables` internes
  sont neutralisées car le namespace réseau rootless ne dispose pas de la table
  NAT legacy et Podman pasta assure le NAT de l'hôte. L'interface WireGuard est
  ainsi créée dans le namespace du pod sans privilège hôte. Le plan `small` a
  été porté à 250 mCPU / 256 Mo pour l'initialisation argon2 de wg-easy 15.

### Continuité et résilience mono-nœud

- Les unités systemd `minicloudd.service` et la base managée utilisent
  `Restart=always` et des contrôles de santé ; la base managée est démarrée et
  ordonnée avant `minicloudd`.
- En mode `sqlite`, le WAL local et les états partagés en base (sessions, flux
  OIDC/MFA, limiteurs, setup à usage unique, bail de leader) permettent à
  plusieurs processus MiniCloud du même hôte de coexister sans se marcher
  dessus ; un seul leader exécute le contrôleur.
- Les sauvegardes (`system backup`, `backup-repo`), snapshots pré-update et
  rollbacks utilisent le snapshot SQLite natif ou un export logique portable
  Ent pour les modes MariaDB/PostgreSQL/TiDB.
- Les bases externes peuvent apporter de la durabilité ou de la performance
  côté base, mais ne transforment pas MiniCloud en control plane multi-nœuds :
  les workloads, volumes locaux, DNS/ingress/ACME restent liés à l'hôte.

## 2. Construire une release

Le packaging est en Go (`minicloudctl release build`) et produit :

- `minicloud-<version>-linux-amd64.tar.gz` (ou `arm64`) contenant
  `bin/minicloudctl`, `bin/minicloudd`, `bin/minicloud-sidecar`,
  `bin/terraform-provider-minicloud`,
  `README.md` et `VERSION` ;
- `minicloud-SHA256SUMS` (plusieurs architectures fusionnées dans le même
  fichier).

```bash
# Depuis la racine du dépôt
(cd portal && npm ci && npm run check && npm run build)
go test ./... && go vet ./...
(cd provider-opentofu && go test ./... && go vet ./...)
go build -o /tmp/minicloudctl ./cmd/minicloudctl
/tmp/minicloudctl release build --version 0.1.0 --output dist --source-dir .
# Optionnel : deuxième architecture
/tmp/minicloudctl release build --version 0.1.0 --output dist --source-dir . \
  --os linux --arch arm64
cat dist/minicloud-SHA256SUMS
```

Les releases publiées utilisent le workflow GitHub
`.github/workflows/minicloud-release.yml` et le préfixe de tag
`minicloud-v<version>` (les anciens tags `v*` relèvent uniquement de l'archive legacy historique).
Les assets sont `minicloud-<version>-linux-<arch>.tar.gz` et
`minicloud-SHA256SUMS`.

![minicloudctl release build](screenshots/minicloud-cli-release-build.png)

## 3. Installer, mettre à jour et restaurer

Le CLI est installé sous `/opt/minicloud/current/bin/minicloudctl`. Les commandes
d'administration système ci-dessous utilisent `sudo /opt/minicloud/current/bin/minicloudctl` ;
vous pouvez aussi exporter `PATH="/opt/minicloud/current/bin:$PATH"` pour les
commandes utilisateur. `system provider install` n'a pas besoin de root sur une
installation par défaut (il lit le lien `current` et la release) ; sous `sudo`,
pensez à passer `--to` pour cibler le miroir de votre utilisateur.

### Installation

Deux sources possibles :

- GitHub Releases : `--github-repo owner/repo --version latest|VERSION` ;
- archive locale ou URL : `--archive PATH|URL` avec `--sha256 HEX` obligatoire
  pour une URL distante.

```bash
# Rootless recommandé : exécuter sans sudo avec le compte applicatif (app).
# Le service utilisateur et loginctl enable-linger sont installés automatiquement.
/tmp/minicloudctl system install \
  --github-repo philipota/minicloud --version latest \
  --listen 127.0.0.1:8443 --public-url https://cloud.example.test:8443 \
  --admin-email admin@example.test \
  --edge-http-port 8080 --edge-https-port 8443 \
  --acme-email admin@example.test --public-ip 203.0.113.10
```

Options importantes :

| Option | Effet |
| --- | --- |
| `--archive PATH\|URL`, `--sha256 HEX` | Source explicite ; SHA-256 vérifié avant extraction |
| `--github-repo OWNER/REPO`, `--version latest\|VERSION` | Sélection d'une release taguée `minicloud-v*` et vérification de `minicloud-SHA256SUMS` |
| `--rootless` | Force le service systemd utilisateur rootless (défaut hors root) et active `linger` |
| `--prefix DIR` | Préfixe d'installation (défaut `/opt/minicloud`, ou `~/.local/opt/minicloud` en rootless) |
| `--state-dir DIR` | État persistant (défaut `/var/lib/minicloud`, ou `~/.local/share/minicloud` en rootless) |
| `--edge-http-port PORT`, `--edge-https-port PORT`, `--edge-mqtt-tls-port PORT` | Ports hauts publiés par Corvus (défaut `8080`/`8443`/`8883`, jamais 80/443 en rootless) ; le stream MQTT TLS utilise `8883/tcp` par défaut |
| `--tls-termination corvus\|minicloud` | Point de terminaison TLS public : `corvus` (défaut, WAF/ACME/rate limits Corvus) ou `minicloud` (Corvus passthrough brut, MiniCloud gère les certificats publics ACME et le L7) |
| `--allow-platform-domain-overlap` | Opt-in administrateur : autorise une zone DNS tenant qui chevauche le hostname plateforme (ex. `ar-philipot.fr` contenant `minicloud.ar-philipot.fr`) ; les hôtes publics de la plateforme et leurs sous-domaines restent réservés |
| `--listen ADDR`, `--public-url URL` | Adresse API et URL publique portail/API |
| `--dns-listen ADDR`, `--public-ip IP` | Serveur DNS autoritaire (UDP+TCP) et IP publique statique des réponses dynamiques |
| `--internal-domain DOMAIN` | Domaine interne servi avec la CA interne (défaut `home.lab`) |
| `--public-ip-resolver URL` | URL HTTP(S) de découverte de l'IP publique dynamique (répétable) |
| `--ddns-interval SECONDS` | Période de rafraîchissement IP publique/DDNS (défaut 120 s) |
| `--ovh-dynhost-*`, `--ovh-api-*` | DDNS OVH DynHost ou API OVH (les secrets sont lus dans des fichiers `0600` ou variables d'environnement) |
| `--dns-providers-file FILE` | Fichier JSON des providers DNS/DDNS génériques (record providers, DynDNS2, RFC2136, etc.) |
| `--ingress-http ADDR`, `--ingress-https ADDR` | Écoute de l'ingress HTTP/HTTPS (en mode edge : HTTPS loopback interne `127.0.0.1:18081` en `corvus`, HTTP `18080` + HTTPS `18081` en `minicloud`) |
| `--acme-email EMAIL` | Contact ACME (Corvus en mode `corvus`, ingress/certmagic en mode `minicloud`) |
| `--tls-cert FILE`, `--tls-key FILE` | Certificat statique (prioritaire sur ACME si les deux sont fournis) |
| `--systemd-dir DIR` | Répertoire de l'unité (défaut `/etc/systemd/system`) |
| `--app-user USER`, `--app-group GROUP` | Compte Unix propriétaire des fichiers générés par les conteneurs (défaut `app`, groupe primaire par défaut) |
| `--no-systemd`, `--no-start`, `--dry-run` | Mode local/sans service, sans démarrage, ou simulation sans écriture |

Comportement transactionnel :

1. vérification du SHA-256 et extraction sécurisée (refus des chemins `..`,
   chemins absolus et liens symboliques) dans un répertoire temporaire ;
2. bascule atomique dans `releases/<version>` puis mise à jour des liens
   `current`/`previous` ;
3. bootstrap idempotent de l'état (`secrets.key`, base configurée par `--database`,
   `bootstrap.json`, `setup.token`) sans écraser les données existantes ;
4. écriture de `install.json` (`0600`), de l'unité systemd et démarrage ;
5. healthcheck `GET /healthz` ; en cas d'échec, retour à l'installation
   précédente (liens, configuration, unité, redémarrage) et erreur non nulle.

Le premier bootstrap affiche `setupToken` et `setupUrl` (jamais stockés dans
`install.json` ni réaffichés par `status`).

![minicloudctl system status](screenshots/minicloud-cli-system-status.png)

### Statut, mise à jour et rollback

```bash
sudo /opt/minicloud/current/bin/minicloudctl system status
sudo /opt/minicloud/current/bin/minicloudctl system status --json

sudo /opt/minicloud/current/bin/minicloudctl system update --github-repo philipota/minicloud --version latest
sudo /opt/minicloud/current/bin/minicloudctl system update --archive /tmp/minicloud-0.2.0-linux-amd64.tar.gz

sudo /opt/minicloud/current/bin/minicloudctl system rollback                 # échange current/previous
sudo /opt/minicloud/current/bin/minicloudctl system rollback --restore-state --yes  # restaure le snapshot pré-update correspondant
```

`update` :

- refuse de réinstaller la version courante ;
- arrête le service (sauf `--no-start` ou installation `--no-systemd`) ;
- crée un snapshot cohérent dans
  `<state-dir>/backups/pre-update-<horodatage>-<ancienne>-<nouvelle>.db`
  (SQLite) ou `.json` (export logique des autres bases), en `0700`/`0600` ;
- bascule `current`/`previous`, écrit `install.json`, redémarre et vérifie
  `/healthz` ;
- en cas d'échec du démarrage ou du healthcheck : arrête la candidate, remet
  les liens, `install.json` et l'état depuis le snapshot, redémarre l'ancienne
  version et retourne une erreur non nulle ;
- conserve les 5 derniers snapshots.

`rollback` échange `current` et `previous` et revérifie le service. L'option
`--restore-state` restaure le snapshot pré-update (SQLite ou logique) qui correspond à la
transition `previous → current` (par exemple `1.0 → 2.0` lors d'un retour de
`2.0` vers `1.0`) et exige `--yes`.
Sur une base externe, une restauration destructive (`system restore`,
`backup-repo restore`, `system rollback --restore-state`) doit être planifiée
comme une opération de maintenance ; le rollback automatique d'une mise à jour
ne restaure jamais une base externe. Un snapshot de sécurité de l'état courant
est pris dans `<state-dir>/backups/safety/` après l'arrêt du service, avant
l'écrasement ; il n'apparaît pas dans la liste des snapshots pré-update et un
échec de démarrage restaure l'état précédent.

### Installer le provider OpenTofu

```bash
/opt/minicloud/current/bin/minicloudctl system provider install \
  --prefix /opt/minicloud \
  --to ~/.local/share/opentofu/plugins \
  --tfrc ~/.config/opentofu/minicloud.tfrc
# Variante explicite : --from-version 0.2.0
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
```

La commande copie `terraform-provider-minicloud` depuis la release courante
(résolue par le lien `current`, ou depuis `--from-version VERSION`) sans lire
`install.json`, dans l'arborescence miroir
`registry.opentofu.org/minicloud/minicloud/<version>/<os>_<arch>/` et génère un
`tfrc` `filesystem_mirror` limité à ce provider.

### Cycle de vie hôte déclaratif (provider)

Le provider peut piloter l'hôte via `host.transport = "local"` ou `"ssh"`
(root-capable, sans `sudo` implicite, vérification stricte `known_hosts_file`).
`minicloud_host_installation` installe/mette à jour/rollback le service et
réconcilie `service_state` ; `minicloud_host_setup` écrit les credentials du
provider en `0600` dans `<state_dir>/provider-credentials.json` et
`minicloud_host_backup_repo`/`snapshot`/`restore` gèrent le dépôt de
sauvegardes. `prefix`, `state_dir`, `database_mode` et `database_dsn_file` sont immuables
(`ForceNew`) ; les options d'écoute,
d'exposition TLS, `systemd`, `service_state` et seuils ACME/ingress sont
modifiables avec redémarrage transactionnel et rollback. Les artefacts de
sauvegardes hôte sont conservés à la destruction par défaut ; leur suppression
exige `remove_on_destroy` ou `delete_on_destroy`. Voir
[Utilisation](usage.md#5-provider-opentofu) pour le catalogue complet.

## 4. Configuration de `minicloudd`

`minicloudd --state-dir DIR` lit `DIR/bootstrap.json` (écrit par bootstrap/install)
et n'utilise plus de port codé en dur :

```json
{
  "listenAddr": "127.0.0.1:8443",
  "stateDir": "/var/lib/minicloud",
  "publicUrl": "https://cloud.example.test",
  "dnsListen": "0.0.0.0:53",
  "ingressHttpListen": "0.0.0.0:80",
  "ingressHttpsListen": "0.0.0.0:443",
  "acmeEmail": "admin@example.test",
  "tlsCertFile": "",
  "tlsKeyFile": "",
  "publicIp": "203.0.113.10",
  "internalDomain": "home.lab",
  "publicIpResolvers": ["https://ip.example.test/"],
  "ddnsIntervalSeconds": 120,
  "ovhDynHostHostname": "",
  "ovhDynHostLogin": "",
  "ovhDynHostPasswordFile": "",
  "databaseMode": "sqlite",
  "databaseDsnFile": "",
  "appUser": "app",
  "appGroup": "app"
}
```

Ici aussi `bootstrap.json` est en `0600` et ne contient aucun secret. Les
overrides d'environnement documentés restent disponibles :
`MINICLOUD_DNS_ADDR` (prioritaire sur `dnsListen`), `MINICLOUD_STATE_DIR`,
`MINICLOUD_SYSTEMD_DIR`, `MINICLOUD_CA_FILE`,
`MINICLOUD_DATABASE_URL` (externe), `MINICLOUD_MASTER_KEY_FILE`,
`MINICLOUD_APP_USER` et `MINICLOUD_APP_GROUP`.

Au démarrage, `minicloudd` lance :

- l'API et le portail sur `listenAddr` ;
- le contrôleur d'auto-administration en arrière-plan ;
- le DNS autoritaire si `dnsListen` est défini ;
- l'ingress HTTP/HTTPS si l'un des deux listeners est défini, avec
  synchronisation des routes toutes les 10 secondes et au démarrage.

### DNS autoritaire et résolution dynamique

- Les zones sont des ressources `network/dns-zone` (champ `spec.domain`). Les
  enregistrements explicites stockés dans les sorties `records` restent
  **prioritaires**.
- Pour une requête `A`/`AAAA` sans enregistrement explicite, le serveur répond
  avec `publicIp` si un hôte public (`spec.exposure: "public"`, `spec.host`
  FQDN) d'une ressource correspond exactement au nom demandé dans une zone
  gérée.
- Un nom hors des zones gérées reçoit `NXDOMAIN` ; un nom dans une zone mais
  sans enregistrement ni hôte public ne reçoit pas de réponse dynamique.
- Le serveur écoute en UDP et TCP sur `dnsListen` (`:53` par défaut si vide).
- L'IP publique dynamique est résolue périodiquement (`publicIpResolvers` ou
  `MINICLOUD_PUBLIC_IP_RESOLVERS`), mise à jour dans le handler DNS sans
  redémarrage, puis publiée vers les providers configurés ; l'état est
  persisté dans `<state-dir>/ddns.json` (`0600`, sans secret).
- **Providers DNS/DDNS génériques** : en plus des champs OVH historiques, une
  liste `dnsProviders` dans `bootstrap.json` ou un fichier JSON
  (`dnsProvidersFile` / `--dns-providers-file` / `MINICLOUD_DNS_PROVIDERS_FILE`)
  décrit des instances `{name, provider, zone, hostname, endpoint, ttl,
  options, secretFiles, secretEnv, updateIp, dns01}` (voir
  `examples/homelab/bootstrap/dns-providers.json.example`). Providers natifs :
  - enregistrements + DNS-01 + DDNS A/AAAA : `ovh`, `cloudflare`, `hetzner`,
    `desec`, `digitalocean`, `rfc2136` (mise à jour dynamique TSIG
    HMAC-SHA1/224/256/384/512, compatible BIND/Technitium/PowerDNS/YunoHost) ;
  - DDNS HTTP : `ovh-dynhost`, `dyndns2` générique (`queryTemplate`,
    Basic Auth/token) et presets `duckdns`, `dynv6`, `dynu`, `noip`, `freedns`.
  Les secrets sont toujours lus depuis des fichiers `0600` ou variables
  d'environnement (`secretFiles`/`secretEnv`), jamais écrits dans
  `bootstrap.json`. `GET /api/v1/dns/providers` expose le catalogue et les
  options attendues (façon nginx-proxy-manager).

### Ingress, TLS et ACME

- Un reverse proxy Go expose les ressources publiques qui déclarent
  `spec.exposure: "public"`, un `spec.host` valide et une sortie `port`
  (l'hôte cible par défaut est `127.0.0.1`, surchargeable par la sortie
  `host`). Les routes critiques sont ajoutées, remplacées ou supprimées à
  chaque synchronisation.
- Si `ingressHttpsListen` et `acmeEmail` sont définis **sans** certificat
  statique, certmagic gère ACME (Let's Encrypt, renouvellement automatique,
  stockage persistant dans `<state-dir>/certmagic/`, challenges HTTP-01 et
  TLS-ALPN-01). Les nouveaux hôtes sont ajoutés dynamiquement via
  `ManageAsync`, y compris quand aucun hôte n'était connu au démarrage.
- Si `tlsCertFile` et `tlsKeyFile` sont fournis, le certificat statique est
  utilisé et ACME est désactivé.
- Si `ingressHttpsListen` est défini sans ACME ni certificat statique ni PKI
  interne, l'ingress refuse de démarrer avec une erreur explicite.
- Une route dont l'hôte appartient à `internalDomain` (défaut `home.lab`)
  reçoit systématiquement un certificat de la CA interne (`<state-dir>/pki`),
  renouvelé automatiquement et jamais envoyé à Let's Encrypt. Les charges
  reçoivent le bundle de confiance interne
  (`/etc/minicloud/ca/trust-bundle.pem`) et les variables `SSL_CERT_FILE`,
  `REQUESTS_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS`, `PGSSLROOTCERT`,
  `CURL_CA_BUNDLE`. La base PostgreSQL managée et les ressources
  `sql/postgresql` utilisent TLS avec `sslmode=verify-full` et `hostssl`
  uniquement.
- Le handler `/healthz` de l'ingress répond toujours `{"status":"ok"}` et ne
  proxifie pas.
- Pour un déploiement public, ouvrez les ports nécessaires au niveau du
  pare-feu et assurez-vous que les hôtes des ressources publiques sont résolus
  (DNS MiniCloud ou zone externe) vers `publicIp`/l'ingress.
- Si un ou plusieurs providers `dns01: true` sont configurés (OVH, Cloudflare,
  Hetzner, deSEC, DigitalOcean, RFC2136, etc.), certmagic utilise leur solveur
  **DNS-01** (`_acme-challenge` TXT + propagation, routage par zone la plus
  longue) pour les certificats publics, y compris les wildcards. Sinon
  HTTP-01/TLS-ALPN-01.
- `minicloud_user_assigned_identity` / `minicloud_federated_identity_credential`
  et `user_assigned_identities` sur `minicloud_resource_identity` permettent
  les identités user-assigned et la fédération OIDC ; **un pod peut porter son
  identité système et plusieurs identités user-assigned simultanément** (modèle
  Azure), le sidecar accepte les sélecteurs `client_id`/`object_id`/
  `msi_res_id` pour chaque identité ; sans sélecteur, l'identité par défaut
  est l'identité système si elle est activée, sinon l'unique identité
  user-assigned si elle est seule (comme Azure). Les rôles `owner` ou contenant `rbac/manage`,
  `providers/manage`, `serviceprincipals/manage` ou `settings/manage` sont
  refusés pour les identités managées (moindre privilège).

### Edge public Corvus (phase 1, automatique)

Lorsque `edgeEnabled` est actif (valeur par défaut des nouvelles installations
`minicloudctl system install` et du provider OpenTofu), MiniCloud déploie et
administre automatiquement le gateway open source **Corvus**
(`ghcr.io/corvus-gateway/gateway:1.12.2@sha256:84d97daad8759dbeca34e343d501f727b20b6ed4c04cbe830720389c8a347550`,
tag lisible + digest OCI épinglés) comme unique point d'entrée public :

![Architecture de l’edge public Corvus : Internet, Corvus, ingress loopback, control plane, ressources tenants et Caddy](assets/diagrams/edge-architecture.svg)

- **Aucune opération manuelle** : le job `edge-bootstrap` génère le setup token,
  le mot de passe admin et le token API `cvs_…` (stockés chiffrés dans le
  KeyVault interne), démarre Corvus durci en **pod rootless isolé** (compte
  applicatif configuré `app` par défaut via `keep-id`, racine en lecture seule,
  `cap_drop: ALL` avec `CAP_NET_BIND_SERVICE` limité au namespace du pod pour
  ses ports internes, `no-new-privileges`, tmpfs `/tmp`
  contenant le secret de setup, volume `/data` persistant ; ports internes
  80/443 publiés sur les ports hauts de l'hôte `8080`/`8443` par défaut, admin
  et health publiés uniquement sur le loopback hôte), exécute `POST /api/setup`
  puis crée le token API.
- **Synchronisation continue** : `edge-sync` dérive l'état désiré des ressources
  `exposure: "public"` de tous les tenants (hôte + port uniquement, upstream
  toujours l'ingress interne MiniCloud), vérifie l'unicité globale des hôtes et
  la possession du domaine via les ressources `network/dns-zone` du tenant,
  pousse les hôtes, politiques et exceptions via l'API REST, déploie via
  `/api/deployments` et **rollback automatiquement** vers le dernier déploiement
  actif en cas de configuration invalide. Un contact ACME valide est dérivé
  automatiquement de `adminEmail`/`edgeAdminEmail` si `acmeEmail` est vide.
  `edge-health` publie l'état (version, bans, certificats, erreurs upstream,
  métriques, configuration requise, dernier sync réussi/échoué) dans
  `edge/status`, agrégé par `/api/v1/health`, `/api/v1/health/details` et
  `/metrics`.
- **Ingress interne** : en mode edge `corvus`, `ingressHttpListen` est vidé et
  `ingressHttpsListen` est normalisé sur `127.0.0.1:18081` (ou un loopback
  explicite sûr) ; l'ingress présente un certificat CA MiniCloud pour
  `ingress.<internalDomain>` et Corvus le vérifie en HTTPS (`backend_tls`).
  En mode edge `minicloud`, l'ingress écoute en HTTPS sur `127.0.0.1:18081`
  (terminaison TLS publique ACME) et en HTTP sur `127.0.0.1:18080` (redirection
  et challenge ACME HTTP-01) derrière les streams passthrough Corvus ; il
  termine aussi MQTT TLS sur `127.0.0.1:18082` avant de reprendre une session
  TLS CA MiniCloud vers le sidecar Artemis. L'ingress déclare le proxy edge de
  confiance, propage l'IP client réelle (`X-Forwarded-For`, `X-Real-IP`) et
  `X-Request-ID` vers les services et les événements d'audit, et rejette les
  en-têtes falsifiés des clients directs. Les plages internes/loopback sont
  exemptées d'autoban Corvus.
- **Profils de sécurité** (`browser`, `api`, `service`, `upload`, `streaming`,
  `static`) : TLS forcé, WAF et rate limits sont des planchers plateforme non
  désactivables. `messaging/broker` utilise par défaut le profil `streaming`
  pour MQTT over WebSocket TLS. Les exceptions de contournement explicites (API/CLI/OIDC,
  health/métriques, webhooks, uploads/streams, challenge navigateur) sont
  générées par MiniCloud, jamais configurées manuellement dans Corvus. Un tenant
  peut choisir un profil et des réglages dans les limites autorisées via
  `spec.edge` d'une ressource publique : `profile`, `rateLimitPerMinute`,
  `maxUploadMb` et `exceptions` WAF (`category` et `path` obligatoires, chemin
  absolu ciblé ; aucune exception à l'échelle de l'hôte). Les ressources
  publiques invalides sont refusées à l'admission (hôte requis, domaine possédé
  par un `network/dns-zone` du tenant, hôte public et sous-domaines réservés,
  `internalDomain` et sous-domaines réservés, zones DNS parentes ou chevauchant
  le domaine public/interne de la plateforme interdites, chevauchement de zones
  inter-tenants interdit) et les éventuelles ressources
  legacy invalides sont quarantinées sans bloquer la réconciliation des routes
  valides.
- **Options d'installation** : `--no-edge` / `edge_enabled = false` désactivent
  explicitement l'edge (déconseillé) et restaurent les anciens listeners
  publics (`0.0.0.0:80`/`443` par défaut) pour le rollback d'exploitation ;
  `--edge-image`, `--edge-trusted-proxy` (répétable, proxies amont de confiance
  devant Corvus), `--edge-admin-email`, `--edge-mqtt-tls-port` et
  `--tls-termination` sont exposés par `minicloudctl` et
  `minicloud_host_installation`. Une mise à niveau sans `--no-edge` migre
  automatiquement une ancienne configuration d'ingress public derrière Corvus.
- **Streams TCP publics (MQTT TLS)** : une ressource `messaging/broker`
  publique (`exposure: "public"`, `host` défini) expose un stream TCP Corvus
  sur le port conteneur `8883`, publié sur le port hôte non privilégié
  `8883/tcp` par défaut (`--edge-mqtt-tls-port`). En mode `corvus`, le stream
  termine TLS avec le certificat ACME de l'hôte puis relaie en clair seulement
  au bridge L4 du pod Corvus, qui ouvre une session TLS CA MiniCloud vers le
  sidecar TLS Artemis (nom interne du broker) ; tant que le certificat n'est
  pas `valid`, `edge-sync` diffère la création du stream sans échouer. En mode
  `minicloud`, le stream est un passthrough TCP/TLS brut vers le listener
  MiniCloud `127.0.0.1:18082`, qui termine le certificat public ACME (même
  certmagic que WSS) puis reprend une session TLS CA MiniCloud vers Artemis.
  Le même hôte sert MQTT over WebSocket TLS via le proxy HTTP (profil
  `streaming`, chemin `/mqtt`), routé par l'ingress vers le sidecar TLS
  interne. Artemis n'expose plus de port MQTT clair. L'ingress fait confiance à
  la PKI interne pour ses upstreams HTTPS et les certificats internes sont
  renouvelés automatiquement par la CA MiniCloud.
  Si `spec.consoleHost` est défini et diffère de `spec.host` (exemple
  `broker.<domain>`), l'ingress et l'edge génèrent une route publique dédiée
  pour la console Artemis (`/console` vers le port console 8161) tout en
  conservant `host` sur le port MQTT WSS ; le service plateforme **MiniCloud
  Message Broker** résout son endpoint `https://broker.<domain>` depuis la
  ressource `messaging/broker` du tenant. Sans `consoleHost`, `host` reste sur
  le port MQTT (WSS préservé) et la console n'est pas publiée. Sans ressource
  exploitable, le service est indisponible et aucun compte console n'est
  provisionné.
- **Sauvegarde/rollback** : le volume `/data` de Corvus est persistant ; les
  versions de configuration Corvus restent disponibles pour rollback.
- **Durcissement S2 — ingress interne** : `ReadHeaderTimeout` 10 s,
  `IdleTimeout` 2 min, en-têtes limités à 1 MiB, corps limité à 512 MiB
  (`MaxBytesReader`, réponse 413), transport amont avec
  `ResponseHeaderTimeout` 60 s, `IdleConnTimeout` 90 s et connexions keep-alive
  bornées. Les deadlines globales restent bornées (`ReadTimeout` 5 min,
  `WriteTimeout` 10 min) et sont ajustées par profil de route : `static` 2 min,
  `browser`/`api` 5 min, `service` 10 min, `upload` 30 min en lecture et 10 min
  en écriture, `streaming` sans deadline (limité par le timeout amont Corvus de
  3600 s) ; les upgrades WebSocket effacent aussi les deadlines. Une valeur
  explicite `ReadTimeout`/`WriteTimeout` dans `ingress.Config` remplace les
  profils. Les routes dérivent le même profil par défaut que Corvus
  (`web/static` → `static`, `dev/git` → `service`, etc.).
- **Durcissement S2 — métriques et alerting** : `/metrics` expose les jauges
  `minicloud_edge_available`, `minicloud_edge_setup_required`,
  `minicloud_edge_gateway_up`, `minicloud_edge_redis_up`,
  `minicloud_edge_sync_failed`, `minicloud_edge_bans`,
  `minicloud_edge_upstream_errors`, `minicloud_edge_certificates`,
  `minicloud_edge_certificate_errors` et le timestamp de santé **uniquement**
  pour un scrape direct depuis la boucle locale (`127.0.0.1`/`::1`), sans
  en-tête de proxy (`Forwarded`, `X-Forwarded-*`, `X-Real-IP`) et avec la
  permission `settings/manage`. Les requêtes qui traversent Corvus ou l'ingress
  (donc porteuses d'en-têtes de forwarding) ne reçoivent jamais ces jauges
  plateforme. Les tentatives santé/sync sont horodatées dans `edge/activity` ;
  `edge/status` et `edge/sync` ne sont réécrits que sur changement d'état réel
  (pas de réécriture ni d'audit à chaque tick). Si le réglage
  `notifications` est activé avec une URL webhook HTTP(S), `edge-health` envoie
  une alerte JSON sans secret lors du passage en indisponible/dégradé (avec
  cooldown de 30 min) et une notification de rétablissement ; l'état est
  persisté dans `edge/alerts`.
- **Durcissement S2 — sauvegarde chiffrée Corvus** : le job `edge-backup`
  (24 h, scope `platform`) exporte `/data` via l'API admin Corvus, vérifie que
  l'archive gzip/tar contient un `manifest.json` valide (taille maximale 256 MiB,
  troncature refusée), la chiffre en AES-256-GCM avec une clé dédiée provisionnée
  au bootstrap dans le KeyVault interne (`secret://edge/corvus/backup-key`,
  en-tête `MCE1`), l'écrit en `0600` sous
  `<state-dir>/edge/backups/corvus-*.mcbackup` et applique une rétention de 7
  fichiers. Si la clé disparaît alors que des archives existent, le bootstrap et
  la sauvegarde échouent explicitement sans écraser ni rendre orphelines les
  archives existantes. `RestoreBackupFile` déchiffre une archive locale, vérifie
  son format, l'envoie via `/api/backup/restore` + confirmation puis redémarre le
  runtime pour que Corvus l'applique. L'opérateur dispose de la commande gardée
  `minicloudctl system edge-restore --state-dir DIR --file FILE --yes`
  (confirmation obligatoire, chemin limité à `<state-dir>/edge/backups`, audit
  `edge.restore`).

![Sauvegarde chiffrée et restauration opérateur de Corvus : export, validation, chiffrement MCE1, stockage et commande edge-restore](assets/diagrams/edge-backup-restore.svg)
- **Rollback de migration edge** : lors d'une installation/mise à jour avec
  edge actif, l'installateur attend que `edge/status` et `edge/sync` confirment
  un runtime sain et une synchronisation réussie
  (`MINICLOUD_EDGE_READY_TIMEOUT`, 2 min par défaut) ; en cas d'échec, le
  rollback transactionnel restaure `install.json`, `bootstrap.json` et l'ancien
  service avec les listeners ingress publics précédents. Les déploiements
  rootless Podman refusent explicitement les ports hôtes privilégiés ; Corvus
  n'en utilise aucun (ports publics hauts + admin/health en loopback) et le
  volume `/data` reste possédé par `app` via `keep-id`.

![Cycle de vie edge : installation, invalidation readiness, bootstrap/sync/health, décision et rollback transactionnel](assets/diagrams/edge-lifecycle.svg)
- **Chaîne d'approvisionnement** : toutes les images par défaut (Corvus, Caddy,
  PostgreSQL, MariaDB, Valkey, Memcached, Artemis, MinIO, Sync-in, Forgejo,
  wg-easy, LibreDB Studio) sont épinglées par tag lisible + digest SHA-256 dans
  `internal/images/images.go` ; toute image sans digest est refusée. Corvus et
  Caddy disposent en plus de SBOM CycloneDX versionnées dans
  `docs/supply-chain/` et la procédure de mise à jour/validation est documentée
  dans `docs/supply-chain/images.md` (OpenResty `1.31.9.1`/nginx `1.31.9`
  embarqués dans Corvus `1.12.2`, Caddy `2.10.2` pour les sites statiques).
- **Jetgate reporté (décision 2026-12-28)** : le POC Jetgate isolé est
  abandonné pour le moment. Jetgate n'est ni déployé, ni généré, ni branché dans
  `EdgeChain` ou les jobs de production ; seul l'adaptateur réservé fail-closed
  demeure dans le code pour la future phase S3.

## 5. Premier démarrage et administration

L'installation initiale affiche `setupToken`. Échangez-le une seule fois :

```bash
curl -sS -X POST http://127.0.0.1:8443/api/v1/setup \
  -H 'Content-Type: application/json' \
  -d '{
    "token": "<setupToken>",
    "tenant": "acme",
    "adminSubject": "admin",
    "adminEmail": "admin@example.test"
  }'
```

La réponse crée le tenant, sa souscription `default`, les clients système
`minicloud-portal`/`minicloud-cli`, l'utilisateur administrateur `owner` et un
service principal `bootstrap-admin` `owner`. Le `clientSecret` du service
principal n'est affiché qu'à cette occasion : conservez-le dans un gestionnaire
de secrets ou un fichier `0600` hors dépôt. Le endpoint `/api/v1/setup` est
ensuite désactivé.

Ensuite :

```bash
minicloudctl login --server https://cloud.example.test --tenant acme \
  --service-principal --client-id <clientId> --profile admin
# Le secret peut être fourni via MINICLOUD_CLIENT_SECRET pour éviter l'historique shell.
export MINICLOUD_CLIENT_SECRET='<clientSecret>'
minicloudctl login --server https://cloud.example.test --tenant acme \
  --service-principal --client-id <clientId> --profile admin
```

Le login navigateur PKCE est également disponible sans
`--service-principal` (client public intégré `minicloud-cli`). Les profils
sont stockés dans `$MINICLOUD_CONFIG` ou `~/.config/minicloud/config.json`
(`0700`/`0600`).

### Identité, groupes, rôles et applications

- **Utilisateurs** : `minicloudctl identity user list|create|password|update|delete`.
- **Groupes** : `identity group create/list/delete`, `identity group members
  add/list/remove`.
- **Rôles personnalisés** : `minicloudctl role list|create|delete` avec des
  permissions validées (`resources/read`, `resources/write`,
  `resources/action`, `secrets/reveal`, `rbac/manage`, `audit/read`, …).
- **Attributions RBAC** : `minicloudctl identity role-assignment
  list|create|delete` sur les portées `tenant`, `project`, `resource_group`,
  `resource` ; les groupes héritent les attributions de leurs membres et les
  claims OIDC `groups` alimentent les groupes locaux. **Le groupe est la seule
  unité d'affectation** : `admins` reçoit le rôle `owner` (toutes permissions,
  admin global) et un rôle applicatif `admin` sur chaque application intégrée ;
  `users` ne porte aucun accès partagé par défaut ; utilisez des groupes dédiés
  (`chat-users`, `meet-users`, `drive-users`, `git-users`, `notify-users`,
  `vpn-users`, `dbstudio-users`, `broker-users`). Les actions `shared/chat/admin`
  et `shared/broker/admin` ne sont pas accordées aux rôles intégrés
  `contributor`/`operator`/`reader`.
- **Applications OIDC/OAuth** : `identity application create/list/show/delete/
  rotate-secret`, rôles applicatifs via `identity application role
  list|add|delete`, mappings groupe → rôle via `identity application mapping
  list|add|delete`. Les scopes sont validés et les rôles résolus sont émis dans
  le claim `roles`. Une application peut déclarer `requiredPermission` (ex.
  `shared/drive/use`, `shared/git/use`, `shared/notify/use`) : `/identity/{tenant}/v1/authorize`
  refuse alors `access_denied` pour un utilisateur qui ne possède plus la
  permission, y compris sur URL directe ; changer `requiredPermission` révoque
  les refresh tokens existants. Les applications sans permission requise
  restent inchangées et `owner`/admins passent.
- **Service principals et identités managées** : `identity service-principal`
  et `identity managed-identity list` ; une identité managée s'attache à une
  ressource et reçoit des jetons courts sans secret utilisateur.
- **Portail** : espace utilisateur, ressources, organisation, identité,
  services et activité sur `/`. Captures : `docs/screenshots/minicloud-*.png`.
  Le sélecteur **Thème** propose `Sombre`, `Clair` et `Auto` (défaut `Sombre`) ;
  la préférence est persistée dans `localStorage["minicloud.theme"]` et
  appliquée avant le rendu par `/theme-init.js` (CSP-safe), sans flash au
  chargement. Les boutons d'accès aux services utilisent partout le libellé
  `Ouvrir MiniCloud <service>` ; `Ouvrir MiniCloud Meet` ouvre ou focalise
  l'écran des réunions `/platform/services?service=meet`, et `Ouvrir MiniCloud
  Chat` / `Ouvrir MiniCloud Message Broker` ouvrent ou focalisent leurs panneaux
  simples `/platform/services?service=chat|broker`. Les panneaux simples Chat et
  Broker exposent compte, endpoints, copies/QR pertinents (jamais de QR pour les
  mots de passe/jetons par défaut) et un guide « Comment l'utiliser / me
  connecter » ; les liens **Administration Snikket** (arrivée directe sur
  `/admin/`) et **Administration Artemis** ne sont rendus et autorisés côté
  serveur que pour les admins
  (`shared/chat/admin`, `shared/broker/admin` ou rôle applicatif admin).
  L'écran **Coffres & clés** (`/vault`) est l'unique liste des KeyVaults
  plateforme/ressources/internes ; l'éditeur de thème clair/sombre s'applique
  aussi au Plan logique (tokens sémantiques `--arch-*`).
### MFA TOTP, codes de récupération et révocation des sessions

MiniCloud Identity prend en charge la MFA TOTP pour les utilisateurs locaux :

```bash
# En tant qu'utilisateur connecté
minicloudctl identity mfa status
minicloudctl identity mfa setup                 # secret + otpauth:// (chiffré en base)
minicloudctl identity mfa confirm 123456        # active MFA, affiche les codes de récupération une fois
minicloudctl identity mfa recovery regenerate --code 654321
minicloudctl identity mfa disable --password-stdin
# Réinitialisation par un administrateur
minicloudctl identity mfa reset <uid> --yes
```

- Le secret TOTP est chiffré dans le stockage de secrets MiniCloud et n'a
  **aucune date d'expiration**. Les codes de récupération (10, à usage unique)
  sont hachés et n'expirent pas non plus.
- Chaque code TOTP est lié à un pas de temps et ne peut pas être rejoué ; les
  codes de récupération sont consommés à l'usage.
- La connexion MiniCloud Identity passe par une seconde étape (`mfa_challenge`)
  après le mot de passe ; le portail et les applications OIDC utilisent ce même
  flux.
- Un changement de mot de passe, une désactivation ou une réinitialisation MFA
  fait tourner le `security_stamp` du principal : les sessions web existantes
  sont immédiatement invalidées. Une limitation anti-bruteforce (5 échecs par
  identifiant et par fenêtre de 5 minutes, remise à zéro après succès) protège
  le login mot de passe ; le défi MFA est limité à 5 tentatives. Le service
  MFA limite aussi à 5 échecs par principal et par fenêtre de 5 minutes les
  vérifications de code (connexion, confirmation d'enrôlement, régénération de
  codes de secours), avec remise à zéro après succès.
- Le portail affiche `MFA` / `MFA en attente` dans **Identité > Utilisateurs**
  et permet à un administrateur de réinitialiser la MFA depuis la fiche
  utilisateur.

Les jetons de session/accès gardent leur durée de vie normale (sessions web,
access tokens, refresh tokens) ; les **secrets stockés** (coffre natif,
KeyVault, secret TOTP, codes de récupération, secrets de service principal)
n'ont pas d'expiration forcée.



### Secrets KeyVault

KeyVault (`security/keyvault`) est chiffré AES-GCM dans l'état local. Les
actions `put-secret`, `rotate-secret` et `delete-secret` passent par l'API ou le
provider OpenTofu ; le secret n'est jamais réexposé dans les sorties de
ressource ni dans les logs.

```bash
minicloudctl resource action <vaultUid> put-secret \
  --params '{"name":"demo-api-token","value":"<valeur>"}'
minicloudctl resource secret reveal <vaultUid> demo-api-token
minicloudctl resource action <vaultUid> delete-secret \
  --params '{"name":"demo-api-token"}'
```

`reveal` exige la permission `secrets/reveal` et est audité. Privilégiez les
secrets montés dans les Container Apps (`spec.vault` + `spec.secrets`) au lieu
de manipuler les valeurs en clair sur la ligne de commande.

### KeyVault unifié et écran Coffres & clés (`/vault`)

Tous les coffres sont des **KeyVaults** d'un dépôt canonique unique : les
coffres plateforme (héritage des secret sets `/vault/sets`), les ressources
`security/keyvault` et les coffres internes `secret://`. Les secrets sont
versionnés et chiffrés via `secrets.Service` (AAD liée au coffre/version,
rotation de clé maître, historique de métadonnées), les clés et certificats
suivent le même modèle. Les anciens vault sets sont migrés de façon idempotente
comme coffres plateforme ; la façade `/vault/sets` reste un alias compatible et
les noms d'entrées legacy (`api_key`, `db.password`, …) restent acceptés sur
ces coffres plateforme (grammaire Azure stricte pour les coffres ressource et
internes). Les conflits de migration sont rapportés par identifiant sans valeur
(`GET /api/v1/tenants/{tenant}/vault/migration/conflicts`) et ne sont jamais
écrasés silencieusement.

Permissions RBAC : `vault/read` (métadonnées/liste), `vault/reveal` (déchiffrer
les entrées) et `vault/write` (créer/modifier/supprimer/rotationner), évaluées
par coffre selon la portée tenant/ressource. Les rôles intégrés `owner` et
`contributor` ont les trois, `operator` et `reader` ont `vault/read`.

```bash
minicloudctl vault create --name "GitHub" \
  --entry username=alice --entry "password=<valeur>"
minicloudctl vault list --output table
minicloudctl vault reveal <uid>
minicloudctl vault update <uid> --name "GitHub Pro" --entry "password=<nouvelle>" --version 1
minicloudctl vault rotate <uid> --version 2
minicloudctl vault history <uid> --output table
minicloudctl vault delete <uid> --version 3 --yes
```

Le portail expose tous les coffres dans l'espace **Coffres & clés** (`/vault`) :
l'inventaire unifié (`GET /api/v1/tenants/{tenant}/keyvault/vaults`, filtré par
RBAC `vault/read` selon la portée tenant/ressource) liste les coffres
plateforme, les ressources `security/keyvault` et les coffres internes avec
type, source, compteurs secrets/clés/certificats, version et lien ressource. La
fiche d'un coffre propose les onglets **Secrets**, **Clés**, **Certificats**,
**Historique** et **Accès** ; les opérations passent par l'API compatible
`/api/v1/keyvault/{vault}/...` (et `/vault/sets` pour la compatibilité des
coffres plateforme). Les listes, l'historique, les conflits de migration et
l'audit ne contiennent jamais de valeur ; une valeur n'est affichée qu'après
révélation autorisée (`vault/reveal`) via `SecretReveal`. Les secrets fichiers
des workloads sont projetés par `secret-sync` (voir
[secret-projection.md](operations/secret-projection.md) et
[Patrons d'intégration et schémas ops/dev](architecture-patterns.md)).

### Migration cryptographique Tink

Les nouvelles écritures de secrets/KeyVault, de Transit et de ConfigCrypt
utilisent les primitives Tink, tout en conservant la lecture des formats
legacy. La migration des lignes `secrets` existantes est progressive et
reprenable :

```bash
minicloudctl security migrate-crypto --state-dir /var/lib/minicloud --dry-run --json
minicloudctl security migrate-crypto --state-dir /var/lib/minicloud --apply --batch-size 50
minicloudctl security migrate-crypto --state-dir /var/lib/minicloud --apply --resume
```

Le rapport est agrégé (aucun secret, clé ou ciphertext) ; les lignes illisibles
ou modifiées concurremment bloquent sans destruction. Sauvegarder la base et
`secrets.key` avant `--apply` ; le rollback après migration complète passe par
la restauration de cette sauvegarde (les anciens binaires ne lisent pas les
enveloppes Tink). Détails, reprise et rollback :
[operations/crypto-migration.md](operations/crypto-migration.md).

### Transit chiffré natif (inspiré d'OpenBao)

Le moteur Transit fournit des clés de chiffrement nommées et versionnées pour
les applications, sans exposer les clés à leur code :

```bash
minicloudctl transit keys create orders --type aes256-gcm96 --derived
# Chiffrement convergent déterministe (même contexte + clair + AAD = même ciphertext)
minicloudctl transit keys create dedup --derived --convergent
minicloudctl transit keys list --output table
minicloudctl transit keys get orders

minicloudctl transit encrypt orders --plaintext-file /run/secrets/payload.bin \
  --context tenant-a --associated-data orders-v1
minicloudctl transit decrypt orders --ciphertext 'mc:v1:...' \
  --context tenant-a --associated-data orders-v1 --raw > /run/secrets/payload.out

# Rotation : les anciens ciphertexts restent déchiffrables
minicloudctl transit keys rotate orders --version 1
# Forcer le chiffrement à partir de la version 2 (les versions 1 restent lisibles)
minicloudctl transit keys rotate orders --min-encryption-version 2
minicloudctl transit rewrap orders --ciphertext 'mc:v1:...' --context tenant-a --associated-data orders-v1
minicloudctl transit keys delete orders --yes
```

- Types : `aes256-gcm96` (défaut), `aes128-gcm96`, `chacha20-poly1305`.
- Chaque version de clé est un keyset Tink (AES-128-GCM, AES-256-GCM,
  ChaCha20-Poly1305 ou AES-SIV pour le mode convergent) stocké chiffré par
  clé/version (`mc-tkey:v2:`) avec une clé d'enveloppement HKDF-SHA3-256
  dérivée de la clé maître et une AAD liant tenant, UID, version, type, options
  et empreinte. Les versions legacy (matière AES/ChaCha chiffrée AES-GCM) restent
  lisibles et leurs nouvelles écritures passent par les primitives Tink.
- Le ciphertext est préfixé `mc:v<version>:` et base64 (contrat inchangé) ; la
  charge utile porte un marqueur Tink `mc-tink:v1:` pour les nouvelles
  écritures, les anciens ciphertexts sans marqueur restant déchiffrés par le
  chemin de compatibilité. L'AAD AEAD lie le tenant, l'identifiant/nom de clé,
  la version, le type, les options derived/convergent, les `associatedData`
  fournis et le `context` pour les clés dérivées. Une altération du préfixe, de
  la clé, du contexte ou des données associées échoue à l'authentification.
- Clé `derived` : un contexte est requis ; les nouvelles écritures lient le
  `context` à l'AAD Tink (les anciennes versions utilisent la dérivation
  HKDF-SHA256 historique, conservée en lecture).
- Clé `convergent` (nécessite `--derived`) : les nouvelles écritures utilisent
  Tink AES-SIV déterministe (RFC 5297) avec une AAD contextualisée ; le
  chiffrement reste déterministe pour un même contexte/clair/AAD et change si
  l'un d'eux change. Les anciens ciphertexts à nonce
  `HMAC-SHA256(clé HMAC dérivée, plaintext || AAD)` tronqué restent lisibles.
- API REST : `GET/POST /api/v1/tenants/{tenantUid}/transit/keys`,
  `GET/DELETE .../transit/keys/{name}`, `POST .../transit/keys/{name}/rotate`,
  `POST .../transit/encrypt|decrypt|rewrap`. Les champs `plaintext`, `context`
  et `associatedData` de l'API sont encodés en base64 standard.
- RBAC : `transit/read` (lister/lire les métadonnées), `transit/write`
  (créer/rotationner/supprimer), `transit/encrypt`, `transit/decrypt`
  (déchiffrer/rewrap). `owner` et `contributor` ont les quatre ; `operator` et
  `reader` ont `transit/read`. L'audit enregistre l'action, le nom et la
  version, jamais le clair ni le ciphertext.
- Aucune date d'expiration n'est associée aux clés, versions ou ciphertexts ;
  les anciennes versions restent déchiffrables jusqu'à suppression de la clé.

### Enveloppe post-quantique (`minicloudctl pq`)

Pour chiffrer des fichiers de configuration, secrets ou artefacts vers une ou
plusieurs identités sans les exposer en clair :

```bash
# Génère une identité hybride (X25519 + ML-KEM-768 + ML-DSA-65), fichiers 0600
minicloudctl pq keygen --private-key /etc/minicloud/keys/alice.priv.json \
  --public-key /etc/minicloud/keys/alice.pub.json

# Chiffrement multi-destinataires (répéter --recipient), avec AAD et padding
minicloudctl pq seal --recipient /etc/minicloud/keys/alice.pub.json \
  --recipient /etc/minicloud/keys/bob.pub.json \
  --input ./config.json --output ./config.mcenv --associated-data config-v1

minicloudctl pq inspect --file ./config.mcenv
minicloudctl pq open --identity /etc/minicloud/keys/alice.priv.json \
  --input ./config.mcenv --output ./config.json --associated-data config-v1

# Signatures détachées ML-DSA-65
minicloudctl pq sign --identity /etc/minicloud/keys/alice.priv.json \
  --input ./release.tar.gz --signature ./release.tar.gz.sig
minicloudctl pq verify --public-key /etc/minicloud/keys/alice.pub.json \
  --input ./release.tar.gz --signature ./release.tar.gz.sig
```

- **KEM hybride** : X25519 (ECDH) + ML-KEM-768 (FIPS 203) réalisés par Go
  standard ; les deux secrets partagés et le transcript (clés publiques,
  ciphertext KEM) sont combinés par SHA3-256 puis HKDF-SHA3-256 pour dériver la
  clé d'enveloppement AES-256-GCM de la clé de fichier.
- **Multi-destinataires anonymes** : chaque destinataire reçoit un bloc
  `x25519-mlkem768` sans identifiant en clair ; `open` essaie les blocs avec
  l'identité locale et rejette implicitement les mauvais (pas de fuite de la
  liste des destinataires). Une enveloppe ne peut pas mélanger des destinataires
  non post-quantiques puisque seuls les destinataires hybrides sont acceptés.
- **Charge utile** : chiffrement par chunks de 64 Kio par défaut avec
  ChaCha20-Poly1305 ou AES-256-GCM, nonces dérivés du sel + compteur, AAD liée
  à l'en-tête, au compteur et au drapeau final ; en-tête JSON authentifié par
  HMAC-SHA256 dérivé de la clé de fichier. Le préfixe de taille est chiffré et
  la charge utile est complétée par blocs (4 Kio par défaut, `--pad-bucket 0`
  pour désactiver) afin de limiter les fuites de taille ; un plaintext est
  limité à 64 Mio.
- **Signatures** : ML-DSA-65 (FIPS 204) détachées et déterministes ; clés
  privées et publiques au format JSON versionné, empreinte SHA3-256, permissions
  `0600`.
- Aucune clé, enveloppe ou signature ne porte de date d'expiration.

## 6. Sauvegardes et restauration

Sauvegarde chiffrée (age) de l'état complet ou sélective d'une ressource :

```bash
sudo /opt/minicloud/current/bin/minicloudctl system backup --state-dir /var/lib/minicloud \
  --output /var/backups/minicloud/state-$(date +%F).age \
  --passphrase-file /run/secrets/minicloud-backup-pass

sudo /opt/minicloud/current/bin/minicloudctl system restore --archive /var/backups/minicloud/state-2026-12-22.age \
  --state-dir /var/lib/minicloud --passphrase-file /run/secrets/minicloud-backup-pass
# Restauration d'une seule ressource :
sudo /opt/minicloud/current/bin/minicloudctl system restore --archive ... --state-dir ... --passphrase-file ... --resource <uid>
```

### Dépôt de sauvegardes content-addressed natif

Pour des sauvegardes répétées avec déduplication, snapshots vérifiables et
rétention, utilisez le dépôt natif Go (aucun binaire externe requis) :

```bash
sudo /opt/minicloud/current/bin/minicloudctl system backup-repo init \
  --repo /var/backups/minicloud/repo --passphrase-file /run/secrets/minicloud-backup-pass

sudo /opt/minicloud/current/bin/minicloudctl system backup-repo snapshot \
  --repo /var/backups/minicloud/repo --state-dir /var/lib/minicloud \
  --passphrase-file /run/secrets/minicloud-backup-pass

sudo /opt/minicloud/current/bin/minicloudctl system backup-repo list \
  --repo /var/backups/minicloud/repo --passphrase-file /run/secrets/minicloud-backup-pass

# Vérifier l'intégrité de tous les snapshots (ou --snapshot <id>|latest)
sudo /opt/minicloud/current/bin/minicloudctl system backup-repo check \
  --repo /var/backups/minicloud/repo --passphrase-file /run/secrets/minicloud-backup-pass

sudo /opt/minicloud/current/bin/minicloudctl system backup-repo restore \
  --repo /var/backups/minicloud/repo --snapshot latest \
  --state-dir /var/lib/minicloud --passphrase-file /run/secrets/minicloud-backup-pass

# Rétention : dry-run puis suppression confirmée
sudo /opt/minicloud/current/bin/minicloudctl system backup-repo prune \
  --repo /var/backups/minicloud/repo --passphrase-file /run/secrets/minicloud-backup-pass \
  --keep-last 7 --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --dry-run
sudo /opt/minicloud/current/bin/minicloudctl system backup-repo prune ... --yes
```

- Le dépôt contient `config.json` (format/version/clé publique), `key.age`
  (identité X25519 dérivée du mot de passe via scrypt, jamais stockée en clair),
  `objects/<préfixe>/<id>.age` (chunks gzip+age identifiés par HMAC-SHA256
  clé-dérivée du contenu clair via Tink, identifiants wire historiques
  conservés) et `snapshots/<id>.age` (manifeste chiffré).
- Les chunks identiques ne sont stockés qu'une fois ; les snapshots ne
  contiennent ni chemins ni noms de fichiers en clair.
- Les sauvegardes complètes incluent `pods/` ; une restauration sélective
  (`--resource <uid>`) retrouve le déploiement lisible via son
  `resource.json` et restaure ses volumes dans le dossier courant (y compris
  après renommage), ou dans l'ancien emplacement `resources/<uid>` pour les
  archives historiques.
- `check` déchiffre chaque chunk référencé et vérifie les hash de chunk et de
  fichier ; `restore` vérifie l'intégrité avant d'écrire et accepte
  `--resource <uid>` pour une ressource isolée.
- La politique de rétention ne concerne que les snapshots de sauvegarde ; les
  secrets persistants (Coffres & clés / KeyVault unifié, MFA, etc.) n'ont pas d'expiration.
- Le dépôt peut être stocké sur un volume local ou un montage réseau/S3
  compatible POSIX ; l'archive `.age` mono-fichier reste disponible pour les
  sauvegardes ponctuelles.

Le contrôleur de fond peut aussi réaliser des sauvegardes automatiques selon
les réglages `autonomy` (`autoBackup`, `backupIntervalHours`, …). Les snapshots
de mise à jour (`backups/pre-update-*.db`) sont distincts des archives age et
du dépôt `backup-repo`.

### Stockage virtuel chiffré

Le CLI expose un volume de stockage virtuel local en Go pur, sans FUSE ni
binaire externe :

```bash
sudo /opt/minicloud/current/bin/minicloudctl storage init \
  --volume /var/lib/minicloud/virtual-volume --passphrase-file /run/secrets/minicloud-storage-pass

# Importer un fichier ou synchroniser une arborescence
sudo /opt/minicloud/current/bin/minicloudctl storage import \
  --volume /var/lib/minicloud/virtual-volume --source ./secret.txt \
  --path /docs/secret.txt --passphrase-file /run/secrets/minicloud-storage-pass
sudo /opt/minicloud/current/bin/minicloudctl storage sync \
  --volume /var/lib/minicloud/virtual-volume --source ./config \
  --path /etc --passphrase-file /run/secrets/minicloud-storage-pass --delete

sudo /opt/minicloud/current/bin/minicloudctl storage list \
  --volume /var/lib/minicloud/virtual-volume --passphrase-file /run/secrets/minicloud-storage-pass --json
sudo /opt/minicloud/current/bin/minicloudctl storage export \
  --volume /var/lib/minicloud/virtual-volume --path /etc \
  --output /tmp/export --passphrase-file /run/secrets/minicloud-storage-pass
sudo /opt/minicloud/current/bin/minicloudctl storage check \
  --volume /var/lib/minicloud/virtual-volume --passphrase-file /run/secrets/minicloud-storage-pass
```

- Structure : `volume.json` (format/version/taille de chunk), `key.age`
  (clé maîtresse 256 bits chiffrée age scrypt), `chunks/<préfixe>/<id>` et
  `index.enc` (index des chemins virtuels chiffré AES-GCM).
- Les chunks sont adressés par HMAC-SHA-256 (clé dérivée HKDF-SHA3-256) pour
  dédupliquer sans exposer le SHA-256 du contenu clair ; chaque chunk est
  chiffré AES-256-GCM avec clé dérivée par `HKDF(master, "chunk/<id>")` et AAD
  liée à l'identifiant.
- `sync` compare les SHA-256 et ne réécrit pas les chunks inchangés ; `--delete`
  retire les entrées absentes de la source. `remove --recursive --yes` supprime
  des entrées, `gc --yes` supprime les chunks orphelins, `check` vérifie tous
  les hash et signale les orphelins.
- `rotate-passphrase` change le mot de passe du volume sans rechiffrer les
  chunks ; l'ancien mot de passe est immédiatement refusé. Les métadonnées et
  les clés n'ont pas de date d'expiration.

### Chiffrement de configuration par champs

Pour versionner des configurations sans exposer leurs valeurs, le CLI chiffre
les champs en conservant les clés et la structure :

```bash
minicloudctl config encrypt --file config.json --output config.enc.json \
  --passphrase-file /run/secrets/minicloud-config-pass
minicloudctl config decrypt --file config.enc.json --output config.dec.json \
  --passphrase-file /run/secrets/minicloud-config-pass
minicloudctl config rotate --file config.enc.json --output config.rot.json \
  --passphrase-file /run/secrets/minicloud-config-pass \
  --new-passphrase-file /run/secrets/minicloud-config-pass-new
```

- Formats supportés : JSON (récursif, types conservés), dotenv
  (`KEY=VALUE`, `export`, commentaires conservés) et YAML à scalaires simples
  (paires `clé: valeur`, listes scalaires, commentaires conservés ; les blocs
  `|`/`>` et collections inline sont refusés explicitement).
- Chaque valeur est remplacée par `ENC[MC1,...]` (format wire `nonce||ciphertext`
  inchangé) chiffrée via Tink AEAD AES-256-GCM ; l'en-tête `_minicloud_config`
  (JSON) ou `# minicloud-config:` (dotenv/YAML) contient une clé de données
  aléatoire chiffrée avec age scrypt à partir du mot de passe. L'AAD lie chaque
  champ à son chemin/clé, donc déplacer une valeur chiffrée d'un champ à un
  autre échoue ; les configurations chiffrées précédemment restent lisibles.
- `--in-place` remplace le fichier source après écriture atomique `0600` ;
  sinon `--output` est requis. Aucune expiration n'est imposée à la clé de
  données ou aux secrets chiffrés.

## 7. Diagnostic et exploitation

```bash
sudo /opt/minicloud/current/bin/minicloudctl system status --json
systemctl status minicloudd.service
journalctl -u minicloudd.service -n 200 --no-pager
curl -fsS http://127.0.0.1:8443/healthz
curl -fsS http://127.0.0.1:8443/api/v1/openapi.json | head
# Documentation interactive Swagger UI (sélecteur de version unique v1) :
# http://127.0.0.1:8443/api/docs
```

- **Service faux/inactif** : vérifier `install.json` (`listen`), l'unité
  `minicloudd.service`, `journalctl`, puis `curl /healthz` sur l'adresse réellement
  configurée. `system status` affiche `serviceState`, `healthy` et `healthUrl`.
- **DNS** : vérifier `--dns-listen`, `--public-ip`/`--public-ip-resolver`, `--ddns-interval`, la zone `network/dns-zone`
  et `spec.host` des ressources publiques ; tester avec `dig @127.0.0.1 ...`.
- **Ingress** : vérifier qu'une ressource a bien `spec.exposure: "public"`,
  `spec.host` et une sortie `port`, que le port cible écoute, et consulter les
  logs `ingress:` de `minicloudd`. Pour ACME sans ports hôte 80/443, vérifier le
  provider DNS-01, le certificat statique ou le terminateur TLS devant Corvus
  ainsi que le stockage `certmagic/`.
- **Ports occupés** : `ss -lntup` ; ajuster `--listen`, `--dns-listen`,
  `--ingress-http`/`--ingress-https`.
- **Premier démarrage bloqué** : le `setupToken` n'est affiché qu'à la création
  initiale de l'état ; il reste lisible dans
  `<state-dir>/setup.token` (`0600`) tant que `/api/v1/setup` n'a pas été
  consommé et n'est jamais réaffiché par `status`.
- **Rollback** : `system rollback --restore-state --yes` restaure le dernier
  snapshot pris avant update ; en cas de doute, faire une sauvegarde age avant
  toute intervention.

## 8. Limites connues

- Le DNS autoritaire écoute en UDP ; pour un déploiement TCP ou TSIG, placer un
  répartiteur devant ou étendre le serveur.
- ACME suppose une exposition publique réelle ; en environnement fermé,
  utilisez un certificat statique ou un terminateur TLS externe.
- Le runtime des Container Apps dépend des unités systemd/Podman de l'hôte et
  nécessite donc systemd et Podman (rootless par défaut sous le compte
  applicatif avec linger ; root uniquement pour une installation rootful
  explicite). La plateforme `local-systemd-podman` reste mono-nœud : Podman
  n'est pas un orchestrateur et ne fournit pas de `StatefulSet` multi-réplicas
  ni de rolling update Kubernetes ; la haute disponibilité multi-nœuds reste
  hors périmètre. Le mode k3s n'est pas supporté ; voir le
  [brouillon k3s](drafts/k3s-multinode.md).
- Le homelab est entièrement déclaratif via les deux couches OpenTofu
  (`bootstrap/` hôte et `platform/` tenant) : installation, comptes, bases,
  buckets, DNS, Forgejo admin/OIDC, fichiers, peers VPN, sauvegardes et réglages
  sont pilotés par le provider, sans configuration applicative post-installation
  manuelle ; voir [Exemple homelab](examples/homelab.md#9-limites-réelles).


## Managed Identity et pods

Chaque charge tourne dans un Podman pod avec deux sidecars locaux : **MSI** (`127.0.0.1:42690`, non publié) et **TLS** (possède
les ports publiés et termine TLS avec la CA interne, sans redémarrage lors
d'une rotation). L'activation (`PUT .../identity`) émet un certificat client
dans `<state-dir>/pki/leaves/msi-<uid>/` et le copie dans le bundle
`<state-dir>/msi/<uid>/` monté uniquement dans le sidecar ; l'empreinte est
liée au principal. Le sidecar échange une assertion ES256 contre un jeton JWT
court (5 min par défaut) sur `POST /identity/{tenantUid}/v1/token` ; le conteneur
applicatif utilise les variables `IDENTITY_ENDPOINT`, `IDENTITY_HEADER`,
`MSI_ENDPOINT`, `MSI_SECRET` et `AZURE_POD_IDENTITY_AUTHORITY_HOST`. Cette
dernière est imposée par MSAL Python/TypeScript/Java/C# pour le fallback
IMDS/VM et ne peut pas être renommée ; elle pointe vers le sidecar local,
comme les variables neutres. Pour MSAL, l'application peut par ailleurs lire
ses propres variables neutres (voir
`docs/compatibility/msal-cloud-identity.md`). Les identités **user-assigned**
(`/api/v1/tenants/{tenantUid}/userAssignedIdentities`) peuvent être rattachées
via `userAssignedIdentities` dans le corps du `PUT .../identity`, avec
sélection `client_id`/`object_id`/`msi_res_id` côté sidecar. **Comme sur
Azure, un pod peut conserver son identité système et plusieurs identités
user-assigned simultanément** ; sans sélecteur, l'identité système est
utilisée par défaut si elle est activée, sinon l'unique identité user-assigned
si elle est seule, et plusieurs user-assigned sans identité système exigent un
sélecteur. Les rattachements doivent rester minimaux et les permissions
sensibles (`rbac/manage`, `providers/manage`, `serviceprincipals/manage`,
`settings/manage`, `backups/manage`, `secrets/reveal`, `resources/delete`,
`locks/manage`) sont refusées pour
une identité managée, directement, via un groupe ou un rôle personnalisé
(moindre privilège). Les usages workload documentés (`vault/*` pour KeyVault
et `credentials/issue` pour les credentials SQL courts) restent autorisés via
un rôle personnalisé explicitement scopé, mais pas via les rôles intégrés
`contributor`/`operator`/`owner`. Les jetons MSI sont enregistrés hachés et révocables via
`POST /identity/{tenantUid}/v1/revoke` / vérifiables via `introspect` ; les
endpoints MiniCloud les contrôlent à chaque requête. Les **federated identity
credentials** permettent l'échange d'un jeton OIDC externe. Les utilisateurs
OIDC externes sont liés par la clé `(tenant, issuer, subject)` ; en
mono-tenant `/auth/login` utilise l'unique tenant, tandis qu'en multi-tenant
utilisez `/auth/login?tenant=<nom-ou-uid>` (sans quoi la connexion est
refusée). La liaison automatique par email exige `email_verified=true` et ne
réécrit jamais une identité déjà liée. `MINICLOUD_OIDC_ALLOW_LOOPBACK=1`
n'est honoré que dans un binaire de test pour les IdP locaux ; ne l'activez
jamais en production. Aucun
`identity_key` n'est créé ni stocké dans le state OpenTofu. La CI exécute un
test E2E avec le vrai SDK MSAL Python (`ManagedIdentityClient`) sur un pod
multi-identités (système + user-assigned).
Les détails et limites résiduelles sont dans
`docs/superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md`.
