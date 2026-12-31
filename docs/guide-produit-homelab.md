# MiniCloud et homelab — guide complet en images

Ce guide présente le produit MiniCloud, le portail, **tous les services du
catalogue**, les **services communs/partagés**, les **services réellement
utilisés par le homelab** et ceux qui **ne le sont pas**, avec des captures
d'écran réelles du portail servi par `minicloudd`.

Les captures ont été prises le 23 décembre 2026 depuis le portail SvelteKit
compilé et embarqué dans `minicloudd`, sur un tenant de démonstration `homelab`
(souscription `default`, projet `homelab`, groupes `data` et `apps`) reproduisant
les ressources du HCL `examples/homelab/platform/main.tf`, complété par des
données de démonstration (services partagés, coffres & clés unifiés, identité
managée). Certaines captures datent de la Livraison 1 ; les évolutions de la
Livraison 3 (écran **Coffres & clés** unifié, interfaces simples Chat/Broker,
modération lobby Meet, copie/QR/guides, plan logique clair) sont décrites dans
le texte et vérifiées en Task 10. Les valeurs sensibles affichées sont factices. Les captures ne
constituent pas une source de vérité du HCL : celle-ci reste
[`examples/homelab/platform/main.tf`](../examples/homelab/platform/main.tf) et
l'inventaire détaillé
[`reference/services-homelab-inventory.md`](reference/services-homelab-inventory.md).

## 1. Vue d'ensemble du produit

MiniCloud est un control plane homelab générique écrit en Go, livré avec :

- **`minicloudd`** : serveur unique (API REST `/api/v1`, portail web embarqué,
  contrôleur de réconciliation, DNS autoritaire et ingress TLS/ACME optionnels) ;
- **`minicloudctl`** : CLI unifié (API, identité, secrets, coffres & clés, SaaS
  local, releases, cycle de vie local) ;
- **portail SvelteKit** : accueil, ressources, architecture (plan logique clair/
  sombre), organisation, identité & accès, **Coffres & clés**, services
  MiniCloud, messagerie & DNS, réglages, activité ;
- **provider OpenTofu `minicloud/minicloud`** et exemple homelab en deux couches
  (`bootstrap/` hôte + `platform/` tenant).

Documentation associée :

| Sujet | Document |
| --- | --- |
| Installation, releases, exploitation, TLS/DNS/ACME, identité, sauvegardes | [Administration](administration.md) |
| CLI, portail, API, provider OpenTofu, exemples de commandes | [Utilisation](usage.md) |
| Architecture, contrats, limites et sécurité | [Architecture](architecture.md) |
| Déploiement homelab pas-à-pas | [Exemple homelab](examples/homelab.md) |
| Inventaire exhaustif services/catalogue/homelab | [Inventaire services et homelab](reference/services-homelab-inventory.md) |
| Migration des surfaces neutres (CLI/OpenTofu/audit/portail) | [Migration vendor-neutral](operations/migration-vendor-neutral.md) |
| Database Studio LibreDB déployé par MiniCloud (gouvernance, exploitation) | [MiniCloud Database Studio](operations/libredb-studio.md) |
| Matrices de compatibilité et limites | [Compatibilité SDK](compatibility/cloud-sdk-matrix.md), [surfaces compat](operations/cloud-compat-surfaces.md), [matrice d'administration](reference/admin-surface-matrix.md) |

## 2. Connexion et vue d'ensemble du portail

La connexion au portail se fait via MiniCloud Identity (session ou service
principal). En cas d'absence d'authentification, toutes les URL du portail
affichent l'écran de connexion.

![Écran de connexion MiniCloud Identity](screenshots/minicloud-identity-login.png)

L'accueil présente le périmètre actif (tenant, souscription), les compteurs de
projets et ressources, les ressources récentes et les opérations récentes. La
mise en page est responsive et vérifiée en mobile (390 px de large) sans
débordement horizontal ni erreur console/CSP.

Le sélecteur **Thème** de la barre supérieure propose `Sombre`, `Clair` et
`Auto` (défaut `Sombre`). La préférence est persistée dans
`localStorage["minicloud.theme"]` et appliquée avant le rendu par
`/theme-init.js` (CSP-safe), sans flash de thème au chargement ; en mode `Auto`,
la préférence système `prefers-color-scheme` est suivie. Les captures ci-dessous
couvrent le thème sombre par défaut et le thème clair.

![Accueil du portail](screenshots/minicloud-overview.png)

![Accueil du portail en thème clair](screenshots/minicloud-overview-light.png)

![Accueil du portail en mobile](screenshots/minicloud-mobile.png)

## 3. Exploiter les ressources

### 3.1 Explorateur et création

L'explorateur `/resources` permet de rechercher par nom ou UID et de filtrer
par type, état, projet et groupe de ressources. Le bouton « Créer une
ressource » ouvre `/resources/new`, qui liste **tous les types publics du
catalogue** avec leur description et leurs plans.

![Explorateur de ressources](screenshots/minicloud-resources.png)

![Création de ressource — exemple PostgreSQL](screenshots/minicloud-resource-create.png)

### 3.2 Fiche ressource et actions

La fiche `/resources/{uid}` présente les informations, l'état et les sorties
de la ressource, puis les onglets **Vue d'ensemble**, **Actions**, **Secrets**,
**Credentials DB**, **Accès & identité** et **Activité**. Elle permet aussi
l'export Terraform et la suppression.

![Fiche de la ressource SQL PostgreSQL](screenshots/minicloud-resource-sql.png)

![Fiche de la ressource KeyVault](screenshots/minicloud-resource-keyvault.png)

![Onglet Actions d'une ressource](screenshots/minicloud-resource-actions.png)

![Onglet Accès & identité d'une ressource](screenshots/minicloud-resource-identity.png)

Pour une ressource sans identité managée, l'onglet Accès & identité propose de
l'activer ; pour une ressource qui en dispose, il affiche `principalId`,
`clientId` et le type `SystemAssigned` (voir aussi
[§4 Identité](#4-organisation-identit%C3%A9-et-coffre)).

### 3.3 Architecture logique et vue cloud

`/resources/architecture` affiche le graphe des ressources de la souscription
active en deux modes : **Plan logique** (tenant › souscription › projet ›
groupes › ressources) et **Vue cloud** (sous-réseaux public/privé, endpoints et
exposition). Les nœuds sont sélectionnables et ouvrent la fiche ressource.

![Architecture — plan logique](screenshots/minicloud-architecture.png)

![Architecture — vue cloud](screenshots/minicloud-architecture-cloud.png)

## 4. Organisation, identité et coffre

### 4.1 Organisation

- `/organization/subscriptions` : souscriptions du tenant, plan et état.
- `/organization/projects` : projets de la souscription active, nombre de
  groupes et de ressources.
- `/organization/projects/{projet}` : groupes de ressources du projet et accès
  filtré aux ressources.

![Souscriptions](screenshots/minicloud-subscriptions.png)

![Projets](screenshots/minicloud-organization.png)

![Projet homelab](screenshots/minicloud-project-homelab.png)

### 4.2 Identité et accès

Les écrans couvrent les utilisateurs locaux/fédérés, les groupes, les
applications OIDC (confidentielles ou publiques PKCE, redirects, scopes), les
rôles applicatifs et mappings groupe → rôle, les rôles & attributions RBAC et
les identités managées des ressources.

![Utilisateurs](screenshots/minicloud-identity-users.png)

![Groupes](screenshots/minicloud-identity-groups.png)

![Applications OIDC](screenshots/minicloud-identity-applications.png)

![Détail d'une application — rôles et mappings](screenshots/minicloud-identity-application-roles.png)

![Rôles et attributions](screenshots/minicloud-identity-roles.png)

![Identités managées](screenshots/minicloud-identity-managed-identities.png)

### 4.3 Coffres & clés (KeyVault unifié)

`/vault` est l'écran unifié **Coffres & clés** : il liste tous les KeyVaults
visibles (coffres plateforme ex-vault sets, ressources `security/keyvault` et
coffres internes `secret://`) avec type/source, compteurs secrets/clés/
certificats, version et lien ressource. La fiche d'un coffre propose les
onglets **Secrets**, **Clés**, **Certificats**, **Historique** et **Accès** ;
les valeurs ne sont jamais listées et passent par `SecretReveal` après
révélation autorisée (`vault/reveal`). `/vault/sets` reste un alias de
compatibilité, et les secrets de la ressource `security/keyvault` sont aussi
accessibles via l'onglet **Coffres & clés** de sa fiche.

![Coffre de secrets natif](screenshots/minicloud-vault.png)

## 5. Tous les services disponibles dans le catalogue

Le catalogue public (`GET /api/v1/catalog`) expose **16 types de ressources**
regroupés en **14 contrats de service** (`GET /api/v1/services`). Huit alias
legacy supplémentaires restent enregistrés pour compatibilité mais sont masqués
du catalogue public (voir [§7](#7-services-disponibles-non-utilis%C3%A9s-par-le-homelab)).
Le catalogue n'a pas de champ catégorie : les regroupements ci-dessous sont
éditoriaux.

| Type `provider/kind` | Nom affiché | Nature / backend | Utilisé par le homelab |
| --- | --- | --- | --- |
| `sql/postgresql` | MiniCloud SQL PostgreSQL | PostgreSQL 17 conteneurisé | Oui (applicatif + gouvernance DB Studio) |
| `sql/mariadb` | MiniCloud SQL MariaDB | MariaDB 11.4 conteneurisé | Non |
| `dbstudio/studio` | MiniCloud Database Studio | LibreDB Studio 2.5.0 + PostgreSQL de gouvernance | Oui |
| `cache/valkey` | MiniCloud Cache Valkey | Valkey 8 conteneurisé | Non |
| `cache/memcached` | MiniCloud Memcached | Memcached 1.6 conteneurisé | Non |
| `storage/object` | MiniCloud Object Storage | MinIO conteneurisé (S3 + Blob REST) | Non (le homelab utilise l'alias `storage/s3`) |
| `storage/drive` | MiniCloud Drive | Sync-in conteneurisé | Oui |
| `office/eurooffice` | MiniCloud Euro-Office Document Server | Euro-Office Document Server 9.3.1 conteneurisé | Non |
| `dev/git` | MiniCloud Git | Forgejo 13 conteneurisé | Oui |
| `web/static` | MiniCloud Web | Caddy 2.10 conteneurisé | Oui |
| `messaging/broker` | MiniCloud Messaging | ActiveMQ Artemis 2.57.0 | Oui |
| `network/dns-zone` | MiniCloud DNS | Natif control plane | Oui |
| `network/vpn` | MiniCloud VPN | wg-easy 15 / WireGuard | Oui |
| `security/keyvault` | MiniCloud KeyVault | Natif AES-GCM | Oui |
| `compute/container-app` | MiniCloud Container App | Natif OCI/Podman | Oui |
| `notify/notify` | MiniCloud Notify | Natif control plane | Oui |

Chaque capture ci-dessous montre l'écran réel `/resources/new` avec le type
sélectionné, sa description et son plan par défaut.

### 5.1 Données, cache et stockage

#### MiniCloud SQL PostgreSQL (`sql/postgresql`)

Base relationnelle managée avec sauvegardes, restauration, rotation de secret
et redémarrage. Plans `small` (250m/256MB/10GB), `medium`
(500m/512MB/50GB), `large` (1000m/1024MB/100GB). Utilisé par le homelab pour la
base `homelab` (base applicative `app`, utilisateur `app`).

![Catalogue — MiniCloud SQL PostgreSQL](screenshots/minicloud-catalog-sql-postgresql.png)

#### MiniCloud SQL MariaDB (`sql/mariadb`)

Même contrat SQL et mêmes plans que PostgreSQL sur moteur MariaDB 11.4. Non
utilisé par le homelab.

![Catalogue — MiniCloud SQL MariaDB](screenshots/minicloud-catalog-sql-mariadb.png)

> **TiDB n'est pas un service client** : il est uniquement utilisable comme base
> de travail externe du control plane MiniCloud (`--database tidb-external`) et
> n'apparaît ni dans le catalogue, ni dans les connexions DB Studio.

#### MiniCloud Cache Valkey (`cache/valkey`)

Cache clé/valeur persistant AOF avec mot de passe généré, sauvegardes et TLS.
Plans `small` (100m/128MB/2GB), `medium` (250m/512MB/10GB), `large`
(500m/1024MB/50GB). Non utilisé par le homelab.

![Catalogue — MiniCloud Cache Valkey](screenshots/minicloud-catalog-cache-valkey.png)

#### MiniCloud Memcached (`cache/memcached`)

Cache mémoire éphémère exposé via TLS interne. Plans `small`
(50m/64MB/1GB), `medium` (100m/256MB/1GB). Non utilisé par le homelab.

![Catalogue — MiniCloud Memcached](screenshots/minicloud-catalog-cache-memcached.png)

#### MiniCloud Object Storage (`storage/object`)

Stockage objet MinIO unifié exposant S3 et Blob REST sur les mêmes buckets,
avec sauvegardes, rotation et restauration. Non utilisé directement par le
homelab, qui déclare à la place l'alias legacy `storage/s3` (même moteur
MinIO).

![Catalogue — MiniCloud Object Storage](screenshots/minicloud-catalog-storage-object.png)

#### MiniCloud Drive (`storage/drive`)

Drive dédié de souscription basé sur Sync-in : API documentaire, WebDAV,
synchronisation et sauvegardes. À distinguer du service partagé `drive` de
`/platform/services`. Utilisé par le homelab (`drive`, hôte `drive.<domain>`).

![Catalogue — MiniCloud Drive](screenshots/minicloud-catalog-storage-drive.png)

### 5.2 Applications, messagerie, réseau et sécurité

#### MiniCloud Euro-Office Document Server (`office/eurooffice`)

Serveur d'édition de documents bureautiques collaboratif Euro-Office 9.3.1
pour le Drive, avec stockage persistant, sauvegardes/restauration/redémarrage
et secret JWT injecté via `JWT_SECRET` (référence KeyVault). Plan `small`
(2000m/4096MB/10GB). Non utilisé par le homelab. Aucune capture catalogue
dédiée n'est encore disponible (à ajouter lors de la passe captures Task 10).

#### MiniCloud Git (`dev/git`)

Forge Git managée (Forgejo 13) avec dépôts, revues, interface web, compte
admin initial et configuration OIDC. Utilisé par le homelab (`forgejo`).

![Catalogue — MiniCloud Git](screenshots/minicloud-catalog-dev-git.png)

#### MiniCloud Web (`web/static`)

Site statique managé derrière Caddy avec fichiers déclarés dans la spec.
Utilisé par le homelab (`site`).

![Catalogue — MiniCloud Web](screenshots/minicloud-catalog-web-static.png)

#### MiniCloud Messaging (`messaging/broker`)

Courtier managé ActiveMQ Artemis pour files, événements et MQTT, avec comptes,
clients, adresses, queues, topics, TLS et sauvegardes. Utilisé par le homelab
(`broker`). La configuration Artemis est déclarative (journal NIO compatible
rootless, comptes/clients dans `artemis-users.properties`, adresses/queues/
topics dans `broker.xml`) ; l'accepteur MQTT interne accepte MQTT brut et MQTT
over WebSocket. Les sorties exposent `mqttPort`/`mqttWsPort` (sidecar TLS
interne), `mqttStreamPort` (alias de compatibilité du port TLS du sidecar
cible, jamais un port clair) et, si `host` est défini, les URLs publiques `mqttTlsUrl`
(`mqtts://<host>:8883`) et `mqttWebSocketTlsUrl` (`wss://<host>/mqtt`).
Le champ `consoleHost` expose la console web Artemis sur un hôte dédié
(`consoleUrl = https://<consoleHost>/console`) tout en gardant `host` sur le
MQTT TLS/WSS (`mqtts://<host>:8883`, `wss://<host>/mqtt`) ; le service
plateforme **MiniCloud Message Broker** résout son endpoint
`https://broker.<domain>` depuis cette ressource. Sans `consoleHost`, le MQTT
et le WSS restent disponibles sur `host` mais la console n'est pas publiée.
Sans ressource exploitable, le service est indisponible et aucun compte console
n'est créé.

![Catalogue — MiniCloud Messaging](screenshots/minicloud-catalog-messaging-broker.png)

#### MiniCloud DNS (`network/dns-zone`)

Zone DNS autoritaire gérée nativement par le control plane, sans composant
externe ; actions `put-record` et `delete-record`. Utilisé par le homelab
(`internal`, domaine `home.lab`).

![Catalogue — MiniCloud DNS](screenshots/minicloud-catalog-network-dns-zone.png)

#### MiniCloud VPN (`network/vpn`)

Passerelle VPN dédiée de souscription (wg-easy 15) avec serveur, réseau, DNS et
pairs WireGuard déclarés. À distinguer du service partagé `vpn` self-service de
`/platform/services`. Utilisé par le homelab (`vpn` + pair `laptop`).

![Catalogue — MiniCloud VPN](screenshots/minicloud-catalog-network-vpn.png)

#### MiniCloud KeyVault (`security/keyvault`)

Coffre de secrets natif versionné avec chiffrement AES-GCM, rotation et audit.
Utilisé par le homelab (`secrets`) pour 7 secrets d'infrastructure référencés
uniquement par nom dans les specs.

![Catalogue — MiniCloud KeyVault](screenshots/minicloud-catalog-security-keyvault.png)

#### MiniCloud Container App (`compute/container-app`)

Application conteneurisée managée avec secrets montés, sondes, fichiers et
identité système. Utilisé par le homelab (`portal`).

![Catalogue — MiniCloud Container App](screenshots/minicloud-catalog-compute-container-app.png)

#### MiniCloud Notify (`notify/notify`)

Service natif de canaux et messages géré par le control plane (API et audit).
Utilisé par le homelab (`notify`, canal `ops` de type webhook).

![Catalogue — MiniCloud Notify](screenshots/minicloud-catalog-notify-notify.png)

## 6. Services communs et services partagés

`GET /api/v1/platform/services` expose **16 services plateforme** hors
souscription :

| Catégorie | Services |
| --- | --- |
| Socle | `control-plane` |
| Identité & accès | `identity` |
| Réseau & edge | `edge`, `ingress`, `dns-pool`, `vpn` |
| Sécurité | `vault-pool` |
| Notifications | `notify-pool` |
| Données | `dbstudio` (MiniCloud Database Studio, ressource `dbstudio/studio` déployée par MiniCloud) |
| Communication | `chat`, `meet`, `broker` (MiniCloud Message Broker) |
| Développement | `git` |
| Notifications | `gotify`, `ntfy` |
| Stockage & fichiers | `drive` |

Parmi eux, **8 services communs** ont un cycle de vie « services partagés »
dédié dans le portail et l'API : `chat`, `meet`, `drive`, `vpn`, `git`,
`gotify`, `ntfy`, `broker`. Ils disposent de permissions RBAC dédiées
(`shared/chat/use`, `shared/meet/create`, `shared/drive/use`,
`shared/vpn/connect`, `shared/git/use`, `shared/notify/use`,
`shared/broker/use`), d'un registre de comptes automatiquement synchronisés
avec les utilisateurs actifs, d'une configuration persistée versionnée (avec
`ETag`/`If-Match`, champs sensibles refusés) et d'actions de
resynchronisation. La projection des comptes vers les backends est asynchrone
(job récurrent `directory-sync-shared`, voir
[Services partagés](operations/shared-services.md)) : les suppressions
laissent un tombstone `Deleted` rejoué jusqu'à confirmation du backend, et les
services sans adaptateur configuré sont ignorés sans erreur. Sans adaptateur
backend configuré côté serveur, la resynchronisation renvoie `not_configured`
et les opérations VPN/Meet spécifiques peuvent être indisponibles ou utiliser
le fallback contrôlé. Le service `broker` reste indisponible tant que le
tenant n'a pas de ressource `messaging/broker` exploitable (pas
d'auto-provisioning).

Les boutons d'ouverture des services utilisent partout le libellé uniforme
`Ouvrir MiniCloud <service>` (`Ouvrir MiniCloud Chat`, `Ouvrir MiniCloud
Meet`, `Ouvrir MiniCloud Drive`, `Ouvrir MiniCloud VPN`, `Ouvrir MiniCloud
Git`, `Ouvrir MiniCloud Database Studio`, `Ouvrir MiniCloud Notify Gotify`,
`Ouvrir MiniCloud Notify Ntfy`, `Ouvrir MiniCloud Message Broker`). Les boutons
`Ouvrir MiniCloud Meet`, `Ouvrir MiniCloud Chat` et `Ouvrir MiniCloud Message
Broker` ouvrent l'écran ou le panneau simple MiniCloud correspondant
(`/platform/services?service=meet|chat|broker`) et jamais la racine externe
brute ; les liens **Administration Snikket** et **Administration Artemis** des
panneaux simples sont réservés aux admins.
`dbstudio` est un service plateforme à part : il n'a ni registre de comptes
partagés ni configuration `shared-services`, mais utilise
`shared/dbstudio/use` + `databases/read` et déploie son propre conteneur
LibreDB Studio (`dbstudio/studio`) avec sa base PostgreSQL de gouvernance
`sql/postgresql` via OpenTofu.

Vue générale de l'écran `/platform/services` (liste des services, droits
effectifs, santé plateforme et PKI interne) :

![Services MiniCloud — vue générale](screenshots/minicloud-platform-services.png)

### 6.1 Communication — Chat, Meet, Drive, VPN et Message Broker

- **MiniCloud Chat** : messagerie instantanée et groupes/MUC ; compte créé
  automatiquement pour chaque utilisateur actif (JID externe déterministe).
- **MiniCloud Meet** : visioconférence ; création de réunion par un utilisateur
  actif, lien invité, lobby, quota, configuration persistée. Le créateur est
  modérateur propriétaire du lobby (file d'attente **Admettre**/**Refuser**,
  sans avoir à s'accepter lui-même) ; les autres utilisateurs et invités n'ont
  aucun droit de modération (`403`). Les réunions expirées sont masquées côté
  API par défaut et côté portail dès `expiresAt` (nettoyage idempotent). Les
  opérations de création/détail/édition/révocation/modération exigent un
  principal **utilisateur** (pas un service principal).
- **MiniCloud Drive** : espace de fichiers personnel synchronisé, compte et
  quota automatiques ; bouton **Ouvrir MiniCloud Drive** via relais SSO
  automatique vers l'entrée OIDC native. Le Drive de souscription `storage/drive`
  reste distinct.
- **MiniCloud VPN** : accès WireGuard self-service personnel ; paires isolés par
  utilisateur, configuration/clé privée affichée uniquement à la création ou via
  l'endpoint de configuration autorisé, jamais dans les listes ou l'audit. Les
  nouvelles configurations utilisent par défaut les DNS filtrants
  `1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16` (les pairs existants doivent
  être révoqués/recréés pour les adopter).
- **MiniCloud Message Broker** : interface simple MiniCloud adossée à la
  ressource `messaging/broker` du tenant (sans auto-provisioning) : état du
  compte, nom d'utilisateur, endpoints MQTT TLS / MQTT over WebSocket TLS / AMQP
  publiés, résumé files/topics/adresses, copie/QR et guide clients
  (`mosquitto_pub/sub`, MQTT Android/desktop). Un compte console par utilisateur
  actif est créé automatiquement ; le mot de passe est chiffré dans le coffre,
  affiché via `SecretReveal` et rotatable depuis le panneau, jamais dans les
  listes, l'audit ou les journaux. Le lien **Administration Artemis**, le SSO
  console à ticket court vers `https://broker.<domain>` et la liste des comptes
  sont réservés aux admins (`shared/broker/admin`, rôle applicatif admin Broker
  ou `owner`) ; un utilisateur standard ne voit pas la console brute.

![Services MiniCloud — Chat](screenshots/minicloud-platform-chat.png)

![Services MiniCloud — Meet](screenshots/minicloud-platform-meet.png)

![Services MiniCloud — Drive](screenshots/minicloud-platform-drive.png)

![Services MiniCloud — VPN](screenshots/minicloud-platform-vpn.png)

![Services MiniCloud — Message Broker](screenshots/minicloud-platform-broker.png)

> Les captures montrent un exemple de réunion (`Point hebdomadaire homelab`)
> et des configurations de démonstration ; le HCL du homelab ne déclare aucun
> service partagé (voir [§7](#7-services-disponibles-non-utilis%C3%A9s-par-le-homelab)).

### 6.2 MiniCloud Database Studio — LibreDB déployé par MiniCloud

**MiniCloud Database Studio** est déployé par MiniCloud comme les autres
services managés : le HCL du homelab déclare une ressource `dbstudio/studio`
(conteneur LibreDB Studio 2.5.0) et sa base PostgreSQL de gouvernance
`sql/postgresql` (`dbstudio-db`, exclue de la projection des bases utilisateur),
avec un enregistrement DNS `db.<tenant>` et une route d'ingress publique. Le
provider crée les rôles PostgreSQL, applique le
schéma `bridge`, génère la clé de scellement `lsb1` et le secret client OIDC
`minicloud-dbstudio`, injecte les secrets via KeyVault/projection MiniCloud et publie la
configuration tenant ; le contrôleur MiniCloud découvre le DSN de gouvernance
depuis la ressource déployée et réconcilie les connexions/grants.

Le panneau portail affiche l'URL publique, l'état de gouvernance, le canari de
scellement, le bouton « Ouvrir DB Studio » et la liste des bases SQL
**autorisées par le RBAC** de l'utilisateur courant :

- permissions requises : `shared/dbstudio/use` au scope tenant et
  `databases/read` sur la ressource SQL (héritage projet/groupe/ressource) ;
- seuls les types client `sql/postgresql`, `db/postgresql`, `sql/mariadb` et
  `sql/mysql` (alias MariaDB) sont projetés ; **TiDB est réservé à la base de
  travail externe du control plane (`--database tidb-external`)** et n'est jamais
  une ressource client ni une connexion Studio ;
- MiniCloud provisionne un utilisateur SQL read-only dédié par connexion et
  scelle son mot de passe en `lsb1` côté serveur ; le navigateur ne reçoit que
  des métadonnées (nom, base, moteur, groupe, lecture seule), jamais de mot de
  passe ni d'enveloppe scellée ;
- la suppression/désactivation d'un utilisateur ou d'une base révoque les
  grants et sessions ; le détail de configuration, la rotation de clé et le
  déploiement externe autonome optionnel sont dans
  [MiniCloud Database Studio](operations/libredb-studio.md) et
  [`examples/libredb-studio/`](../examples/libredb-studio/README.md).

La capture réelle ci-dessous provient d'un **déploiement MiniCloud effectif**
(PostgreSQL de gouvernance `dbstudio-db`, base applicative `app`, conteneur
LibreDB Studio 2.5.0) et d'un **utilisateur local** connecté via MiniCloud
Identity (Bob, rôle `owner`) : le Studio est `ok`, le canari est OK et la
connexion PostgreSQL `homelab/data/app/app (postgres)` est dérivée du RBAC puis
affichée en lecture seule. La base de gouvernance `dbstudio-db` n'apparaît pas
dans les connexions utilisateur.

![Services MiniCloud — MiniCloud Database Studio](screenshots/minicloud-platform-dbstudio.png)

### 6.3 Messagerie & DNS (surfaces de management HTTP)

L'écran `/platform/messaging-dns` expose deux surfaces cloud-compat distinctes
des ressources de souscription :

- management HTTP de messagerie (files, topics, subscriptions, messages) via un
  adaptateur broker/administrateur injecté côté serveur ; sans adaptateur, les
  appels répondent 503 et la passerelle wire AMQP/CBS n'est pas exposée par
  cette page ;
- gestion DNS (zones et record sets) adossée au backend `StoreDNSBackend`
  attaché par défaut par `server.New` quand un store existe, qui lit/écrit les
  ressources `network/dns-zone` et leurs records persistés.

![Messagerie & DNS](screenshots/minicloud-platform-messaging-dns.png)

La documentation interactive auto-hébergée `/api/docs` (Swagger UI servie sans
CDN externe, CSP stricte) n'affiche qu'un seul sélecteur de version `v1`.

![Documentation API — /api/docs](screenshots/minicloud-api-docs.png)

### 6.4 Réglages et activité

- `/platform/settings` : sections versionnées validées par JSON Schema
  (`identity`, `tls`, `ingress`, `backup`, `retention`, `quotas`,
  `notifications`, `security`, `runtime`, `autonomy`), édition formulaire ou
  JSON avancé, champs secrets en écriture seule.
- `/platform/activity` : opérations et journal d'audit du projet sélectionné,
  détail d'opération et relance des opérations en échec.

![Réglages — section autonomy](screenshots/minicloud-settings-autonomy.png)

![Réglages — section quotas](screenshots/minicloud-settings-quotas.png)

![Activité — opérations](screenshots/minicloud-activity.png)

## 7. Services disponibles non utilisés par le homelab

Le homelab est volontairement minimal : il ne déclare ni les 5 types publics
ci-dessous, ni les alias legacy masqués, ni aucun service partagé, vault set,
clé transit ou gateway.

### 7.1 Types publics non utilisés (5)

| Type | Nom | Pourquoi il n'est pas dans le homelab | Capture |
| --- | --- | --- | --- |
| `sql/mariadb` | MiniCloud SQL MariaDB | Le homelab utilise PostgreSQL | [`screenshots/minicloud-catalog-sql-mariadb.png`](screenshots/minicloud-catalog-sql-mariadb.png) |
| `cache/valkey` | MiniCloud Cache Valkey | Aucun cache applicatif déclaré dans le HCL | [`screenshots/minicloud-catalog-cache-valkey.png`](screenshots/minicloud-catalog-cache-valkey.png) |
| `cache/memcached` | MiniCloud Memcached | Aucun cache éphémère déclaré dans le HCL | [`screenshots/minicloud-catalog-cache-memcached.png`](screenshots/minicloud-catalog-cache-memcached.png) |
| `storage/object` | MiniCloud Object Storage | Le homelab utilise l'alias legacy `storage/s3` du même moteur MinIO | [`screenshots/minicloud-catalog-storage-object.png`](screenshots/minicloud-catalog-storage-object.png) |
| `office/eurooffice` | MiniCloud Euro-Office Document Server | Le homelab ne déploie pas d'éditeur bureautique ni de `editors` dans le Drive | — (pas de capture catalogue dédiée) |

### 7.2 Alias legacy masqués (8)

Ces types restent résolvables par l'API/CLI/OpenTofu et par le provider, mais
n'apparaissent pas dans `GET /api/v1/catalog` ni dans les captures du catalogue
public :

| Type masqué | Nom affiché | Équivalent / note | Utilisé par le homelab |
| --- | --- | --- | --- |
| `storage/s3` | MiniCloud S3 (legacy) | Ancien alias vers `storage/object` (MinIO, contrat `s3@2025.1`) | **Oui** |
| `sql/mysql` | MiniCloud SQL MySQL (legacy) | Redirigé vers MariaDB ; MySQL n'est plus déployé | Non |
| `db/postgresql` | PostgreSQL (legacy) | Ancien type prototype | Non |
| `db/redis` | MiniCloud Cache (legacy) | Redirigé vers Valkey | Non |
| `messaging/artemis` | MiniCloud Messaging (legacy) | Alias de `messaging/broker` | Non |
| `messaging/eventbroker` | MiniCloud Messaging (legacy) | Ancien alias événements | Non |
| `messaging/mqtt` | MiniCloud Messaging (legacy) | Ancien alias MQTT | Non |
| `notify/gotify` | MiniCloud Notify (legacy) | Alias Gotify natif | Non |

### 7.3 Services partagés et surfaces hors catalogue non déclarés par le HCL

- **Services partagés `chat`, `meet`, `drive`, `vpn`, `git`, `gotify`, `ntfy`, `broker`** :
  la plateforme les expose toujours dans `/platform/services`, mais le HCL du
  homelab ne déclare ni `minicloud_shared_service`, ni réunion, ni pair VPN
  partagé. Le groupe `admins` porte `owner` et les liens d'administration ;
  `users` ne reçoit aucun accès partagé par défaut.
- **MiniCloud Database Studio (`dbstudio`)** : le HCL homelab déclare désormais
  `dbstudio-db` (`sql/postgresql`) et `dbstudio` (`dbstudio/studio`) ainsi que
  le DNS `db.<tenant>` ; la base de gouvernance est donc une ressource
  supplémentaire par rapport aux 11 blocs initiaux (13 blocs `minicloud_resource`
  au total avec les deux nouvelles ressources).
- **Coffres & clés** (`minicloud_vault_set` alias, `/vault`) : aucun vault set
  dédié n'est déclaré par le HCL ; les 7 secrets KeyVault de la ressource
  `security/keyvault` apparaissent dans l'écran unifié **Coffres & clés**.
- **Transit keys** (`minicloud_transit_key`, `/api/v1/tenants/{tenantUid}/transit/*`) :
  non déclarées.
- **Gateways réseau SQL/cache** (`/api/v1/gateways...`) : surfaces API montées
  sans type catalogue dédié, non configurées par le HCL.
- **Management HTTP messagerie/DNS** : surfaces séparées des ressources du
  homelab ; le HCL déclare la zone DNS comme ressource `network/dns-zone` et le
  broker comme ressource `messaging/broker`.

## 8. Le homelab en images : ce qui est réellement déployé

L'exemple homelab est séparé en deux couches OpenTofu :

1. **`bootstrap/`** : installation de l'hôte (`minicloud_host_installation`),
   setup du tenant et du service principal (`minicloud_host_setup`), et
   optionnellement sauvegardes hôte (`enable_host_backups = false` par défaut).
2. **`platform/`** : souscription, projet `homelab`, groupes `data`/`apps`,
   identité, KeyVault et 7 secrets, 13 blocs `minicloud_resource` (11 types
   publics + l'alias masqué `storage/s3`, dont la base de gouvernance et le
   Studio LibreDB), 9 records DNS (`db.<tenant>` inclus), sauvegarde SQL
   ressource et réglages `autonomy`/`backup`/`quotas`.

### 8.1 Inventaire des 13 blocs `minicloud_resource` du projet `homelab`

| Ressource (nom) | Type déclaré | Groupe | Rôle |
| --- | --- | --- | --- |
| `secrets` | `security/keyvault` | `data` | KeyVault `standard`, 7 secrets référencés |
| `homelab` | `sql/postgresql` | `data` | PostgreSQL applicatif, base `app`, utilisateur `app` |
| `dbstudio-db` (`dbstudio_governance`) | `sql/postgresql` | `data` | PostgreSQL de gouvernance et stockage LibreDB Studio, exclu de la projection |
| `dbstudio` | `dbstudio/studio` | `apps` | LibreDB Studio 2.5.0, OIDC, clé `lsb1`, schéma `bridge` |
| `objects` | `storage/s3` *(alias legacy)* | `data` | MinIO, buckets `assets` (versioning) et `backups` |
| `internal` | `network/dns-zone` | `data` | Zone `home.lab` + 9 records `A` (`db.homelab`, `mqtt.homelab`, `broker.homelab` inclus) |
| `forgejo` | `dev/git` | `apps` | Forgejo admin + OIDC |
| `drive` | `storage/drive` | `apps` | Drive dédié, admin + OIDC (`drive.<domain>`) |
| `notify` | `notify/notify` | `apps` | Canal `ops` webhook |
| `broker` | `messaging/broker` | `apps` | Artemis public : MQTT/WSS sur `mqtt.<domain>`, console sur `broker.<domain>` (`consoleHost`) |
| `vpn` | `network/vpn` | `apps` | wg-easy, réseau `10.8.0.0/24`, pair `laptop` |
| `site` | `web/static` | `apps` | Caddy, fichiers statiques |
| `portal` | `compute/container-app` | `apps` | Caddy, fichier `usr/share/caddy/index.html` |

Identité déclarée : utilisateur `homelab-user`, groupes `admins`/`users`,
groupes de service `chat-users`, `meet-users`, `drive-users`, `git-users`,
`notify-users`, `vpn-users`, `dbstudio-users` et `broker-users`, rôles
personnalisés par service avec une permission `shared/*` chacun, rôle
`homelab-reader` sans permission `shared/*` pour `users`, attributions
`admins → owner` et groupes de service → leur rôle, applications OIDC
`forgejo` et `drive` avec `required_permission` (`shared/git/use`,
`shared/drive/use`), rôles applicatifs Forgejo `read`/`write`/`admin` et Drive
`user`/`admin` avec mappings `admins → admin`, `git-users → write` et
`drive-users → user`.

DNS déclaré : `git`, `drive`, `mqtt`, `broker`, `vpn`, `db.homelab`, `cloud`,
`portal`, `@` (TTL 300, valeur `var.public_ip`) — `mqtt.homelab` porte le
MQTT/WSS et `broker.homelab` la console Message Broker (`consoleHost` distinct)
; **pas** d'enregistrement `www` ni d'ancien hôte `files`.

Voir les captures du projet :

- [`screenshots/minicloud-resources.png`](screenshots/minicloud-resources.png) :
  l'explorateur de ressources (capture de démonstration antérieure à l'ajout
  des deux ressources DB Studio ; le HCL en déclare 13) ;
- [`screenshots/minicloud-project-homelab.png`](screenshots/minicloud-project-homelab.png) :
  groupes `data` et `apps` ;
- [`screenshots/minicloud-architecture.png`](screenshots/minicloud-architecture.png)
  et [`screenshots/minicloud-architecture-cloud.png`](screenshots/minicloud-architecture-cloud.png) :
  dépendances et exposition ;
- [`screenshots/minicloud-resource-sql.png`](screenshots/minicloud-resource-sql.png),
  [`screenshots/minicloud-resource-keyvault.png`](screenshots/minicloud-resource-keyvault.png),
  [`screenshots/minicloud-resource-actions.png`](screenshots/minicloud-resource-actions.png) :
  fiches et actions ;
- [`screenshots/minicloud-settings-autonomy.png`](screenshots/minicloud-settings-autonomy.png),
  [`screenshots/minicloud-settings-quotas.png`](screenshots/minicloud-settings-quotas.png) :
  réglages déclarés par `minicloud_setting`.

### 8.2 Limites et points d'attention du homelab

- L'alias `storage/s3` étant masqué du catalogue public, le portail affiche le
  type brut `storage/s3` et la fiche ressource ne résout pas ses actions depuis
  le catalogue public ; l'API/CLI/OpenTofu continuent de fonctionner.
- Le runtime `local-systemd-podman` est mono-nœud (pas de multi-réplicas ni de
  rolling update Kubernetes). Le mode k3s n'est pas supporté ; voir le
  [brouillon k3s](drafts/k3s-multinode.md).
- ACME nécessite une exposition publique réelle (ports 80/443, domaine
  joignable) ; en homelab fermé, utiliser un certificat statique ou un
  terminateur TLS local.
- Le state OpenTofu contient les attributs sensibles (`password`,
  `client_secret`, valeurs de secrets) : le protéger (`0600` ou backend
  chiffré), ne jamais le committer.
- Les images et versions sont paramétrables via `variables.tf`.

## 9. Vérification et reproductibilité des captures

Les captures de ce guide ont été générées avec un vrai navigateur Chromium
piloté par Playwright contre le portail réellement servi par `minicloudd` (serveur
de démonstration sans réconciliation automatique pour éviter de démarrer des
conteneurs pendant la prise de vue), avec vérification systématique :

- de la présence des contenus attendus sur chaque écran ;
- de l'absence de texte `undefined`/`NaN` et de débordement horizontal
  (`scrollWidth > innerWidth`) en desktop 1440 px et en mobile 390 px ;
- des requêtes HTTP/console : aucune erreur inattendue (le 404 optionnel de
  sondage d'identité pour une ressource sans identité managée est géré par
  l'interface ; le portail n'interroge plus les pairs VPN pour un service
  principal, ce qui supprime les 403 de console constatés auparavant) ;
- du rendu visuel de chaque image (pas de barre latérale dupliquée, pas de
  troncature).

Les commandes de validation produit exécutées avant livraison sont rappelées
dans le [README](../README.md#vérifications-de-développement) :
`go test ./...`, `go vet ./...`, tests/vet du provider OpenTofu, `npm run check`
et `npm run build` du portail, `tofu fmt`/`validate` des exemples homelab,
`./scripts/scan-secrets.sh .`, `./scripts/ci_local.sh` et `graphify update .`.

## 10. Index des captures

| Capture | Écran / usage |
| --- | --- |
| `minicloud-identity-login.png` | Connexion MiniCloud Identity |
| `minicloud-overview.png`, `minicloud-overview-light.png`, `minicloud-mobile.png` | Accueil desktop (sombre + clair) et mobile |
| `minicloud-resources.png` | Explorateur des ressources |
| `minicloud-resource-create.png` | Création de ressource |
| `minicloud-catalog-*.png` | 14 captures historiques du catalogue sur `/resources/new` (les types `dbstudio/studio` et `office/eurooffice` complètent les 16 types publics ; capture Euro-Office à ajouter en Task 10) |
| `minicloud-resource.png` | Fiche ressource (Container App) |
| `minicloud-resource-sql.png` | Fiche SQL PostgreSQL |
| `minicloud-resource-keyvault.png` | Fiche KeyVault |
| `minicloud-resource-actions.png` | Onglet Actions |
| `minicloud-resource-identity.png` | Onglet Accès & identité |
| `minicloud-architecture.png`, `minicloud-architecture-cloud.png` | Architecture logique et vue cloud |
| `minicloud-subscriptions.png`, `minicloud-organization.png`, `minicloud-project-homelab.png` | Organisation |
| `minicloud-identity-users.png`, `groups`, `applications`, `application-roles`, `roles`, `managed-identities` | Identité & accès |
| `minicloud-vault.png` | Coffres & clés (capture antérieure : coffre natif/vault sets, remplacé par l'écran unifié) |
| `minicloud-platform-services.png`, `platform-chat.png`, `platform-meet.png`, `platform-drive.png`, `platform-vpn.png`, `platform-broker.png`, `platform-dbstudio.png` | Services communs, partagés, MiniCloud Message Broker et MiniCloud Database Studio |
| `minicloud-platform-messaging-dns.png`, `minicloud-api-docs.png` | Messagerie & DNS et documentation API `/api/docs` |
| `minicloud-settings.png`, `minicloud-settings-autonomy.png`, `minicloud-settings-quotas.png` | Réglages versionnés |
| `minicloud-activity.png` | Opérations et audit |
| `minicloud-cli-*.png`, `minicloud-database-modes.png` | Captures CLI et modes de base du control plane (voir [Utilisation](usage.md)) |
