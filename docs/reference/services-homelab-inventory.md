# Inventaire des services MiniCloud et du homelab

Document de référence factuel pour préparer le guide produit/homelab et ses captures.
Il distingue trois niveaux souvent confondus :

1. **Le catalogue de ressources de souscription** (`GET /api/v1/catalog`, `GET /api/v1/services`) :
   types `provider/kind` déployables via `minicloud_resource`.
2. **Les services plateforme** (`GET /api/v1/platform/services`) :
   socle, identité, ingress, coffre, DNS, Notify, services communs partagés et
   MiniCloud Database Studio (`dbstudio/studio` déployé par MiniCloud,
   `alwaysOn: false` car composant optionnel par tenant).
3. **Les surfaces hors catalogue** (transit keys, coffres/clés unifiés, gateways, API cloud-compat) :
   disponibles par API/CLI/OpenTofu mais **sans type `minicloud_resource`**.

État vérifié après la **Livraison 3** (`feat/delivery-3`, 2026-12-31) : KeyVault
unifié et écran **Coffres & clés**, groupes/rôles applicatifs, Git privé,
modération lobby Meet, interfaces simples Chat/Broker, copie/QR/guides.
Références principales :
`internal/providers/catalog.go`, `internal/providers/service_metadata.go`,
`internal/catalog/catalog.go`, `internal/server/platform_services.go`,
`internal/server/shared_*.go`, `internal/sharedservices/`, `internal/rbac/rbac.go`,
`examples/homelab/`, `portal/src/lib/portalRoutes.ts`, `portal/src/lib/Portal.svelte`,
`portal/src/lib/screens/`.

## 1. Vue d'ensemble des nombres

| Ensemble | Nombre | Remarques |
| --- | ---: | --- |
| Types de ressources enregistrés au catalogue | 24 | `RegisterAll`, `internal/providers/catalog.go` (`dbstudio/studio` et `office/eurooffice` inclus) |
| Types **visibles** dans le catalogue public | 16 | `Catalog.List()` masque `Hidden` (`internal/catalog/catalog.go:70-79`) |
| Alias **legacy masqués** | 8 | Enregistrés, utilisables par `Catalog.Get`, exclus de `List()` et `Services()` |
| Contrats de service publics (`GET /api/v1/services`) | 14 | Groupés par `service@serviceVersion` (`internal/catalog/catalog.go:92-150`) |
| Services plateforme (`GET /api/v1/platform/services`) | 16 | Tous `Shared: true` ; `dbstudio` et `broker` sont `AlwaysOn: false`, les 14 autres `AlwaysOn: true` (`internal/server/platform_services.go`) |
| Services partagés avec permissions/cycle de vie dédiés | 8 | `chat`, `meet`, `drive`, `vpn`, `git`, `gotify`, `ntfy`, `broker` (`internal/domain/model.go` `DefaultSharedServiceIDs`) |
| Service plateforme avec permissions dédiées | 1 | `dbstudio` (`shared/dbstudio/use`, `databases/read`) — ressource `dbstudio/studio` + base `sql/postgresql`, hors cycle de vie `shared-services` |
| Types catalogue utilisés par `examples/homelab/platform` | 11 | 11 types publics (dont `dbstudio/studio`) + l'alias masqué `storage/s3` |
| Types catalogue publics **non utilisés** par le homelab | 5 | `sql/mariadb`, `cache/valkey`, `cache/memcached`, `storage/object`, `office/eurooffice` |

## 2. Catalogue des types de ressources

### 2.1 Classification

- **Service natif** : provider implémenté par le control plane, sans moteur OSS conteneurisé :
  `network/dns-zone`, `security/keyvault`, `notify/notify` (et `notify/gotify` masqué).
  `compute/container-app` est un service natif d'orchestration de conteneurs (backend `oci`),
  pas un moteur OSS applicatif.
- **Moteur OSS conteneurisé** : image conteneur gérée par le provider :
  PostgreSQL 17, MariaDB 11.4, Valkey 8, Memcached 1.6, MinIO, Sync-in,
  ActiveMQ Artemis 2.57.0, Forgejo 13, Caddy 2.10, wg-easy 15, LibreDB Studio 2.5.0,
  Euro-Office Document Server 9.3.1.
- **Alias legacy** : type conservé pour compatibilité, `Hidden: true` dans les métadonnées :
  redirige vers le moteur courant ou un ancien prototype.
- **Service partagé/common** : hors catalogue de souscription, voir section 3.

Le catalogue `ResourceType` n'a pas de champ `category` (`internal/catalog/catalog.go:16-35`).
La colonne « contrat » ci-dessous correspond au champ `service` utilisé par
`GET /api/v1/services`. Les `Version` du catalogue valent tous `v1` ; la version de contrat
publique est `2026.1` et celle des alias masqués `2025.1`
(`internal/providers/service_metadata.go:16-151`). Les champs `image`/`version` des specs
restent des surcharges par ressource (par exemple `sql_version = "17"` dans le homelab).

### 2.2 Types publics visibles (16)

#### Données, cache et stockage

| Type `provider/kind` | Nom affiché | Contrat | Backend / nature | Plans (CPU/mémoire/disque) | Actions catalogue | Description / capacités |
| --- | --- | --- | --- | --- | --- | --- |
| `sql/postgresql` | MiniCloud SQL PostgreSQL | `sql@2026.1` | PostgreSQL 17, conteneur | `small` 250m/256MB/10GB ; `medium` 500m/512MB/50GB ; `large` 1000m/1024MB/100GB | `backup`, `restore`, `rotate-secret`, `restart` | Base relationnelle managée, secrets générés ; `sql`, `backup`, `restore`, `tls`, `secrets` |
| `sql/mariadb` | MiniCloud SQL MariaDB | `sql@2026.1` | MariaDB 11.4, conteneur | mêmes plans que PostgreSQL | mêmes actions | Contrat SQL MiniCloud sur MariaDB ; mêmes capacités |
| `cache/valkey` | MiniCloud Cache Valkey | `cache@2026.1` | Valkey 8, conteneur | `small` 100m/128MB/2GB ; `medium` 250m/512MB/10GB ; `large` 500m/1024MB/50GB | `backup`, `restore`, `rotate-secret`, `restart` | Cache clé/valeur persistant AOF ; `cache`, `valkey`, `persistence`, `secrets`, `tls`, `backup` |
| `cache/memcached` | MiniCloud Memcached | `cache@2026.1` | Memcached 1.6, conteneur | `small` 50m/64MB/1GB ; `medium` 100m/256MB/1GB | `restart` | Cache mémoire éphémère, TLS interne ; `cache`, `memcached`, `ephemeral`, `tls` |
| `storage/object` | MiniCloud Object Storage | `s3@2026.1` | MinIO, conteneur | `small` 100m/256MB/50GB ; `medium` 250m/512MB/250GB | `backup`, `restore`, `rotate-secret`, `restart` | Stockage objet unifié S3 + Blob REST sur les mêmes buckets ; `object-storage`, `s3`, `blob-rest`, `tls`, `secrets`, `backup` |
| `storage/drive` | MiniCloud Drive | `drive@2026.1` | Sync-in 2.7.1, conteneur | `small` 500m/512MB/20GB ; `medium` 1000m/1024MB/100GB ; `large` 2000m/2048MB/500GB | `backup`, `restore`, `rotate-secret`, `restart` | Drive dédié avec API documentaire et WebDAV ; `files`, `webdav`, `sync`, `backup` |
| `office/eurooffice` | MiniCloud Euro-Office Document Server | `office@2026.1` | Euro-Office Document Server 9.3.1, conteneur (secret JWT via `JWT_SECRET`) | `small` 2000m/4096MB/10GB | `backup`, `restore`, `restart` | Serveur d'édition de documents bureautiques collaboratif Euro-Office pour le Drive, stockage persistant ; `documents`, `office`, `editors`, `secrets`, `backup` |

#### Applications, messagerie, réseau et sécurité

| Type `provider/kind` | Nom affiché | Contrat | Backend / nature | Plans (CPU/mémoire/disque) | Actions catalogue | Description / capacités |
| --- | --- | --- | --- | --- | --- | --- |
| `dev/git` | MiniCloud Git | `git@2026.1` | Forgejo 13, conteneur | `small` 500m/512MB/20GB ; `medium` 1000m/1024MB/100GB ; `large` 2000m/2048MB/500GB | `backup`, `restore`, `rotate-secret`, `restart` | Forge Git managée (dépôts, revues, interface web) ; `git`, `web`, `secrets`, `backup` |
| `web/static` | MiniCloud Web | `web@2026.1` | Caddy 2.10, conteneur | `small` 50m/64MB/1GB ; `medium` 100m/128MB/5GB | `backup`, `restore`, `restart` | Site statique managé ; `static-http`, `backup` |
| `messaging/broker` | MiniCloud Messaging | `messaging@2026.1` | ActiveMQ Artemis 2.57.0, conteneur | `small` 250m/512MB/10GB ; `medium` 500m/1024MB/50GB ; `large` 1000m/2048MB/100GB | `backup`, `restore`, `rotate-secret`, `restart` | Courtier files/événements/MQTT ; `mqtt5`, `amqp`, `queues`, `events`, `tls`, `backup` |
| `network/dns-zone` | MiniCloud DNS | `dns@2026.1` | Natif Go, sans composant externe | `standard` 0/0/0 | `put-record`, `delete-record` | Zone DNS autoritaire du control plane ; `authoritative-dns`, `records`, `a`, `aaaa`, `cname`, `mx`, `txt` |
| `network/vpn` | MiniCloud VPN | `vpn@2026.1` | wg-easy 15, conteneur | `small` 100m/128MB/1GB ; `medium` 250m/256MB/5GB | `backup`, `restore`, `rotate-secret`, `restart` | Passerelle VPN managée dédiée ; `wireguard`, `secrets`, `backup` |
| `security/keyvault` | MiniCloud KeyVault | `vault@2026.1` | Natif AES-GCM | `standard` 50m/64MB/1GB | `put-secret`, `rotate-secret` | Coffre natif versionné et rotation ; `secrets`, `versions`, `rotation`, `audit` |
| `compute/container-app` | MiniCloud Container App | `container-app@2026.1` | Service natif OCI/Podman | `small` 250m/256MB/1GB ; `medium` 500m/512MB/5GB ; `large` 1000m/1024MB/20GB | `restart`, `backup`, `restore`, `rotate-secret` | Application conteneurisée managée (secrets, sondes, identité) ; `containers`, `secrets`, `probes`, `identity`, `backup` |
| `notify/notify` | MiniCloud Notify | `notify@2026.1` | Natif control plane | `small` 0/0/1GB ; `medium` 0/0/10GB | `put-channel`, `delete-channel`, `publish`, `clear-messages`, `restart` | Canaux et messages natifs ; `channels`, `messages`, `api`, `audit` |
| `dbstudio/studio` | MiniCloud Database Studio | `dbstudio@2026.1` | LibreDB Studio 2.5.0 (conteneur) + PostgreSQL de gouvernance (`sql/postgresql`) | `small` 250m/512MB/5GB ; `medium` 500m/1024MB/20GB | `restart`, `backup`, `restore` | IDE SQL en lecture seule gouverné par RBAC/OIDC ; `sql-ide`, `postgresql`, `mariadb`, `read-only`, `governance`, `oidc`, `audit`, `backup` |

Références : définitions et plans `internal/providers/catalog.go:262-326`,
`internal/providers/catalog.go:328-429`, `internal/providers/catalog.go:487-553` ;
noms/descriptions/capacités/backends `internal/providers/service_metadata.go:18-151`.

### 2.3 Alias legacy masqués (8)

Ces types restent enregistrés et résolvables par `Catalog.Get` / `minicloud_resource`
(le homelab utilise `storage/s3`), mais sont exclus du catalogue public et des contrats
`Services()` (`internal/catalog/catalog.go:70-150`,
`internal/providers/conformance_test.go:29`).

| Type masqué | Nom affiché | Contrat | Backend / plans | Équivalent public / note |
| --- | --- | --- | --- | --- |
| `sql/mysql` | MiniCloud SQL MySQL (legacy) | `sql@2025.1` | Alias MariaDB 11.4 ; plans MariaDB | Redirigé vers `sql/mariadb` ; « MySQL n'est plus déployé » (`service_metadata.go:31-36`, `catalog.go:476-485`) |
| `db/postgresql` | PostgreSQL (legacy) | `sql@2025.1` | PostgreSQL 17 ; plans PostgreSQL | Ancien type prototype masqué (`service_metadata.go:37-42`) |
| `db/redis` | MiniCloud Cache (legacy) | `cache@2025.1` | Valkey 8 ; plans Valkey (small/medium) | Redirigé vers `cache/valkey` (`service_metadata.go:55-60`) |
| `storage/s3` | MiniCloud S3 (legacy) | `s3@2025.1` | MinIO ; plans small/medium | Ancien alias vers `storage/object` ; **utilisé par le homelab** (`service_metadata.go:67-72`) |
| `messaging/artemis` | MiniCloud Messaging (legacy) | `messaging@2025.1` | Artemis 2.57.0 ; plans broker | Alias de `messaging/broker` (`service_metadata.go:85-90`, `catalog.go:466-475`) |
| `messaging/eventbroker` | MiniCloud Messaging (legacy) | `messaging@2025.1` | Artemis 2.57.0 ; plans small/medium | Ancien alias événements masqué (`service_metadata.go:91-96`, `catalog.go:317-321`) |
| `messaging/mqtt` | MiniCloud Messaging (legacy) | `messaging@2025.1` | Artemis 2.57.0 ; plans small/medium | Ancien alias MQTT masqué (`service_metadata.go:97-102` ; le libellé prototype Mosquitto de `catalog.go:278` est écrasé par la métadonnée) |
| `notify/gotify` | MiniCloud Notify (legacy) | `notify@2025.1` | Natif ; plans notify | Alias Gotify masqué (`service_metadata.go:139-144`, `catalog.go:522-529`) |

### 2.4 Contrats de service publics (`GET /api/v1/services`)

14 services regroupent les 16 variantes visibles ; les alias masqués n'apparaissent pas
(`internal/catalog/catalog.go:92-150`) :

| Contrat | Version | Variantes visibles |
| --- | --- | --- |
| `sql` | `2026.1` | `sql/postgresql`, `sql/mariadb` |
| `cache` | `2026.1` | `cache/valkey`, `cache/memcached` |
| `s3` | `2026.1` | `storage/object` |
| `drive` | `2026.1` | `storage/drive` |
| `office` | `2026.1` | `office/eurooffice` |
| `messaging` | `2026.1` | `messaging/broker` |
| `container-app` | `2026.1` | `compute/container-app` |
| `dns` | `2026.1` | `network/dns-zone` |
| `vpn` | `2026.1` | `network/vpn` |
| `vault` | `2026.1` | `security/keyvault` |
| `git` | `2026.1` | `dev/git` |
| `notify` | `2026.1` | `notify/notify` |
| `web` | `2026.1` | `web/static` |
| `dbstudio` | `2026.1` | `dbstudio/studio` |

## 3. Services plateforme, services partagés et surfaces communes

### 3.1 Les 16 services plateforme (`/api/v1/platform/services`)

Source : `internal/server/platform_services.go`. Tous sont `scope: platform`
et `shared: true` ; `dbstudio` et `broker` sont `alwaysOn: false` (services
optionnels par tenant déployés via `dbstudio/studio` et `messaging/broker`),
les autres sont `alwaysOn: true`. Les 8 services `chat`, `meet`, `drive`,
`vpn`, `git`, `gotify`, `ntfy`, `broker` possèdent le cycle de vie « services
partagés » (permissions `shared/*`, comptes automatiques, configuration
persistée, resynchronisation) ; `dbstudio` possède ses propres permissions et
routes dédiées. `broker` expose la console Artemis et n'est disponible que si
le tenant possède une ressource `messaging/broker` exploitable (pas
d'auto-provisioning).

| ID | Nom | Catégorie | Endpoints exposés | Rôle |
| --- | --- | --- | --- | --- |
| `control-plane` | MiniCloud Control Plane | Socle | `/api/v1`, `/healthz` | API centrale : tenants, souscriptions, ressources, opérations, RBAC, audit, quotas, réglages |
| `identity` | MiniCloud Identity | Identité & accès | `/identity/{tenantUid}/v1/*`, `/auth/login`, `/api/v1/tenants/{tenantUid}/applications*` | OIDC/SSO, sessions, utilisateurs, groupes, rôles, applications, service principals, identités managées, MFA |
| `edge` | Corvus Edge public | Réseau & edge | `minicloud://edge` | Edge public automatique Corvus : TLS/ACME, WAF, rate limits, autoban, bot challenge et rollback versionné |
| `ingress` | Ingress TLS partagé | Réseau & edge | `minicloud://ingress` | Reverse proxy Go, ACME HTTP-01/TLS-ALPN-01 |
| `vault-pool` | MiniCloud KeyVault & Coffre | Sécurité | `minicloud://vault`, `/api/v1/tenants/{tenantUid}/vault/sets`, `/api/v1/tenants/{tenantUid}/transit/keys`, `/api/v1/tenants/{tenantUid}/transit/encrypt`, `/api/v1/tenants/{tenantUid}/transit/decrypt` | Secrets chiffrés AES-GCM/ChaCha20, coffre de secret sets (plateforme, ressources `security/keyvault` et coffres internes unifiés via le dépôt KeyVault ; alias `/vault/sets`), transit encryption, audit sans valeur |
| `dns-pool` | MiniCloud DNS partagé | Réseau & edge | `minicloud://dns` | Serveur DNS autoritaire Go partagé |
| `notify-pool` | MiniCloud Notify partagé | Notifications | `/api/v1/notify/{uid}/messages` | Canaux et messages natifs communs, exposés aussi par la ressource `notify/notify` |
| `dbstudio` | MiniCloud Database Studio | Données | `https://db.{tenantUid}.{domain}` | LibreDB Studio déployé par MiniCloud (`dbstudio/studio` + `sql/postgresql` de gouvernance) ; bases PostgreSQL et MariaDB autorisées en lecture seule via RBAC |
| `chat` | MiniCloud Chat | Communication | `https://chat.<host-public-url>` (auto), `https://chat.{tenantUid}.{internalDomain}` (alternative), `endpoint` personnalisé prioritaire | Messagerie instantanée et groupes, comptes automatiques, interface simple + guide, lien admin Snikket réservé aux admins |
| `meet` | MiniCloud Meet | Communication | `https://meet.<host-public-url>` (auto), `https://meet.{tenantUid}.{internalDomain}` (alternative), `endpoint` personnalisé prioritaire | Visioconférence, réunions par créateur authentifié, lien invité, modération lobby native propriétaire et expiration automatique |
| `vpn` | MiniCloud VPN | Réseau & edge | `https://vpn.<host-public-url>` (auto), `https://vpn.{tenantUid}.{internalDomain}` (alternative), `endpoint` personnalisé prioritaire | VPN personnel WireGuard self-service |
| `git` | MiniCloud Git | Développement | `https://git.<host-public-url>` (auto), `https://git.{tenantUid}.{internalDomain}` (alternative), `endpoint` personnalisé prioritaire | Forgejo entièrement privé (migration idempotente), comptes/groupes/rôles synchronisés, SSO natif automatique via relais MiniCloud |
| `drive` | MiniCloud Drive | Stockage & fichiers | `https://drive.<host-public-url>` (auto), `https://drive.{tenantUid}.{internalDomain}` (alternative), `endpoint` personnalisé prioritaire | Espace de fichiers personnel synchronisé, compte/quota automatiques, SSO natif automatique via relais MiniCloud |
| `gotify` | MiniCloud Notify Gotify | Notifications | `https://gotify.<host-public-url>` (auto), alternative scopée tenant | Notifications push, comptes automatiques, SSO OIDC, jetons personnels |
| `ntfy` | MiniCloud Notify ntfy | Notifications | `https://ntfy.<host-public-url>` (auto), alternative scopée tenant | Notifications push, comptes/ACL de topics personnels, SSO centralisé, jetons personnels |
| `broker` | MiniCloud Message Broker | Communication | `https://broker.<host-public-url>` résolu depuis une unique ressource `messaging/broker` exploitable du tenant (`spec.consoleHost` requis) | Interface simple (compte, endpoints MQTT/WSS/AMQP, résumé, copie/QR, guide) ; console Artemis et SSO admin réservés aux admins ; comptes console par utilisateur ; indisponible sans ressource exploitable |

### 3.2 Les 8 services partagés avec droits dédiés

Permissions RBAC (`internal/rbac/rbac.go`) et droits effectifs renvoyés par
`GET /api/v1/tenants/{tenantUid}/shared-services/access`
(`internal/server/shared_access.go`) :

| Service | Permission requise | Booléen `access` | Backend interne | Configuration serveur (adaptateur) | Portail (même écran) |
| --- | --- | --- | --- | --- | --- |
| `chat` | `shared/chat/use` (`shared/chat/admin` pour l'admin) | `canUse`, `canAdmin`/`chatAdmin`, `adminUrl` admin | Stack officielle Snikket (`snikket-server`, `snikket-web-portal`, `snikket-web-proxy`), HTTP JSON, JID/XMPP, TLS direct 5223, backend `chatbackend` embarqué | `MINICLOUD_CHAT_EMBEDDED`, `_RESOURCE_UID`, `_DOMAIN`, `_PUBLIC_URL`, `_PORTAL_URL`, `_ADMIN_EMAIL` ou `MINICLOUD_CHAT_BACKEND_URL`, `_BEARER_TOKEN`, `_CA_PEM`, `_CA_FILE`, `_DOMAIN` | `/platform/services` → MiniCloud Chat |
| `meet` | `shared/meet/create` | `canCreate` | Jitsi Meet (Prosody/Jicofo/JVB/web), JWT HS256, backend `meetbackend` embarqué | `MINICLOUD_MEET_EMBEDDED`, `_RESOURCE_UID`, `_JVB_ADVERTISE_IPS`, `MINICLOUD_MEET_BACKEND_URL`, `_JWT_SECRET`, `_DOMAIN`, `_PUBLIC_URL`, `_JOIN_BASE_URL`, `_MAX_PARTICIPANTS`, `_DEFAULT_MAX_PARTICIPANTS`, `_BEARER_TOKEN`, `_AUDIENCE`, `_ISSUER`, `_CA_PEM`, `_CA_FILE` | `/platform/services` → MiniCloud Meet |
| `drive` | `shared/drive/use` | `canUse` | Sync-in, HTTP JSON, quota personnel/OIDC | `MINICLOUD_DRIVE_BACKEND_URL`, `_BEARER_TOKEN`, `_CA_PEM` | `/platform/services` → MiniCloud Drive |
| `vpn` | `shared/vpn/connect` | `canConnect` + `canManageOwn` (même permission) | wg-easy / WireGuard | `MINICLOUD_VPN_BACKEND_URL`, `_ENDPOINT`, `_SERVER_PUBLIC_KEY`, `_DNS`, `_ALLOWED_IPS`, `_MAX_PEERS`, `_KEEPALIVE`, `_BEARER_TOKEN`, `_CA_PEM` | `/platform/services` → MiniCloud VPN |
| `git` | `shared/git/use` | `canUse` | Forgejo SaaS (bridge HTTP) | `MINICLOUD_GIT_BACKEND_URL`, `_BEARER_TOKEN`, `_CA_PEM` | `/platform/services` → MiniCloud Git |
| `gotify` | `shared/notify/use` | `canUse` | Gotify fédéré + OIDC natif | `MINICLOUD_GOTIFY_BACKEND_URL`, `_ADMIN_USER`, `_ADMIN_PASSWORD`/`_SECRET`, `_PUBLIC_URL` | `/platform/services` → MiniCloud Notify Gotify |
| `ntfy` | `shared/notify/use` | `canUse` | ntfy fédéré + SSO MiniCloud | `MINICLOUD_NTFY_BACKEND_URL`, `_ADMIN_USER`, `_ADMIN_PASSWORD`/`_SECRET`, `_PUBLIC_URL` | `/platform/services` → MiniCloud Notify ntfy |
| `broker` | `shared/broker/use` (`shared/broker/admin` pour l'admin) | `canUse`, `canAdmin`/`brokerAdmin`, `adminUrl` admin | Console ActiveMQ Artemis via API de gestion Jolokia loopback + ressource `messaging/broker` du tenant | Mot de passe chiffré `secret://shared-services/broker/accounts/{tenantUid}/{principalUid}/password` ; aucune ressource par défaut | `/platform/services` → MiniCloud Message Broker |

`dbstudio` est un service à permission dédiée
(`shared/dbstudio/use` + `databases/read` par ressource) mais **hors cycle de
vie `shared-services`** : pas de registre `shared_service_accounts`, pas de
section de configuration partagée, pas de resynchronisation `shared-services`.
Il est déployé par la ressource `dbstudio/studio` accompagnée de sa base
PostgreSQL de gouvernance `sql/postgresql` (`dbstudio-db` dans le homelab), avec
un enregistrement DNS `db.<tenant>` et une route d'ingress publique. Ses routes
sont `/api/v1/tenants/{tenantUid}/dbstudio/{config,client-secret,connections,status,activity,resync,access}`,
son CLI `minicloudctl platform dbstudio ...` et son exploitation est décrite dans
[`docs/operations/libredb-studio.md`](../operations/libredb-studio.md).
TiDB n'est pas un type de ressource client : il reste réservé à la base de
travail externe du control plane (`--database tidb-external`).

Précisions utiles :

- **Chat** : compte XMPP/JID canonique, groupes/MUC, provisioning via API admin
  Snikket officielle ; contrat HTTP `PUT /accounts/{id}`,
  `POST /accounts/{id}/disable`, `DELETE /accounts/{id}`,
  `POST /accounts/{id}/credential`, `GET /health` ; route MiniCloud
  `POST /api/v1/tenants/{tenant}/shared-services/chat/credential` (JID, mot de
  passe unique, `clientPort: 5223`, `directTls: true`, `portalUrl`, URLs
  BOSH/WebSocket) ; métadonnées persistantes via `GET .../chat/me`, mot de passe
  applicatif via `POST .../chat/application-password` (affiché une seule fois),
  SSO via `GET .../chat/sso` (bouton **Ouvrir le portail Snikket**) et lien admin
  serveur via `GET .../chat/admin` (`shared/chat/admin`, rôle app admin Chat ou
  admin tenant), qui passe par la passerelle `/minicloud-admin` puis ouvre
  directement `/admin/`. Le bouton **Ouvrir MiniCloud Chat** ouvre le panneau
  simple `/platform/services?service=chat`. Le mode embarqué déploie la stack Snikket dans un pod
  `minicloud-sidecar chat-backend` avec web sur `127.0.0.1:18092`, API TLS sur
  `127.0.0.1:18094`, c2s direct TLS sur `127.0.0.1:18093` et stream public
  Corvus 5223/TLS direct + SRV XEP-0368 et hôtes `groups.chat`/`share.chat`.
- **Meet** : durée 5 à 480 min, défaut 60 min ; 100 participants par défaut, limite
  homelab 100 (`internal/sharedservices/meet.go:26-37`). Le mode embarqué déploie Jitsi
  (web/Prosody/Jicofo/JVB) dans un pod `minicloud-sidecar meet-backend` avec web sur
  `127.0.0.1:18084`, API TLS sur `127.0.0.1:18091`, JVB `10000/udp` publié et route
  ingress `meet.<host-public-url>` vers Jitsi ; voir `docs/operations/shared-services.md`.
  Routes API :
  `POST/GET /shared-services/meet/meetings` (GET limité aux réunions propres et
  actives avec `shared/meet/create` seul, tenant-wide avec `settings/read` ou
  `settings/manage` ; exclut les expirées par défaut, `?includeExpired=true`
  réservé `settings/manage`), `GET/PATCH/DELETE .../meetings/{uid}`,
  alias `POST .../{uid}/revoke`, lobby `GET .../{uid}/lobby`,
  `POST .../lobby/{requestId}/approve|deny` et `POST .../meet/meetings/cleanup`.
  Création, détail, PATCH, révocation et modération exigent un principal
  **utilisateur** (`p.Kind=user`), un service principal reçoit `403`. Le
  propriétaire (ou `settings/manage`) modère le lobby ; les autres utilisateurs et
  invités reçoivent `403` et un invité ne peut jamais s'auto-admettre. Le
  JWT/URL modérateur n'est renvoyé qu'à la création (copiable comme secret, jamais
  listé ni en QR) et le portail masque cartes/liens à `expiresAt`.
- **Drive** : quota personnel par défaut 10 Gio (`internal/sharedservices/drive.go:11-24`),
  champs `personalSpace: true`, `oidc: true`. La ressource catalogue `storage/drive`
  reste un drive dédié distinct du service partagé `drive`.
- **VPN** : self-service WireGuard, pairs personnels isolés par utilisateur ; routes
  `GET/POST /shared-services/vpn/peers`,
  `GET .../peers/{peer}/config` (alias `GET .../vpn/config/{peer}`),
  `DELETE .../peers/{peer}` (`internal/server/shared_vpn.go`).
  Clé privée/configuration uniquement à la création ou via `config`, jamais dans les
  listes/audit ; configuration persistée chiffrée (`SecretRef`) et cache mémoire.
  DNS par défaut des nouvelles configurations :
  `1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16`. Sans configuration, les routes
  peers répondent `503 shared_service_unavailable`.
- **Message Broker** : service `broker` adossé à l'unique ressource
  `messaging/broker` exploitable (`provisioningState = Succeeded`) du tenant.
  Comptes console Artemis par utilisateur actif (`mc-<hash>`), mot de passe
  chiffré dans KeyVault, révélé via `GET .../broker/credential` et rotatable via
  `POST .../broker/application-password` (`Cache-Control: no-store`, jamais dans
  `me`, `accounts`, audit ou logs). `/broker/me` expose aussi les endpoints
  publiés (MQTT/WSS/AMQP) et un résumé files/topics/adresses ; le SSO console
  (`GET .../broker/sso`), la liste `accounts` et le lien **Administration
  Artemis** sont réservés aux admins (`shared/broker/admin`, rôle app admin
  Broker ou `owner`) ; **Ouvrir MiniCloud Message Broker** ouvre pour tous le
  panneau simple `/platform/services?service=broker`. Sans ressource exploitable : `/me` renvoie
  `available: false`/`Unavailable`, révélation/rotation `503` et aucun compte
  n'est créé. Le champ `spec.consoleHost` (distinct de `host`, contrôlé à
  l'admission et globalement unique) expose la console (`broker.<domain>)` ;
  sans lui, `host` reste dédié au MQTT/WSS (`mqtt.<domain>`) et la console
  n'est pas publiée.

Références adaptateurs : `internal/sharedservices/adapters.go:1-9` (backends),
`internal/sharedservices/runtime.go:21-99` (injection/config),
`internal/server/shared_services_lifecycle.go:84-124` (variables d'environnement),
`internal/server/shared_meet.go:134-190`, `internal/server/shared_vpn.go:125-190`.

### 3.3 Comptes, configuration et réconciliation des services partagés

#### Comptes automatiques

- Le registre `shared_service_accounts` crée **8 comptes par utilisateur** (`chat`, `meet`,
  `drive`, `vpn`, `git`, `gotify`, `ntfy`, `broker`) via
  `syncSharedServiceAccountsForPrincipal` (`internal/store/shared_services.go`) ;
  seuls les principaux `kind=user` sont concernés. `externalId` déterministe :
  `<tenantUid>:<subject|uid>@<service>.minicloud` (`internal/store/shared_services.go:52-60`).
- Cycle de vie **asynchrone** : création/mise à jour/désactivation/suppression de
  l'utilisateur écrivent l'état désiré dans le registre (accès MiniCloud révoqué
  immédiatement et tombstone `Deleted` à la suppression) ; le job persistant
  `directory-sync-shared` (scope `tenant:<uid>/service:<service>`, 30 s, lot 500,
  curseur/backoff/reprise) backfill les comptes manquants et projette profil,
  groupes effectifs et rôles vers les adaptateurs configurés. Un service sans
  adaptateur est `skipped` sans échec. Les mutations utilisateur (création/mise
  à jour/désactivation/suppression) n'appellent pas synchroniquement un
  adaptateur. Restent synchrones les routes d'administration explicites de
  resynchronisation (`POST .../shared-services/{service}/accounts/resync` et
  alias, `POST .../shared-services/resync`), les endpoints de mot de passe
  applicatif/credential (Chat, Gotify, ntfy, Broker) et les opérations
  self-service de pair VPN ou de révélation/rotation de mot de passe Broker,
  qui appellent l'adaptateur/backend pendant la requête.
- API : `GET /api/v1/tenants/{tenantUid}/shared-services/{service}/accounts` en
  **lecture seule**, permission `settings/read`, sans secret ni clé privée
  (`internal/server/shared_service_accounts.go`). Aucune route de création/mise à jour/
  désactivation manuelle de compte.

#### Configuration persistée

- Section de réglage versionnée `shared-services`, avec `ETag`/`If-Match` (conflit
  `409` sur version obsolète) ; valeurs par défaut par service `enabled: true`,
  `autoProvision: true` (`internal/server/shared_services_admin.go:67-85`).
- Routes : `GET|PUT|DELETE /api/v1/tenants/{tenantUid}/shared-services/config` et
  `.../shared-services/{service}/config` (`service` ∈ `chat|meet|drive|vpn|git|gotify|ntfy|broker`).
  Lecture `settings/read`, écriture/reset `settings/manage`, audit
  `shared.services.config.update` / `shared.services.config.delete` sans secret.
  Champs sensibles (`secret`, `password`, `token`, `private*`, `credential`, `apikey`,
  `jwt`, etc.) refusés en `422` (`docs/operations/shared-services.md:15-45`).
- Les routes `GET|PUT /api/v1/platform/services/{service}` et
  `POST /api/v1/platform/services/{service}/resync` acceptent les 8 services
  partagés (`chat`, `meet`, `drive`, `vpn`, `git`, `gotify`, `ntfy`, `broker`).

#### Resynchronisation

- Routes : `POST /api/v1/tenants/{tenantUid}/shared-services/{service}/accounts/resync`
  avec alias `.../accounts/reconcile`, `.../resync`, `.../reconcile`, plus
  `POST .../shared-services/resync` (tous) et
  `POST /api/v1/platform/services/{service}/resync` (`internal/server/shared_services_admin.go:51-64`).
- Sans runtime/adaptateur configuré, la resync renvoie `status: not_configured` sans
  échec ; sinon elle synchronise les comptes existants du registre (`rt.Sync`) et
  appelle `ReconcileService` ; le backfill des comptes manquants est assuré par le
  job `directory-sync-shared`.
- Audit `shared.services.resync` sans secret ; erreurs d'adaptateur expurgées avant
  rapport/audit (`internal/controller/shared_services.go:47-65,144-165`).
- Limite : `DELETE .../config` réinitialise aux défauts mais n'efface pas physiquement la
  section ; le reset n'est pas exposé explicitement dans le portail, la CLI ou Terraform
  (`docs/operations/shared-services.md:47-60`).

#### Surfaces par outil

| Surface | API / CLI | Portail | OpenTofu |
| --- | --- | --- | --- |
| Accès effectifs | `GET .../shared-services/access` ; CLI `minicloudctl platform access` | `/platform/services` → bloc « Mes accès aux services » | data source `minicloud_shared_service_access` |
| Comptes (lecture) | `GET .../shared-services/{service}/accounts` ; CLI `platform shared-accounts --service ...` | `/platform/services` → registre/panneaux des 8 services partagés (Chat, Meet, Drive, VPN, Git, Gotify, ntfy, Broker) | data source `minicloud_shared_service_accounts` |
| Config | `GET/PUT/DELETE .../shared-services[/{service}]/config` ; CLI `platform config list\|get\|set` | `/platform/services` → panneau « Configuration persistée » (enabled, autoProvision, maxParticipants, defaultQuota, endpoint, resync) | ressource `minicloud_shared_service`, data source `minicloud_shared_service_configs` |
| Resync | `POST .../resync` ; CLI `platform resync [--service ...\|all]` | boutons « Resynchroniser les comptes » / « Resynchroniser tous » | ressource `minicloud_shared_service_resync` |
| Réunions Meet | `.../meet/meetings`, `.../lobby`, `.../cleanup` ; CLI `platform meet list\|create\|show\|delete` | `/platform/services` → section « Réunions » (liste, création, détail/édition, révocation, lobby Admettre/Refuser, expiration) | ressource `minicloud_meet_meeting`, data source `minicloud_meet_meetings` (jeton utilisateur requis) |
| Pairs VPN | `.../vpn/peers` ; CLI `platform vpn status`, `platform vpn peers list\|create\|config\|revoke` | `/platform/services` → « Accès VPN self-service » (état, compte, pairs, config WireGuard, révocation) | ressource `minicloud_vpn_peer`, data source `minicloud_vpn_peers` |

Références portail : `portal/src/lib/Portal.svelte:62,159-175,190-343`,
`portal/src/lib/screens/PlatformServicesScreen.svelte:115-435`. Références CLI/OpenTofu :
`internal/cli/commands_core.go:736-1030`, `internal/cli/commands_platform_surfaces.go`,
`provider-opentofu/main.go:20-73` (`minicloud_shared_service`,
`minicloud_shared_service_resync`, `minicloud_meet_meeting`, `minicloud_vpn_peer`,
data sources associées).

### 3.4 Surfaces hors catalogue (à ne pas confondre avec des types)

- **Coffres & clés / KeyVault unifiés** : `/api/v1/tenants/{tenantUid}/keyvault/vaults`
  (inventaire/détail/historique), data plane `/api/v1/keyvault/{vault}/...` et
  **alias de compatibilité** `/api/v1/tenants/{tenantUid}/vault/sets` (ressource
  OpenTofu `minicloud_vault_set`). Les coffres plateforme (ex-vault sets), les
  ressources `security/keyvault` (`minicloud_vault_secret`) et les coffres internes
  `secret://` partagent le même dépôt chiffré et le même écran unifié `/vault`
  (**Coffres & clés**, onglets Secrets/Clés/Certificats/Historique/Accès). Il n'y a
  plus deux concepts distincts de coffre.
- **Transit keys** : pas de type catalogue `security/transit-key`. API
  `/api/v1/tenants/{tenantUid}/transit/keys` (et encrypt/decrypt/rewrap), CLI
  `minicloudctl transit keys ...`, ressource OpenTofu `minicloud_transit_key`
  (`internal/server/server.go:429-436`, `provider-opentofu/main.go:60`,
  `docs/administration.md:619-656`). Le homelab ne déclare aucune clé transit.
- **Gateways réseau SQL/cache** : routes `/api/v1/gateways...` montées via
  `RegisterGatewayRoutes`, sans type catalogue ni surface portail/OpenTofu dédiée
  (`docs/reference/admin-surface-matrix.md:31`).
- **Messagerie HTTP et DNS management** : API cloud-compat
  `/api/v1/messaging/...` et `/api/v1/dns/zones/...` ; surfaces portail dans
  `/platform/messaging-dns`, OpenTofu `minicloud_messaging_*`,
  `minicloud_dns_zone`/`minicloud_dns_record_set`. Ce ne sont pas des types catalogue
  supplémentaires (`docs/reference/admin-surface-matrix.md:44-47`).
- **Données KeyVault cloud-compat** : chemin passerelle
  `/api/v1/keyvault/{vault}/secrets|keys|certificates`, sans type catalogue dédié.

## 4. Ce que déclare et utilise exactement le homelab

### 4.1 Couche `bootstrap/`

Fichier : `examples/homelab/bootstrap/main.tf`. Variables par défaut :
`bootstrap/variables.tf`.

| Ressource OpenTofu | Ligne | Rôle | Déclenchée par défaut ? |
| --- | ---: | --- | --- |
| `minicloud_host_installation.this` | 16 | Installe la release, service systemd, options listen/ingress/ACME/DNS/public_ip/database_mode | Oui |
| `minicloud_host_setup.this` | 58 | Échange le token d'amorçage, crée tenant + service principal owner, écrit `provider-credentials.json` (`0600`) | Oui |
| `minicloud_host_backup_repo.this` | 68 | Dépôt de sauvegarde hôte | Non par défaut : `enable_host_backups = false` (`bootstrap/variables.tf:276-280`) |
| `minicloud_host_backup_snapshot.this` | 81 | Snapshot initial piloté par `host_backup_triggers` | Non par défaut (`enable_host_backups`) |
| `minicloud_host_restore.this` | 92 | Restauration one-shot | Non par défaut : `enable_host_backups` **et** `host_restore_snapshot_id != ""` (`bootstrap/variables.tf:343-347`) |

`bootstrap/` ne déclare aucun type de ressource du catalogue MiniCloud : il s'agit de
l'installation hôte et de l'amorçage du tenant/credentials. Le provider `minicloud` de
cette couche utilise uniquement le bloc `host` (transport `local` ou `ssh`).

### 4.2 Couche `platform/`

Fichier : `examples/homelab/platform/main.tf`. Le provider lit automatiquement
`provider-credentials.json` via le même bloc `host` (ou utilise `api_*` explicites).
Le homelab déclare **13 blocs `minicloud_resource`** (11 types publics + l'alias masqué
`storage/s3`), rattachés au projet `homelab` et aux groupes `data` et `apps` (souscription
`homelab`, plan `standard` par défaut), dont `dbstudio-db` (`sql/postgresql` de
gouvernance) et `dbstudio` (`dbstudio/studio`). Références :
`examples/homelab/platform/main.tf`.

#### Organisation

| Ressource | Nom / valeur | Ligne |
| --- | --- | ---: |
| `minicloud_subscription.homelab` | `name = var.tenant` (`homelab`), `plan = var.subscription_plan` (`standard`) | 28-31 |
| `minicloud_project.homelab` | `homelab` dans la souscription `homelab` | 33-36 |
| `minicloud_resource_group.data` | `data` | 38-41 |
| `minicloud_resource_group.apps` | `apps` | 43-46 |
| Data `minicloud_tenant.current` | `name = var.tenant` | 21-23 |

#### Identité et accès

| Ressource | Détail | Ligne |
| --- | --- | ---: |
| `minicloud_user.admin` | `homelab-user`, email `var.local_user_email`, mot de passe sensible `var.admin_password`, `disabled = false` | 51-56 |
| `minicloud_group.admins` / `users` | Groupes `admins` et `users` (lecture seule non partagée) | 58-64 |
| `minicloud_group.{chat_users,meet_users,drive_users,git_users,notify_users,vpn_users,dbstudio_users,broker_users}` | Groupes de service dédiés (`chat-users`, `meet-users`, `drive-users`, `git-users`, `notify-users`, `vpn-users`, `dbstudio-users`, `broker-users`) | 66-96 |
| `minicloud_group_member.admin_in_admins` | `homelab-user` membre de `admins` | 98-101 |
| `minicloud_role.homelab_reader` | Rôle personnalisé `homelab-reader` non partagé : `resources/read`, `quotas/read`, `audit/read`, `vault/read` | 103-106 |
| `minicloud_role.{chat_user,meet_user,drive_user,git_user,notify_user,vpn_user,dbstudio_user,broker_user}` | Rôles personnalisés par service avec la permission `shared/*` du service (`shared/chat/use`, `shared/meet/create`, `shared/drive/use`, `shared/git/use`, `shared/notify/use`, `shared/vpn/connect`, `shared/broker/use`) ; `dbstudio_user` ajoute `databases/read` pour les connexions SQL en lecture seule | 108-146 |
| `minicloud_role_assignment.admins_owner` | Groupe `admins` → rôle `owner`, portée tenant (admin global) | 148-153 |
| `minicloud_role_assignment.users_reader` | Groupe `users` → `homelab-reader`, portée tenant | 155-160 |
| `minicloud_role_assignment.{chat_users,meet_users,drive_users,git_users,notify_users,vpn_users,dbstudio_users,broker_users}` | Chaque groupe de service → son rôle personnalisé, portée tenant | 162-216 |
| `minicloud_application.forgejo` | OIDC confidentiel, `trusted = true`, redirect `https://git.<domain>/user/oauth2/minicloud/callback`, scopes `openid profile email groups`, `required_permission = "shared/git/use"` | 218-225 |
| `minicloud_application.drive` | OIDC confidentiel, `trusted = true`, redirect `https://drive.<domain>/api/auth/oidc/callback`, mêmes scopes, `required_permission = "shared/drive/use"` | 227-234 |
| `minicloud_application_role.{forgejo_read,forgejo_write,forgejo_admin,drive_user,drive_admin}` | Rôles applicatifs `read`/`write`/`admin` Forgejo et `user`/`admin` Drive | 236-276 |
| `minicloud_application_role_mapping.{admins_forgejo_admin,git_users_forgejo_write,admins_drive_admin,drive_users_drive_user}` | Mappings `admins -> admin` et `git-users -> write` (Forgejo) / `drive-users -> user` (Drive) | 254-288 |

#### KeyVault et secrets

- Ressource catalogue `security/keyvault`, nom **`secrets`**, groupe `data`, plan
  `standard`, spec `{"tier":"standard"}`, tags `role=secrets`
  (`examples/homelab/platform/main.tf:293-302`).
- 7 ressources `minicloud_vault_secret` rattachées à ce KeyVault (actions
  `put-secret`/`rotate-secret` côté KeyVault) :

| Secret KeyVault | Source de la valeur | Ligne |
| --- | --- | ---: |
| `forgejo-admin-password` | `var.forgejo_admin_password` | 304-310 |
| `forgejo-oidc-secret` | `minicloud_application.forgejo.client_secret` | 312-318 |
| `drive-admin-password` | `var.drive_admin_password` | 320-326 |
| `drive-oidc-secret` | `minicloud_application.drive.client_secret` | 328-334 |
| `sql-app-password` | `var.sql_app_password` | 336-342 |
| `messaging-app-password` | `var.messaging_app_password` | 344-350 |
| `messaging-client-secret` | `var.messaging_client_secret` | 352-358 |

#### Ressources catalogue déclarées (13 `minicloud_resource`)

| Bloc TF | `provider_type` / `type` | Nom catalogue | Groupe | Plan | Spec / particularités |
| --- | --- | --- | --- | --- | --- |
| `minicloud_resource.keyvault` | `security` / `keyvault` | MiniCloud KeyVault | `data` | `standard` | `tier=standard` |
| `minicloud_resource.sql` | `sql` / `postgresql` | MiniCloud SQL PostgreSQL | `data` | `small` | `image=var.sql_image` (`postgres:17`), `version=17`, `storageGb=20`, `exposure=private`, `vault=secrets`, base `app`, utilisateur `app` privilèges `ALL`, `passwordSecret=sql-app-password` |
| `minicloud_resource.dbstudio_governance` | `sql` / `postgresql` | MiniCloud SQL PostgreSQL | `data` | `small` | PostgreSQL 17 de gouvernance/stockage LibreDB, nom `dbstudio-db`, `storageGb=10`, `exposure=private` ; exclue de la projection DB Studio |
| `minicloud_resource.dbstudio` | `dbstudio` / `studio` | MiniCloud Database Studio | `apps` | `small` | image LibreDB 2.5.0, `storageGb=5`, `exposure=public`, `host=db.<tenant>.<domain>`, `governanceDatabase=dbstudio-db`, `schema=bridge`, `instanceId=studio-<tenant>` |
| `minicloud_resource.s3` | `storage` / `s3` | **MiniCloud S3 (legacy)** — alias masqué | `data` | `small` | `image=var.s3_image` (MinIO), `storageGb=50`, `exposure=private`, buckets `assets` (`versioning=true`) et `backups` (`versioning=false`) |
| `minicloud_resource.dns` | `network` / `dns-zone` | MiniCloud DNS | `data` | `standard` | `domain=var.domain` (`home.lab` par défaut) |
| `minicloud_resource.forgejo` | `dev` / `git` | MiniCloud Git (Forgejo) | `apps` | `small` | `image/version` vars, `storageGb=20`, `exposure=public`, `host=git.<domain>`, `vault=secrets`, `admin` (`root`, email, `forgejo-admin-password`), `oidc` (`minicloud`, issuer `/identity/<tenant>/v1`, client app Forgejo, `forgejo-oidc-secret`, scopes) | 548-580 |
| `minicloud_resource.drive` | `storage` / `drive` | MiniCloud Drive (Sync-in) | `apps` | `small` | `image/version` vars, `storageGb=20`, `exposure=public`, `host=drive.<domain>`, `vault=secrets`, `drive={name=drive, quotaGb=20}`, `admin` (`root`, `drive-admin-password`), `oidc` (app Drive, `drive-oidc-secret`) | 582-615 |
| `minicloud_resource.notify` | `notify` / `notify` | MiniCloud Notify | `apps` | `small` | `storageGb=2`, `exposure=private` ; canal `minicloud_notify_channel.ops` type `webhook` cible `https://hooks.<domain>/minicloud` | 617-638 |
| `minicloud_resource.broker` | `messaging` / `broker` | MiniCloud Messaging (Artemis) | `apps` | `small` | `image/version` vars, `storageGb=10`, `exposure=public`, `host=mqtt.<domain>`, `consoleHost=broker.<domain>`, `edge={profile="streaming"}`, `tls=true`, `vault=secrets`, utilisateur `app` readwrite, client `device` readwrite, adresse `events` pubsub, file `jobs` read, topic `events` | 640-676 |
| `minicloud_resource.vpn` | `network` / `vpn` | MiniCloud VPN (wg-easy) | `apps` | `small` | `image/version` vars, `storageGb=1`, `exposure=public`, `host=vpn.<domain>`, serveur `port=51820`, `network=10.8.0.0/24`, `dns=["1.1.1.1"]`, pair `laptop` `10.8.0.2` | 678-703 |
| `minicloud_resource.web` | `web` / `static` | MiniCloud Web (Caddy) | `apps` | `small` | `image/version` vars, `storageGb=1`, `exposure=public`, `host=var.domain`, fichiers `index.html`, `assets/app.js` | 705-724 |
| `minicloud_resource.portal` | `compute` / `container-app` | MiniCloud Container App | `apps` | `small` | `image=var.portal_image` (`caddy`), `port=80`, `exposure=public`, `host=portal.<domain>`, fichier `usr/share/caddy/index.html` | 726-743 |

#### DNS : zone et enregistrements réellement déclarés

Zone `network/dns-zone` `internal` (`domain = var.domain`), puis **9** blocs
`minicloud_dns_record` de type `A`, TTL `300`, valeur `var.public_ip` :

| Enregistrement | Nom |
| --- | --- |
| `minicloud_dns_record.git` | `git` |
| `minicloud_dns_record.drive` | `drive` |
| `minicloud_dns_record.mqtt` | `mqtt` |
| `minicloud_dns_record.broker` | `broker` |
| `minicloud_dns_record.vpn` | `vpn` |
| `minicloud_dns_record.dbstudio` | `db.<tenantUid>` |
| `minicloud_dns_record.cloud` | `cloud` |
| `minicloud_dns_record.portal` | `portal` |
| `minicloud_dns_record.root` | `@` |

Le HCL fait foi : **il n'y a pas d'enregistrement `www`**, ni d'ancien hôte
`files`.

#### Exploitation : sauvegarde et réglages

| Ressource | Détail | Ligne |
| --- | --- | ---: |
| `minicloud_resource_backup.sql` | Sauvegarde durable de la ressource SQL (`provider_type=sql`, `type/name` repris de `minicloud_resource.sql`), `triggers={reason=var.backup_trigger}` (`initial`), `retain_on_destroy=var.retain_backups` (`false`) | 748-757 |
| `minicloud_setting.autonomy` | Section `autonomy` : `reconcileIntervalSeconds=30`, `autoHeal=true`, `autoBackup=true`, `backupIntervalHours=24`, `operationRetentionDays=30` | 759-768 |
| `minicloud_setting.backup` | Section `backup` : `destination=local`, `schedule=daily` | 770-776 |
| `minicloud_setting.quotas` | Section `quotas` : `maxResources=100`, `maxCPUMillicores=4000`, `maxMemoryMB=8192`, `maxStorageGB=500` | 778-786 |

Les images/versions par défaut sont dans `examples/homelab/platform/variables.tf` :
PostgreSQL 17, MinIO `RELEASE.2025-09-07T16-13-09Z`, Forgejo 13, Sync-in `2.7.1`,
Artemis 2.57.0, wg-easy 15, LibreDB Studio 2.5.0, Caddy 2.10-alpine (Web et
Container App). Test de garde du HCL : `provider-opentofu/example_test.go`
(`TestHomelabExampleDeclarativeHCL`).

### 4.3 Ce que le homelab ne déclare pas

- **Aucun service partagé** `chat`, `meet`, `drive`, `vpn` n'est configuré dans le HCL
  (`examples/homelab/platform/main.tf` ne contient ni `minicloud_shared_service`, ni
  `minicloud_shared_service_resync`, ni `minicloud_vpn_peer`, ni
  `minicloud_meet_meeting`). Les ressources `storage/drive` et `network/vpn` du homelab
  sont des ressources **dédiées de souscription**, distinctes des services partagés
  plateforme `drive` et `vpn`.
- **Aucun type catalogue public non utilisé** : `sql/mariadb`, `cache/valkey`,
  `cache/memcached`, `storage/object`, `office/eurooffice`. En particulier, le
  homelab utilise l'alias masqué `storage/s3` et non le type public unifié
  `storage/object`.
- **Aucun autre alias masqué** : `sql/mysql`, `db/postgresql`, `db/redis`,
  `messaging/artemis`, `messaging/eventbroker`, `messaging/mqtt`, `notify/gotify`.
- **Aucune surface hors catalogue** : pas de `minicloud_vault_set`,
  `minicloud_transit_key`, `minicloud_user_assigned_identity`,
  `minicloud_database_credential`, `minicloud_messaging_queue/topic/subscription`,
  `minicloud_dns_zone`/`minicloud_dns_record_set`, ni de configuration de gateway.
- **Sauvegardes hôte** : non déployées par défaut ; il faut `enable_host_backups = true`
  et une passphrase/fichier de passphrase pour activer
  `minicloud_host_backup_repo` et `minicloud_host_backup_snapshot` ; `minicloud_host_restore`
  exige en plus `host_restore_snapshot_id`.

## 5. Tableau récapitulatif : disponible / partagé / utilisé / non utilisé

### 5.1 Types catalogue

| Statut | Identifiants exacts |
| --- | --- |
| **Disponibles publics (16)** | `sql/postgresql`, `sql/mariadb`, `dbstudio/studio`, `cache/valkey`, `cache/memcached`, `storage/object`, `storage/drive`, `office/eurooffice`, `dev/git`, `web/static`, `messaging/broker`, `network/dns-zone`, `network/vpn`, `security/keyvault`, `compute/container-app`, `notify/notify` |
| **Disponibles masqués/legacy (8)** | `sql/mysql`, `db/postgresql`, `db/redis`, `storage/s3`, `messaging/artemis`, `messaging/eventbroker`, `messaging/mqtt`, `notify/gotify` |
| **Utilisés par le homelab (12)** | `security/keyvault`, `sql/postgresql`, `dbstudio/studio`, `storage/s3` *(masqué)*, `network/dns-zone`, `dev/git`, `storage/drive`, `notify/notify`, `messaging/broker`, `network/vpn`, `web/static`, `compute/container-app` |
| **Publics NON utilisés par le homelab (5)** | `sql/mariadb`, `cache/valkey`, `cache/memcached`, `storage/object`, `office/eurooffice` |
| **Masqués NON utilisés par le homelab (7)** | `sql/mysql`, `db/postgresql`, `db/redis`, `messaging/artemis`, `messaging/eventbroker`, `messaging/mqtt`, `notify/gotify` |

### 5.2 Services plateforme / partagés

| Statut | Identifiants exacts |
| --- | --- |
| **Services plateforme disponibles (16)** | `control-plane`, `identity`, `edge`, `ingress`, `vault-pool`, `dns-pool`, `notify-pool`, `dbstudio`, `chat`, `meet`, `vpn`, `git`, `drive`, `gotify`, `ntfy`, `broker` |
| **Services partagés avec permissions dédiées (8)** | `chat` (`shared/chat/use`), `meet` (`shared/meet/create`), `drive` (`shared/drive/use`), `vpn` (`shared/vpn/connect`), `git` (`shared/git/use`), `gotify`/`ntfy` (`shared/notify/use`), `broker` (`shared/broker/use`) |
| **Service plateforme avec permissions dédiées (1)** | `dbstudio` (`shared/dbstudio/use` + `databases/read`), déployé via `dbstudio/studio` + `sql/postgresql`, sans comptes ni config `shared-services` |
| **Services partagés configurés par le HCL du homelab** | **Aucun** (pas de `minicloud_shared_service`, pas de comptes/réunions/pairs partagés déclarés) |
| **Écrans portail des services partagés** | `/platform/services` (`PlatformServicesScreen`) pour les 8 + panneau `dbstudio` + santé/PKI ; `/platform/messaging-dns` pour messagerie HTTP/DNS uniquement |

## 6. Navigation, routes et écrans du portail

Source : `portal/src/lib/portalRoutes.ts:1-155`,
`portal/src/lib/Portal.svelte:1231-1301`, `portal/src/lib/components/Sidebar.svelte:9-17`.
En l'absence d'authentification, toutes les URL affichent l'écran de **Connexion**
(Session MiniCloud Identity ou service principal) au lieu du routeur interne
(`portal/src/lib/Portal.svelte:1231-1247`).

### 6.1 Barre latérale (7 entrées)

| Libellé | Chemin | Section active |
| --- | --- | --- |
| Accueil | `/` | `overview` |
| Ressources | `/resources` | `resources` |
| Organisation | `/organization/projects` | `organization` |
| Identité & accès | `/identity/users` | `identity` |
| Coffres & clés | `/vault` | `vault` |
| Plateforme | `/platform/services` | `platform` |
| Messagerie & DNS | `/platform/messaging-dns` | `platformMessagingDNS` |

### 6.2 Routes canoniques (19 noms de route)

| Nom de route | Chemin | Titre | Composant | Contenu affiché / usage capture |
| --- | --- | --- | --- | --- |
| `overview` | `/` | Accueil | `OverviewScreen` | Bonjour + périmètre tenant/souscription actif, compteurs projets/ressources, alerte opérations en échec, ressources récentes, opérations récentes, raccourcis |
| `resources` | `/resources` (query `q`, `type`) | Ressources | `ResourcesScreen` | Explorateur : recherche nom/UUID, filtres type/état/projet/groupe, tableau nom/type/état/groupe |
| `resourceCreate` | `/resources/new` | Créer une ressource | `ResourceCreateScreen` | Formulaire type (catalogue visible), projet/groupe, nom, plan, spec JSON avancée |
| `resource` | `/resources/<uid>` | Ressource | `ResourceDetailScreen` | Fiche ressource ; onglets Vue d'ensemble, Actions, Secrets, Credentials DB, Accès & identité, Activité ; export Terraform, suppression |
| `architecture` | `/resources/architecture` (query `select`, `view=logical\|cloud`) | Architecture | `ArchitectureScreen` | Graphe logique/cloud des ressources de la souscription, filtres, sélection, endpoints/relations |
| `subscriptions` | `/organization/subscriptions` | Souscriptions | `OrganizationSubscriptionsScreen` | Souscriptions du tenant, plan/état, activation/création/suppression |
| `projects` | `/organization/projects` | Projets | `OrganizationProjectsScreen` | Projets de la souscription active, nombre de groupes/ressources |
| `project` | `/organization/projects/<project>` | Projet | `OrganizationProjectScreen` | Groupes de ressources du projet, nombre de ressources, création/suppression |
| `identityUsers` | `/identity/users` | Utilisateurs | `IdentityUsersScreen` | Comptes locaux/fédérés, groupes, MFA, création/édition/mot de passe/suppression |
| `identityGroups` | `/identity/groups` | Groupes | `IdentityGroupsScreen` | Groupes locaux/claims OIDC, membres, ajout/retrait |
| `identityApplications` | `/identity/applications` | Applications | `IdentityApplicationsScreen` | Applications OIDC (public PKCE/confidentiel, trusted, redirects, scopes), création |
| `identityApplication` | `/identity/applications/<clientId>` | Application | `IdentityApplicationScreen` | Détail application : rôles applicatifs, mappings groupe → rôle, config, rotation secret, suppression |
| `identityRoles` | `/identity/roles` | Rôles & attributions | `IdentityRolesScreen` | Onglets Attributions et Rôles (intégrés/personnalisés), création rôle/attribution |
| `identityManagedIdentities` | `/identity/managed-identities` | Identités managées | `IdentityManagedIdentitiesScreen` | Identités système des ressources, groupes, attributions directes |
| `vault` | `/vault`, `/vault/sets` (alias), `/vault/{uid}?tab=...` | Coffres & clés | `VaultScreen` | **KeyVault unifié** : liste tous les coffres plateforme/ressources/internes, onglets Secrets, Clés, Certificats, Historique, Accès ; création/révélation/rotation/suppression selon `vault/read|write|reveal`, valeurs jamais listées (`SecretReveal`), alias `/vault/sets` compatible |
| `platformServices` | `/platform/services` | Services MiniCloud | `PlatformServicesScreen` | 16 services par catégorie, accès effectifs, inspecteur/endpoints, panneaux simples Chat/Meet/Drive/Git/Notify (copie/QR/guides), Broker simple (endpoints MQTT/WSS/AMQP, résumé, admin Artemis gated), comptes, config persistée + resync, VPN self-service, DBStudio, santé, PKI |
| `platformMessagingDNS` | `/platform/messaging-dns` | Messagerie & DNS | `MessagingDNSScreen` | Files/topics/subscriptions HTTP messagerie et zones/records DNS ; bandeau de limites (adaptateurs injectables, pas de wire AMQP/MQTT/JMS, sans adaptateur 503) |
| `platformSettings` | `/platform/settings` | Réglages | `PlatformSettingsScreen` | Sections versionnées (`identity`, `autonomy`, `backup`, `quotas`, …), éditeur formulaire/JSON, champs secrets en écriture seule |
| `platformActivity` | `/platform/activity` | Activité | `PlatformActivityScreen` | Sélection projet, onglets Opérations/Audit, détail opération, relance des opérations en échec |

### 6.3 Redirections legacy

`portal/src/lib/portalRoutes.ts:93-108` :

| Ancien chemin | Redirection |
| --- | --- |
| `/architecture` | `/resources/architecture` |
| `/projects` | `/organization/projects` |
| `/catalog` | `/resources/new` |
| `/platform` | `/platform/services` |
| `/settings` | `/platform/settings` |
| `/identity` | `/identity/users` |
| `/activity` | `/platform/activity` |
| `/types/...` | `/resources...` |

### 6.4 Accessibilité réelle des écrans

Dans l'état actuel du code, la Sidebar ne contient que 7 entrées. Plusieurs routes
existent et sont rendues par `Portal.svelte` mais ne sont atteignables que par **URL
directe** ou par un bouton contextuel : `/organization/subscriptions`,
`/identity/groups`, `/identity/applications`, `/identity/applications/<id>`,
`/identity/roles`, `/identity/managed-identities`, `/resources/architecture`,
`/platform/settings`. Les boutons/liens contextuels existants mènent vers :
création de ressource, fiche ressource, détail projet, détail application, activité
(accueil), Services MiniCloud et Messagerie & DNS. Pour les captures, prévoir les URL
directes des écrans non liés.

### 6.5 Écrans clés pour le homelab

| Actif du homelab | Écran portail principal | Remarque |
| --- | --- | --- |
| Souscription/projet/groupes `data`/`apps` | `/organization/projects`, `/organization/projects/homelab` | Groupes listés dans le détail projet ; souscriptions sur `/organization/subscriptions` |
| Utilisateur `homelab-user`, groupes `admins`/`users`, rôle `homelab-reader`, attributions | `/identity/users`, `/identity/groups`, `/identity/roles` | Routes groupes/rôles en URL directe actuellement |
| Applications OIDC `forgejo` et `drive`, rôle `admin` et mapping `admins` | `/identity/applications`, `/identity/applications/<clientId>` | Mapping dans le détail de l'application |
| 13 ressources catalogue (`sql`, `dbstudio_governance`, `dbstudio`, `s3`, `keyvault`, `dns`, `forgejo`, `drive`, `notify`, `broker`, `vpn`, `web`, `portal`) | `/resources`, `/resources/<uid>`, `/resources/architecture` | Explorateur et architecture ; `storage/s3` étant masqué du catalogue public, le portail affiche le type brut `storage/s3` (et la fiche ressource ne résout pas ses actions depuis le catalogue) |
| Secrets KeyVault (`secrets`, 7 clés) | `/vault` (**Coffres & clés**) ou `/resources/<uid>` de la ressource `secrets` → onglet **Coffres & clés** | Même dépôt KeyVault unifié : la ressource et ses secrets apparaissent dans l'inventaire unique, avec onglets Secrets/Clés/Certificats/Historique/Accès ; `/vault` ne se limite plus aux vault sets |
| Enregistrements DNS | Fiche ressource `dns` + `/platform/messaging-dns` | La page Messagerie & DNS expose une surface cloud-compat distincte et affiche ses propres limites ; les records HCL sont dans la ressource `network/dns-zone` |
| Canal Notify `ops` | Fiche ressource `notify` | Les messages/channels sont des actions/outputs de ressource Notify |
| Broker, file `jobs`, topic `events` | Fiche ressource `broker` ; `/platform/messaging-dns` pour management HTTP ; `/platform/services?service=broker` pour l'interface simple et, pour les admins, l'administration Artemis | Interface simple : compte, endpoints MQTT/WSS/AMQP publiés, résumé files/topics/adresses, copie/QR, guide ; console Artemis et SSO admin réservés aux rôles admin ; Écran Messagerie & DNS non relié automatiquement au broker Artemis de la ressource selon son bandeau |
| VPN dédié `vpn` + pair `laptop` | Fiche ressource `network/vpn` | Ne pas confondre avec `MiniCloud VPN` self-service dans `/platform/services` |
| Drive dédié `drive` | Fiche ressource `storage/drive` | Ne pas confondre avec `MiniCloud Drive` partagé dans `/platform/services` |
| Réglages `autonomy`, `backup`, `quotas` | `/platform/settings` | `/settings` redirige vers ce chemin |
| Sauvegarde `minicloud_resource_backup.sql` | Fiche ressource SQL / outputs (`backup_uid`) | Pas d'écran dédié aux sauvegardes dans le portail |
| Activité/audit | `/platform/activity`, onglet Activité d'une ressource | |

## 7. Points de vigilance et écarts documentaires constatés

1. **`storage/s3` utilisé par le homelab est un alias masqué** (nom de métadonnée
   `MiniCloud S3 (legacy)`, contrat `s3@2025.1`, backend MinIO). Le type public unifié
   est `storage/object` (`s3@2026.1`) ; le homelab ne l'utilise pas. Toute capture ou
   documentation doit préciser ce choix ou éviter de présenter `storage/s3` comme le type
   public. Côté portail, `ResourcesScreen` résout le libellé depuis `/api/v1/catalog`
   (liste visible uniquement) et retombe sur `storage/s3` ; `ResourceDetailScreen` résout
   de même le service et les actions depuis ce catalogue public
   (`portal/src/lib/screens/ResourcesScreen.svelte:23-26`,
   `portal/src/lib/screens/ResourceDetailScreen.svelte:29-30`).
2. **DNS du homelab** : l'exemple déclare `git`, `drive`, `mqtt`, `broker`,
   `vpn`, `db.<tenantUid>`, `cloud`, `portal`, `@` ; `broker.<domain>` est la
   console Message Broker (`consoleHost`, distinct de `mqtt.<domain>`). Aucun
   enregistrement `www` ni ancien hôte `files`.
3. **Route Réglages** : `docs/examples/homelab.md` utilise le chemin canonique
   `/platform/settings` ; `/settings` reste une redirection legacy vers ce chemin.
4. **`/vault` = tous les KeyVaults** : `VaultScreen` (écran unifié **Coffres & clés**)
   affiche désormais les coffres plateforme (ex-vault sets), les ressources
   `security/keyvault` et les coffres internes dans une seule liste. Les 7
   `minicloud_vault_secret` du homelab sont des secrets de la ressource
   `security/keyvault` (`minicloud_resource.keyvault`, nom `secrets`), visibles
   via `/vault` ou la fiche ressource → onglet **Coffres & clés** ; `/vault/sets`
   reste un alias de compatibilité.
5. **Services partagés non déployés par le HCL** : la plateforme les expose toujours
   (`platformServices`), mais le homelab ne déclare ni configuration, ni réunions, ni pairs
   VPN partagés. Leur runtime nécessite un adaptateur injecté ou des variables
   `MINICLOUD_*` ; sinon les comptes sont enregistrés côté control plane, la resync
   renvoie `not_configured`, et les routes VPN/Meet peuvent répondre `503`/fallback local.
6. **Routes portail non liées** : plusieurs écrans ne sont pas accessibles depuis la
   Sidebar (voir §6.4) ; prévoir des URL directes pour les captures.
7. **Transit keys et gateways** : ils existent comme surfaces API/CLI/OpenTofu (transit)
   ou API runtime (gateways), mais **il n'existe pas** de type catalogue
   `security/transit-key` ou `gateway` ; ne pas les lister comme services du catalogue.
8. **Meet** : le bouton `Ouvrir MiniCloud Meet` ouvre/focalise l'écran des
   réunions `/platform/services?service=meet` ; le portail expose édition,
   révocation, lobby propriétaire (Admettre/Refuser) et expiration automatique.
   Création/PATCH/révocation/modération exigent un jeton utilisateur (`403` pour un
   service principal) ; un adaptateur externe sans capacité lobby affiche un état
   honnête et le lien modérateur Jitsi de repli.
9. **Message Broker** : interface simple MiniCloud (compte, endpoints
   MQTT/WSS/AMQP publiés, résumé files/topics/adresses, copie/QR, guide) et
   console Artemis `broker.<domain>` adossée à la ressource `messaging/broker` du
   tenant. Comptes par utilisateur auto-provisionnés, mot de passe chiffré
   révélé/roté dans le portail, jamais dans les listes, l'audit ou les journaux ;
   le lien **Administration Artemis**, le SSO console et la liste des comptes sont
   réservés aux admins. Sans ressource exploitable, aucun compte n'est créé.
10. **Git privé et SSO** : Forgejo impose désormais `REQUIRE_SIGNIN_VIEW=true`,
    `DEFAULT_PRIVATE=private`, `FORCE_PRIVATE=true` et la visibilité privée
    utilisateurs/organisations ; chaque `Apply` avec `spec.admin` migre
    idempotemment l'existant en privé (`gitPrivacyReport` en compteurs). Les
    boutons Drive/Git passent par les relais SSO MiniCloud et les applications
    OIDC peuvent déclarer `requiredPermission` pour refuser l'URL directe.

## 8. Inventaire machine-readable compact

```json
{
  "catalog": {
    "public": [
      {"type": "sql/postgresql", "service": "sql@2026.1", "name": "MiniCloud SQL PostgreSQL", "homelab": true},
      {"type": "sql/mariadb", "service": "sql@2026.1", "name": "MiniCloud SQL MariaDB", "homelab": false},
      {"type": "dbstudio/studio", "service": "dbstudio@2026.1", "name": "MiniCloud Database Studio", "homelab": true},
      {"type": "cache/valkey", "service": "cache@2026.1", "name": "MiniCloud Cache Valkey", "homelab": false},
      {"type": "cache/memcached", "service": "cache@2026.1", "name": "MiniCloud Memcached", "homelab": false},
      {"type": "storage/object", "service": "s3@2026.1", "name": "MiniCloud Object Storage", "homelab": false},
      {"type": "storage/drive", "service": "drive@2026.1", "name": "MiniCloud Drive", "homelab": true},
      {"type": "office/eurooffice", "service": "office@2026.1", "name": "MiniCloud Euro-Office Document Server", "homelab": false},
      {"type": "dev/git", "service": "git@2026.1", "name": "MiniCloud Git", "homelab": true},
      {"type": "web/static", "service": "web@2026.1", "name": "MiniCloud Web", "homelab": true},
      {"type": "messaging/broker", "service": "messaging@2026.1", "name": "MiniCloud Messaging", "homelab": true},
      {"type": "network/dns-zone", "service": "dns@2026.1", "name": "MiniCloud DNS", "homelab": true},
      {"type": "network/vpn", "service": "vpn@2026.1", "name": "MiniCloud VPN", "homelab": true},
      {"type": "security/keyvault", "service": "vault@2026.1", "name": "MiniCloud KeyVault", "homelab": true},
      {"type": "compute/container-app", "service": "container-app@2026.1", "name": "MiniCloud Container App", "homelab": true},
      {"type": "notify/notify", "service": "notify@2026.1", "name": "MiniCloud Notify", "homelab": true}
    ],
    "hiddenLegacy": [
      {"type": "sql/mysql", "service": "sql@2025.1", "name": "MiniCloud SQL MySQL (legacy)", "homelab": false},
      {"type": "db/postgresql", "service": "sql@2025.1", "name": "PostgreSQL (legacy)", "homelab": false},
      {"type": "db/redis", "service": "cache@2025.1", "name": "MiniCloud Cache (legacy)", "homelab": false},
      {"type": "storage/s3", "service": "s3@2025.1", "name": "MiniCloud S3 (legacy)", "homelab": true},
      {"type": "messaging/artemis", "service": "messaging@2025.1", "name": "MiniCloud Messaging (legacy)", "homelab": false},
      {"type": "messaging/eventbroker", "service": "messaging@2025.1", "name": "MiniCloud Messaging (legacy)", "homelab": false},
      {"type": "messaging/mqtt", "service": "messaging@2025.1", "name": "MiniCloud Messaging (legacy)", "homelab": false},
      {"type": "notify/gotify", "service": "notify@2025.1", "name": "MiniCloud Notify (legacy)", "homelab": false}
    ]
  },
  "services": {
    "contracts": ["sql", "dbstudio", "cache", "s3", "drive", "office", "messaging", "container-app", "dns", "vpn", "vault", "git", "notify", "web"],
    "platform": [
      {"id": "control-plane", "category": "Socle", "dedicatedSharedLifecycle": false},
      {"id": "identity", "category": "Identité & accès", "dedicatedSharedLifecycle": false},
      {"id": "edge", "category": "Réseau & edge", "dedicatedSharedLifecycle": false},
      {"id": "ingress", "category": "Réseau & edge", "dedicatedSharedLifecycle": false},
      {"id": "vault-pool", "category": "Sécurité", "dedicatedSharedLifecycle": false},
      {"id": "dns-pool", "category": "Réseau & edge", "dedicatedSharedLifecycle": false},
      {"id": "notify-pool", "category": "Notifications", "dedicatedSharedLifecycle": false},
      {"id": "dbstudio", "category": "Données", "dedicatedSharedLifecycle": false, "permissions": ["shared/dbstudio/use", "databases/read"], "managedResource": "dbstudio/studio"},
      {"id": "chat", "category": "Communication", "dedicatedSharedLifecycle": true, "permission": "shared/chat/use", "adminPermission": "shared/chat/admin", "roleClaim": "roles"},
      {"id": "meet", "category": "Communication", "dedicatedSharedLifecycle": true, "permission": "shared/meet/create"},
      {"id": "vpn", "category": "Réseau & edge", "dedicatedSharedLifecycle": true, "permission": "shared/vpn/connect"},
      {"id": "git", "category": "Développement", "dedicatedSharedLifecycle": true, "permission": "shared/git/use"},
      {"id": "drive", "category": "Stockage & fichiers", "dedicatedSharedLifecycle": true, "permission": "shared/drive/use"},
      {"id": "gotify", "category": "Notifications", "dedicatedSharedLifecycle": true, "permission": "shared/notify/use"},
      {"id": "ntfy", "category": "Notifications", "dedicatedSharedLifecycle": true, "permission": "shared/notify/use"},
      {"id": "broker", "category": "Communication", "dedicatedSharedLifecycle": true, "permission": "shared/broker/use", "adminPermission": "shared/broker/admin", "managedResource": "messaging/broker"}
    ]
  },
  "homelab": {
    "bootstrapResources": ["minicloud_host_installation", "minicloud_host_setup", "minicloud_host_backup_repo", "minicloud_host_backup_snapshot", "minicloud_host_restore"],
    "bootstrapOptionalByDefault": ["minicloud_host_backup_repo", "minicloud_host_backup_snapshot", "minicloud_host_restore"],
    "platformCatalogTypes": ["security/keyvault", "sql/postgresql", "dbstudio/studio", "storage/s3", "network/dns-zone", "dev/git", "storage/drive", "notify/notify", "messaging/broker", "network/vpn", "web/static", "compute/container-app"],
    "platformResourcesDeclared": ["keyvault", "sql", "dbstudio_governance", "dbstudio", "s3", "dns", "forgejo", "drive", "notify", "broker", "vpn", "web", "portal"],
    "platformDnsRecords": ["git", "drive", "mqtt", "broker", "vpn", "db.homelab", "cloud", "portal", "@"],
    "platformSettingsSections": ["autonomy", "backup", "quotas"],
    "sharedServicesDeclared": [],
    "transitKeysDeclared": false,
    "vaultSetsDeclared": false,
    "hostBackupsEnabledByDefault": false
  },
  "portal": {
    "sidebar": [
      {"label": "Accueil", "path": "/"},
      {"label": "Ressources", "path": "/resources"},
      {"label": "Organisation", "path": "/organization/projects"},
      {"label": "Identité & accès", "path": "/identity/users"},
      {"label": "Coffres & clés", "path": "/vault"},
      {"label": "Plateforme", "path": "/platform/services"},
      {"label": "Messagerie & DNS", "path": "/platform/messaging-dns"}
    ],
    "routes": ["overview:/", "resources:/resources", "resourceCreate:/resources/new", "resource:/resources/<uid>", "architecture:/resources/architecture", "subscriptions:/organization/subscriptions", "projects:/organization/projects", "project:/organization/projects/<project>", "identityUsers:/identity/users", "identityGroups:/identity/groups", "identityApplications:/identity/applications", "identityApplication:/identity/applications/<clientId>", "identityRoles:/identity/roles", "identityManagedIdentities:/identity/managed-identities", "vault:/vault", "platformServices:/platform/services", "platformMessagingDNS:/platform/messaging-dns", "platformSettings:/platform/settings", "platformActivity:/platform/activity"],
    "directUrlOnlyCurrently": ["/organization/subscriptions", "/identity/groups", "/identity/applications", "/identity/applications/<clientId>", "/identity/roles", "/identity/managed-identities", "/resources/architecture", "/platform/settings"]
  }
}
```
