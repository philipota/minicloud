# MiniCloud — spécification consolidée de la plateforme « mini-cloud Azure-compatible »

Date : 2026-12-23
Statut : à approuver — document de référence consolidé

Ce document consolide les décisions des specs et du plan de complétion MiniCloud.
Il remplace les choix itératifs antérieurs lorsqu'ils divergent : **MariaDB uniquement**
(pas de MySQL), **Valkey et Memcached** (pas de Redis public), **Key Vault compatible API
Azure** sans Vaultwarden, **compatibilité Azure généralisée**, **administration dans les
quatre surfaces API/CLI/portail/Terraform (OpenTofu)**, réutilisation de composants open
source, **stockage objet unifié autour de MinIO/S3**, **ActiveMQ Artemis seul courtier
de messages**, **services partagés avec comptes utilisateurs automatiques** (**MiniCloud
Chat**, backend interne Snikket/Prosody, **MiniCloud Meet**, backend interne Jitsi Meet,
et **MiniCloud Drive / Sync-in**) et **noms publics génériques** (Snikket/Jitsi restent
des détails de backend internes).

Specs et plans liés :

- `docs/superpowers/specs/2026-12-21-mini-cloud-design.md`
- `docs/superpowers/specs/2026-12-22-minicloud-full-opentofu-infrastructure-design.md`
- `docs/superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md`
- `docs/superpowers/plans/2026-12-23-minicloud-mini-azure-completion.md`
- `docs/superpowers/specs/2026-12-17-arp-homelab-platform-design.md` (historique ; les
  mentions Vaultwarden sont superseded)

## 1. But et principes

MiniCloud est un mini-cloud auto-hébergé, déclaratif, sécurisé et pratique, exposant à
ses utilisateurs des ressources comparables à celles d'Azure tout en restant exploitable
sur un hôte unique (Podman/systemd ou k3s mono-nœud). Un utilisateur doit pouvoir
déclarer, consommer et administrer toutes les ressources via API, CLI, portail et
Terraform/OpenTofu, avec le même RBAC, le même audit et les mêmes contrôles de sécurité.

Principes non négociables :

1. **Sécurité d'abord** : TLS vérifié partout, secrets jamais en clair, PKI interne,
   jetons courts et aucun secret longue durée par défaut.
2. **API-first et administrable partout** : aucune nouvelle fonctionnalité réservée à
   l'API, au CLI ou à un réglage caché ; chaque capacité est exposée dans les quatre
   surfaces d'administration.
3. **Réutilisation plutôt que réinvention** : utiliser les composants et bibliothèques
   open source maintenus quand ils couvrent le besoin ; le code MiniCloud se limite au
   control plane, aux contrats, aux adaptateurs de compatibilité et à l'orchestration
   de sécurité.
4. **Un seul moteur par capacité** : pas de doublons de services (pas de second stockage
   d'objets pour Blob, pas de second courtier pour AMQP/MQTT).
5. **Compatibilité Azure progressive et vérifiée** : les surfaces Azure-compatibles sont
   additives, documentées par une matrice SDK et testées ; les opérations non supportées
   échouent proprement sans jamais simuler un succès.
6. **Transparence** : les limites réelles (mono-nœud, pas de HA multi-nœuds, opérations
   SDK non supportées) sont documentées et testées.

## 2. Décisions structurantes

### 2.1 Identité, PKI, TLS et identités managées

- OIDC/OAuth2 natif MiniCloud avec autorités `/identity/{tenant}/v1` et `/v2.0`,
  découverte, JWKS, `authorization_code` + PKCE, `refresh_token`, `client_credentials`
  pour applications confidentielles (secret ou certificat `private_key_jwt`) et service
  principals.
- MSI système et user-assigned avec sidecar local par pod, certificat client ECDSA P-256
  monté uniquement dans le sidecar, assertion ES256 et jetons RS256 courts. Le conteneur
  applicatif ne voit jamais la clé privée.
- Compatibilité `azure-identity` (`ManagedIdentityCredential`,
  `ClientSecretCredential`, `ClientCertificateCredential`) et MSAL/OIDC documentée et
  testée sur les flux supportés.
- PKI interne : CA racine/intermédiaire ECDSA P-384, feuilles ECDSA P-256 90 jours,
  rotation avec chevauchement, trust bundle distribué, ACME Let's Encrypt optionnel
  (HTTP-01/TLS-ALPN-01 et DNS-01 multi-providers).
- TLS interne obligatoire sur tous les ports privés et entre composants ; aucun
  `tls_insecure_skip_verify` ni équivalent. Les moteurs natifs PostgreSQL et MariaDB
  rechargent leurs certificats sans redémarrage manuel.

### 2.2 Données, caches et stockage

- **SQL** : PostgreSQL et **MariaDB uniquement**. `sql/mysql` est retiré du catalogue
  public et des exemples/docs/portail ; un ancien type ne doit jamais lancer une image
  MySQL (migration explicite ou alias caché vers MariaDB).
- **Cache** : **Valkey** (`cache/valkey`) et **Memcached** (`cache/memcached`). Redis
  est retiré des noms publics, images par défaut, docs et exemples ; `db/redis` ne peut
  rester qu'un alias caché de migration vers Valkey. Memcached n'a pas de TLS natif
  standard : TLS obligatoire via le sidecar interne, pas d'exposition publique.
- **Stockage objet unifié** : une seule solution backend, **MinIO** (déjà utilisée pour
  S3), un seul namespace de buckets/objets, une seule gestion de quotas, versioning,
  lifecycle, backup/restore et credentials. Le service expose plusieurs protocoles
  au-dessus de ces mêmes données :
  - API **S3** (existante, conservée) ;
  - API **Azure Blob REST** compatible (`azure-storage-blob`, comptes/containers/blobs,
    ETag, metadata, `nextLink`, `x-ms-version`, auth MSI/SPN et clé/SAS si activée).
  Le type public `storage/object` (« MiniCloud Object Storage ») est le contrat unifié ;
  `storage/s3` reste un alias compatible pour les clients existants. Aucun second
  service de stockage Blob ni synchronisation entre deux backends n'est créé.
- **Drive** : espace fichiers/synchronisation/WebDAV existant, distinct du stockage objet.

### 2.3 Messagerie

- **ActiveMQ Artemis** est l'unique backend de messagerie managée (`messaging/broker`).
  Il expose nativement les protocoles **AMQP 1.0, JMS et MQTT 5** (ainsi que les
  protocoles Artemis nécessaires en interne) pour les files, topics, abonnements et
  clients.
- La compatibilité Azure Service Bus / Event Hubs est fournie au-dessus d'Artemis via
  AMQP 1.0 et CBS/JWT (auth MSI/SPN), avec les opérations SDK supportées documentées.
  On réutilise les bibliothèques/implémentations AMQP open source maintenues (Artemis,
  clients/routeurs AMQP) ; MiniCloud n'implémente pas un moteur de courtier ni un
  protocole wire depuis zéro.
- Les anciens types `messaging/eventbroker` (NATS) et `messaging/mqtt` (Mosquitto)
  sortent du catalogue public et ne sont plus déployés. Ils deviennent au plus des alias
  cachés de migration vers Artemis ou renvoient une erreur de migration explicite.
  L'alias `messaging/artemis` est consolidé vers `messaging/broker`.

### 2.4 Secrets et coffres

- **KeyVault natif** avec data plane **Azure Key Vault compatible** : secrets, keys et
  certificates versionnés, `api-version`, formes JSON et erreurs Azure, SDK
  `azure-keyvault-secrets`, `azure-keyvault-keys`, `azure-keyvault-certificates`.
- Les coffres natifs (`/vault/sets`) et Transit MiniCloud restent disponibles et
  partagent le même modèle de secrets/chiffrement/rotation/audit.
- **Vaultwarden et vaultwarden-secrets-api sont supprimés** des déploiements, exemples,
  variables, templates et docs actifs. KeyVault/Vault/Transit sont la solution interne
  unique. Les specs historiques sont marquées superseded.

### 2.5 Réutilisation de l'open source

- Backends et composants retenus : PostgreSQL, MariaDB, Valkey, Memcached, MinIO,
  ActiveMQ Artemis, Forgejo, Sync-in, Snikket (Prosody), Jitsi Meet, wg-easy, nginx,
  certmagic/acmez, miekg/dns, bibliothèques OIDC/JWT, SDK/clients de protocole open
  source.
- Chaque choix est consigné avec version épinglée, licence, mainteneur, surface
  supportée et tests de compatibilité. Une bibliothèque/composant maintenu est préféré
  à une réimplémentation interne ; un code interne n'est justifié que pour le control
  plane, les contrats MiniCloud, l'orchestration TLS/MSI/RBAC ou un adaptateur de
  compatibilité mince sans équivalent open source raisonnable.
- Interdiction de dupliquer un moteur : un backend par capacité (MinIO pour tout l'objet,
  Artemis pour toute la messagerie, MariaDB/PostgreSQL pour SQL, Valkey/Memcached pour
  le cache).

### 2.6 Services partagés et comptes utilisateurs automatiques

- **Service partagé** : service déployé une fois au niveau plateforme (`scope: platform`,
  `shared: true`), accessible à tous les utilisateurs actifs d'un tenant sans création
  d'une ressource par souscription. Il est listé dans `GET /api/v1/platform/services`,
  configurable par tenant/plateforme et sauvegardé/restauré.
- **MiniCloud Chat** (`shared/chat`) : nom public générique du service de messagerie
  instantanée et groupes, équivalent fonctionnel de Google Chat / Microsoft Teams / Slack.
  Le backend open source **Snikket/Prosody** est un détail d'implémentation interne,
  remplaçable, documenté uniquement dans le registre des composants et la documentation
  d'exploitation ; il n'apparaît pas dans les contrats publics API/CLI/portail/Terraform.
  L'instance est partagée (messages 1:1, groupes/MUC, invitations), avec TLS interne,
  stockage persistant et backup/restore. Chaque utilisateur actif de MiniCloud reçoit
  automatiquement un compte MiniCloud Chat avec un JID déterministe et unique par tenant
  (dérivé de `tenantUID` + `principalUID`, sans collision inter-tenant), nom et email
  synchronisés. L'authentification utilise le chemin SSO maintenu par le backend
  (OIDC/authentification externe) s'il est disponible dans la version épinglée ; sinon
  l'adaptateur crée le compte via l'interface officielle et remet un lien/secret court à
  usage unique par le portail ou KeyVault, sans intervention administrateur et sans
  secret dans les logs. La désactivation/suppression d'un utilisateur bloque l'accès
  immédiatement, puis désactive/nettoye le compte selon la politique de rétention.
- **MiniCloud Drive (Sync-in)** (`shared/drive`) : le service de type Google Drive
  s'appelle **MiniCloud Drive** et s'appuie sur le backend open source **Sync-in**. Une
  instance partagée fournit automatiquement à chaque utilisateur actif un compte et un
  espace personnel (quota par plan/tenant, endpoints HTTP/WebDAV, SSO OIDC MiniCloud,
  permissions par groupes). Les ressources `storage/drive` restent disponibles pour des
  drives d'équipe/projet dédiés sur le même moteur et le même contrat ; il n'y a pas de
  second moteur Drive.
- **MiniCloud VPN** (`shared/vpn`) : service partagé d'accès VPN WireGuard pour les
  utilisateurs autorisés. Un utilisateur doté de la permission `shared/vpn/connect` peut
  se connecter sans compte administrateur et créer, lister, révoquer/configurer ses
  propres accès (un ou plusieurs profils/peers) depuis le portail, le CLI ou l'API ; il
  ne voit ni ne gère les accès des autres utilisateurs. Les identifiants/clés privées
  sont livrés uniquement dans une réponse TLS autorisée ou via KeyVault, jamais dans
  l'audit, les logs ou les listes non sensibles. Les permissions sont vérifiées via le
  RBAC MiniCloud commun et synchronisées avec l'état du compte utilisateur.
- **Permissions spécifiques des services partagés** : l'activation d'un service ne donne
  pas automatiquement tous les droits. Les actions sont contrôlées par des permissions
  RBAC dédiées (`shared/chat/use`, `shared/meet/create`, `shared/drive/use`,
  `shared/vpn/connect`) assignables par rôle intégré ou personnalisé, au scope tenant.
  Les API/CLI/portail exposent l'union des permissions effectives de l'utilisateur ; les
  tests vérifient qu'un lecteur sans permission ne peut ni créer de réunion ni se
  connecter au VPN, et qu'un rôle personnalisé peut accorder uniquement le droit voulu.
- **Registre de provisioning** : `SharedServiceAccount { UID, TenantUID, PrincipalUID,
  ServiceID, ExternalID/JID/URI, Status (Pending|Active|Disabled|Failed|Deleted), Quota,
  LastSyncedAt, Error }`. Aucune valeur secrète n'est renvoyée par l'API, écrite dans
  l'audit ou les logs. Le registre est la source de vérité de l'état de provisioning ;
  les identifiants externes sont déterministes ou conservés de façon stable.
- **Automatisation et réconciliation** : un contrôleur idempotent réagit aux événements
  d'annuaire (création, modification nom/email/subject, activation/désactivation,
  suppression, changement de groupe/tenant) et aux changements de configuration d'un
  service partagé. L'activation d'un service fait un backfill de tous les utilisateurs
  actifs existants ; une réconciliation périodique détecte et corrige les dérives avec
  retries/backoff ; les échecs sont visibles dans les statuts et audit/notify sans fuite
  de secret.
- **Identité, rôles et isolation** : la clé d'identité est le principal MiniCloud
  (`tenantUID/principalUID`). Par défaut, tout utilisateur actif devient compte
  utilisateur standard ; les groupes MiniCloud sont mappés vers les groupes/permissions
  du service (par exemple rôles Sync-in) et les administrateurs du tenant vers les rôles
  d'administration si configuré. Les comptes sont isolés par tenant ; les SPN/MSI ne
  reçoivent pas de compte humain automatique sauf règle explicite, mais les API
  d'administration partagées acceptent MSI/SPN via le middleware RBAC/audit commun.
- **MiniCloud Meet** (`shared/meet`) : service partagé de visioconférence basé sur
  **Jitsi Meet** (Jitsi Videobridge, Prosody, Jicofo, interface web), avec TLS interne,
  TURN optionnel, quotas raisonnables pour un homelab familial (une instance JVB,
  limites CPU/mémoire/participants/réunions concurrentes, pas d'enregistrement ni de
  transcription par défaut, pas de HA multi-nœuds). Seuls les utilisateurs **actifs**
  authentifiés MiniCloud (OIDC/JWT Jitsi adossé à MiniCloud) peuvent créer une
  réunion ; la création est refusée aux invités anonymes, aux utilisateurs désactivés
  et aux identités sans droit. Le créateur obtient une salle et un lien partageable
  pour faire rejoindre des invités selon la politique configurée (lobby, mot de passe,
  modération, expiration, quota). Chaque réunion est journalisée/auditée sans secret
  (`SharedMeeting` : salle, propriétaire, tenant, création, expiration, politique) et
  reste administrable dans les quatre surfaces. Jitsi Meet est l'unique moteur visio.
- **Administration dans les quatre surfaces** : activation/désactivation, domaine,
  quotas par défaut, mapping de groupes, `autoProvision`, statut des comptes et
  déclenchement d'une réconciliation sont disponibles via API, CLI, portail et
  Terraform/OpenTofu. Le portail expose les entrées « MiniCloud Chat » et « MiniCloud Drive »
  dans Services MiniCloud avec accès direct et état du compte. Terraform utilise une
  ressource `minicloud_shared_service` pour la configuration et une data source
  `minicloud_shared_service_accounts` pour l'état ; les comptes utilisateurs ne sont pas
  créés manuellement dans HCL car ils découlent de l'annuaire.

## 3. Compatibilité Azure et authentification universelle

### 3.1 Surfaces

- **Management plane** : API MiniCloud `/api/v1` existante + routeur ARM-like
  `/subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}/{name}`, IDs et
  opérations stables, `api-version`, erreurs JSON Azure, `x-ms-request-id`, pagination
  `nextLink`, ETag/If-Match et LRO (`Location`, `Retry-After`,
  `Azure-AsyncOperation`) quand applicable.
- **Data planes Azure-compatibles** : Key Vault (secrets/keys/certificates), Object
  Storage (Azure Blob REST au-dessus de MinIO), Service Bus/Event Hubs (AMQP 1.0 +
  CBS/JWT au-dessus d'Artemis), DNS management Azure-like, endpoints HTTP/TLS uniques
  pour Web/Container Apps, métriques/health/audit.
- Les APIs MiniCloud historiques restent compatibles ; les surfaces Azure sont additives
  ou routées par hostname/préfixe. Les correspondances sont listées dans
  `docs/compatibility/azure-sdk-matrix.md` avec statut supporté/non supporté.

### 3.2 MSI et Service Principal partout

- Tout endpoint management et data plane accepte indifféremment un jeton court émis par
  MiniCloud Identity pour :
  - une MSI système ;
  - une MSI user-assigned ;
  - un service principal (secret ou certificat) ;
  - une application OAuth liée à un service principal.
- Même middleware d'authentification, mêmes vérifications de signature/JWKS, tenant,
  expiration, audience/scopes et mêmes règles RBAC/audit/refus après suppression ou
  désactivation.
- Les scopes/audiences Azure demandés par les SDK (`https://vault.azure.net/.default`,
  `https://storage.azure.com/.default`,
  `https://ossrdbms-aad.database.windows.net/.default`,
  `https://servicebus.azure.net/.default`,
  `https://management.azure.com/.default`, etc.) sont acceptés et mappés au service
  concerné.
- Les pods peuvent recevoir plusieurs MSI et/ou credentials SPN échangés par le sidecar
  sans exposer de secret au conteneur applicatif.

## 4. Catalogue cible des ressources

| Domaine | Ressource/objet canonique | Backend open source | Surface/Azure compatibility | Remplace/interdit |
|---|---|---|---|---|
| Organisation | tenant, subscription, project, resource group, tags, locks, quotas | natif | management API + ARM-like | — |
| Identité | users, groups, roles, assignments, service principals, OIDC apps, federated credentials | natif | OIDC/MSAL, OAuth2 | — |
| MSI | MSI système/user-assigned, sidecar | natif | IMDS/App Service, `azure-identity` | — |
| Secrets | `security/keyvault`, vault sets, transit keys | natif | API Key Vault Azure | **Vaultwarden supprimé** |
| SQL | `sql/postgresql`, `sql/mariadb` | PostgreSQL, MariaDB | wire SQL + TLS, token MSI/SPN | **MySQL interdit** |
| Cache | `cache/valkey`, `cache/memcached` | Valkey, Memcached | clients standards + TLS/auth | **Redis retiré du public** |
| Stockage objet | `storage/object` (alias `storage/s3`) | MinIO unique | S3 + Azure Blob REST sur mêmes données | **pas de second backend Blob** |
| Fichiers | `shared/drive` (MiniCloud Drive, comptes personnels auto) + `storage/drive` (drives dédiés) | Sync-in unique | HTTP/WebDAV, OIDC SSO, provisioning automatique | pas de second moteur Drive |
| Chat / XMPP | `shared/chat` — **MiniCloud Chat** (comptes utilisateurs auto) | Snikket/Prosody (interne) | XMPP TLS, SSO ou accès court, groupes/MUC | nom public générique ; Snikket seul moteur interne |
| Visioconférence | `shared/meet` — **MiniCloud Meet** | Jitsi Meet (interne) | OIDC/JWT, création réunion utilisateur actif, lien invité, lobby/quota | Jitsi seul moteur visio |
| VPN | `shared/vpn` — **MiniCloud VPN** | WireGuard (interne) | Accès personnel self-service, clés par utilisateur, permissions RBAC | Pas de compte admin requis pour ses propres accès |
| Git | `dev/git` | Forgejo | HTTP/Git TLS | — |
| Messagerie | `messaging/broker` | ActiveMQ Artemis | AMQP 1.0, JMS, MQTT 5, Azure Service Bus/Event Hubs AMQP/CBS | **NATS et Mosquitto retirés** |
| Réseau | DNS zone/records, ingress, DDNS, `network/vpn` | natif, wg-easy | DNS Azure-like, RFC2136/DDNS, ACME | — |
| Web/Compute | `web/static`, `compute/container-app` | nginx, OCI | HTTP(S) interne/public, TLS/MSI | — |
| PKI | CA, feuilles, trust bundle, ACME | natif + acmez | certificats TLS, rotation/reload | — |
| Notifications | `notify/notify` | natif | API/UI/CLI/TF | Gotify legacy caché |
| Backups/Ops | backups/restore, audit, health, metrics | natif + content-addressed | API/CLI/portail/TF | — |

## 5. Administration dans les quatre surfaces

Toute nouvelle fonctionnalité (ressource, action, réglage versionné, statut, provider
DNS, protocole de stockage/messagerie, credentials courts, identité, PKI, backup,
observabilité, services partagés MiniCloud Chat, MiniCloud Meet, MiniCloud Drive et
MiniCloud VPN, comptes automatiques, permissions spécifiques, réunions et réconciliation) doit être administrable de façon cohérente :

1. **API** : endpoint REST `/api/v1` (ou surface Azure-compatible additive) avec schéma
   OpenAPI, validation, RBAC, audit, ETag/LRO/erreurs standard, et opérations de
   lecture/écriture/action/statut selon le cas.
2. **CLI** : commande `minicloud ...` utilisant l'API (aucune manipulation directe d'un
   backend), sortie JSON/table, codes d'erreur cohérents, secrets jamais affichés.
3. **Portail** : écran et actions accessibles par navigation, formulaires dérivés des
   schémas/catalogues, champs secrets en écriture seule, statut/erreurs sans secret,
   permissions reflétées.
4. **Terraform/OpenTofu** : ressource/data source typée du provider `minicloud/minicloud`
   avec Create/Read/Update/Delete/Import, détection de dérive, attributs sensibles
   marqués `sensitive`, et ressource `minicloud_setting` pour les réglages versionnés
   sans objet dédié. Aucun `null_resource`, provisioner ou script shell arbitraire.

Un manifeste de capacités (`docs/reference/admin-surface-matrix.md`) liste chaque
capacité avec les colonnes API, CLI, portail, Terraform/OpenTofu, tests et limites. La CI
échoue si une capacité annoncée n'a pas ses quatre surfaces ou si une surface existe sans
contrat testé. Les formulaires portail et les commandes CLI réutilisent les schémas et
l'API existants plutôt que de dupliquer la logique métier.

## 6. Réseau, runtime et exploitation

- Chaque resource joignable publie un hostname interne stable
  (`<name>.<project>.<tenant>.<internalDomain>`), un port et une URL TLS ; les sorties
  `host`/`port` historiques restent compatibles pour l'hôte, mais les pods consomment
  les endpoints internes résolus par DNS/ingress/Service k3s.
- Runtime local (pods Podman avec sidecars MSI/TLS) et k3s (Deployments, Services
  ClusterIP, ConfigMaps/Secrets, PVC, NetworkPolicy, hostPath limité aux certificats)
  présentent les mêmes contrats ; aucun port de sidecar n'est publié.
- Sauvegardes/restauration testées pour les services à état (SQL, object storage,
  Drive, Git, vault, MiniCloud Chat, MiniCloud Meet et comptes/espaces partagés) ; santé, métriques, audit et
  notifications accessibles dans les quatre surfaces ; RPO/RTO et limites documentés.
- Runtime mono-nœud, k3s mono-nœud/Deployment : pas de promesse HA multi-nœuds.

## 7. Critères d'acceptation

1. Un utilisateur crée via Terraform/OpenTofu (et retrouve dans API/CLI/portail) un
   projet, une MariaDB, un stockage objet, un Container App Python avec MSI, un secret
   KeyVault et une sauvegarde ; l'application se connecte en TLS vérifié via un hostname
   interne, sans mot de passe longue durée dans l'application ou le state.
2. `ManagedIdentityCredential` obtient réellement un jeton du sidecar et les clients
   MSAL fonctionnent sur `/identity/<tenant>/v1` et `/v2.0` pour les flux documentés ;
   les flux non supportés sont refusés explicitement.
3. Un même appel API/management/data plane produit le même résultat RBAC/audit avec
   MSI système, MSI user-assigned, SPN secret ou SPN certificat.
4. Les SDK Azure supportés (Key Vault, Blob, Service Bus/Event Hubs selon la matrice,
   DNS, etc.) fonctionnent contre les surfaces MiniCloud ; les limites sont testées.
5. Le stockage objet est unique : MinIO/S3 et Azure Blob REST partagent les mêmes
   buckets/objets/quotas/backups, sans second backend.
6. La messagerie est unique : Artemis fournit AMQP 1.0, JMS, MQTT 5 et la compatibilité
   Azure Service Bus/Event Hubs ; aucun déploiement NATS/Mosquitto public.
7. Le catalogue public expose MariaDB, PostgreSQL, Valkey, Memcached, object storage
   unifié et Artemis ; il n'expose ni MySQL, ni Redis, ni Vaultwarden, ni NATS/Mosquitto,
   ni second stockage Blob.
8. Toute nouvelle capacité figure dans la matrice d'administration avec API, CLI,
   portail, Terraform/OpenTofu et tests verts ; la CI, les scans sécurité, Graphify et la
   documentation sont à jour et honnêtes sur les limites.
9. Chaque utilisateur actif de MiniCloud dispose automatiquement, sans action
   administrateur, d'un compte MiniCloud Chat et d'un compte/espace personnel MiniCloud Drive
   (Sync-in), avec SSO ou accès sûr sans secret exposé ; les modifications et
   désactivations/suppressions utilisateur sont propagées dans un délai borné, et
   l'activation d'un service partagé fait un backfill des utilisateurs existants.
10. Les services partagés MiniCloud Chat, MiniCloud Meet et MiniCloud Drive sont administrables dans API, CLI,
    portail et Terraform/OpenTofu (configuration, statut des comptes/réunions, réconciliation),
    isolés par tenant, sauvegardés/restaurés, et n'introduisent aucun second moteur
    XMPP, visio ou Drive.
11. MiniCloud Meet permet à chaque utilisateur actif disposant de `shared/meet/create` de créer une réunion et de partager
    un lien invité ; seule la création est réservée aux utilisateurs authentifiés, les
    invités pouvant rejoindre selon la politique de la salle ; un utilisateur désactivé
    ne peut plus créer de réunion. Les limites homelab (une instance JVB, quotas,
    bande passante/UDP/TURN, pas de HA ni d'enregistrement par défaut) sont documentées.
12. MiniCloud VPN permet à un utilisateur ayant `shared/vpn/connect` de configurer ses
    propres accès sans être administrateur ; les autres utilisateurs et lecteurs sans
    permission sont refusés. Les services Chat/Meet/Drive/VPN vérifient chacun leur
    permission RBAC spécifique et l'exposent dans le portail/CLI/API/Terraform.
