# Matrice de compatibilité (SDK, surfaces, limites)

Cette matrice décrit ce qui est **réellement disponible aujourd'hui**, ce qui
n'est que **partiel**, et ce qui reste une **cible**. Une surface marquée
`Cible` ou `Non supporté` ne doit jamais répondre par un succès silencieux :
l'implémentation renvoie une erreur explicite (`404`, `409`, `501` ou code
dédié) et l'absence de l'opération est listée ci-dessous.

## Légende

| Statut | Signification |
|---|---|
| `Supporté` | Comportement vérifié par des tests wire-level dans le dépôt et exposé par le serveur. |
| `Partiel` | Une partie du contrat existe ; les limites sont explicites. |
| `Cible` | Contrat planifié ; non exposé par le serveur à ce stade. |
| `Non supporté` | Hors périmètre ; refus propre obligatoire. |

Dernière mise à jour : 2026-12-23. Le socle transverse
`internal/cloudcompat` est testé et consommé par le serveur pour : le data plane
Key Vault (`/api/v1/keyvault/{vault}/...`), le Blob REST monté sur
`/api/v1/storage/objects/` (alias `/api/v1/storage/`, `/api/v1/blob/`) et routé par
hostname, le routeur ARM-like `GET/HEAD`, les endpoints de validation de jeton
SQL/cache (`POST /api/v1/sql/token`, `/api/v1/cache/token`), la
gestion/runtime HTTP Messaging (`/api/v1/messaging/...`, sans préfixe d'API
spécifique à un fournisseur) et le management DNS-like
(`/api/v1/dns/zones/...`). Plusieurs de
ces surfaces exigent un **adaptateur injecté** (backend Blob, broker/admin
Messaging, backend DNS) et répondent `503 ServiceUnavailable` sans lui ; voir
les limites par service et `docs/operations/cloud-compat-surfaces.md`. Les
renommages de surfaces publiques (CLI, Terraform/OpenTofu, portail, audit,
clé persistée DNS) sont récapitulés dans
`docs/operations/migration-vendor-neutral.md`.

## Authentification et identité

| Besoin | Surface / SDK cible | Auth MSI/SPN | Statut | Limites |
|---|---|---|---|---|
| Utilisateur (web/CLI) | OIDC/OAuth v2 `/identity/{tenantUid}/v1` et `/v2.0`, MSAL Python/Node/Go/Java/C# (`authorization_code` + PKCE, refresh, `userinfo`) | Utilisateur ; pas MSI/SPN | `Supporté` | L'application doit déclarer ses redirect URIs et ses scopes. Les autorités publiques ne sont pas prises en charge ; configurer l'autorité MiniCloud. |
| Service principal par secret | `ClientSecretCredential` (`azure-identity`), `ConfidentialClientApplication` (MSAL) avec `client_credentials` | SPN | `Supporté` | Utiliser le `clientId` et le secret du service principal MiniCloud. Le service principal lié porte le RBAC et l'audit. |
| Service principal par certificat | `ClientCertificateCredential` (`azure-identity`), `private_key_jwt` / MSAL certificat | SPN | `Supporté` | Certificat enregistré sur l'application ; assertion courte (≤ 10 min) à `jti` anti-rejeu. Algorithmes disponibles : ES256/RS256/PS256/EdDSA. |
| MSI système ou user-assigned dans un pod | Endpoint local du sidecar (`IDENTITY_ENDPOINT`/`IDENTITY_HEADER` ou `MSI_ENDPOINT`/`MSI_SECRET`), `azure-identity.ManagedIdentityCredential` (Python/Node/Go/Java/C#) et MSAL Managed Identity (`ManagedIdentityClient` Python ≥ 1.29, `ManagedIdentityApplication` Node/Go) | MSI | `Supporté` | Le certificat reste dans le sidecar ; aucun secret longue durée dans le conteneur. GET/POST, `Metadata: true` ou `X-IDENTITY-HEADER`, `api-version`, `resource` ou `scope`, sélecteurs `client_id`/`object_id`/`msi_res_id` (`mi_res_id` accepté pour App Service/MSAL). Plusieurs identités exigent un sélecteur. MiniCloud injecte `IDENTITY_ENDPOINT`/`IDENTITY_HEADER`, `MSI_ENDPOINT`/`MSI_SECRET` et `AZURE_POD_IDENTITY_AUTHORITY_HOST` (nom explicitement lu par MSAL Python/TypeScript/Java/C# pour le fallback IMDS/VM). `IMDS_ENDPOINT` et `IDENTITY_SERVER_THUMBPRINT` ne sont pas injectées (elles activeraient Azure Arc/Service Fabric) ; les variables de région restent absentes. |
| `DefaultAzureCredential` | `azure-identity` | MSI ou SPN | `Partiel` | Fonctionne uniquement si la chaîne atteint une source supportée (`ManagedIdentityCredential` via le sidecar, ou secret/certificat SPN configuré). Les autres sources (CLI cloud public, Arc, etc.) ne sont pas supportées. |
| Échange de jeton fédéré / `WorkloadIdentityCredential` | Kubernetes/OIDC subject token → jeton MiniCloud | Fédéré | `Supporté` | Un `federatedIdentityCredential` (issuer, subject, audiences) attaché à une identité user-assigned autorise l'échange d'une assertion OIDC courte contre un jeton MiniCloud (voir `docs/compatibility/msal-cloud-identity.md`). Le subject token est émis par l'IdP fédéré ; MiniCloud vérifie issuer/subject/audience avant d'émettre. Le sidecar injecte `IDENTITY_HEADER`/`MSI_SECRET` pour les clients MSAL/azure-identity. |
| Middleware d'authentification universel | Bearer JWT MSI/SPN/user sur surfaces de ressources et data planes | MSI + SPN | `Partiel` | Le socle de mapping des scopes et d'en-têtes/erreurs compatibles existe et est utilisé par Key Vault, Blob, ressources, Messaging et DNS. Toutes les surfaces n'ont pas la même politique de scope (les routes de management Messaging/DNS acceptent le scope service ou management + RBAC ; SQL/cache token valident le bearer). |
| Jeton expiré / mauvais tenant / mauvais scope / principal supprimé | Tous endpoints | MSI/SPN | `Partiel` | Key Vault renvoie `401`/`403` en erreur compatible sans fuite de jeton ; Blob/ressources/Messaging/DNS et gateways SQL/cache sont testés au niveau serveur. La disponibilité réelle dépend des backends injectés (sinon `503`). |

### Scopes mappés par `internal/cloudcompat`

Les scopes sont normalisés en `https://<hôte-minuscule>/.default` (les formes
sans `/.default`, avec slash final, casse ou hôte en majuscules sont acceptées).
Un scope inconnu est refusé (`ErrUnsupportedScope`) ; un scope mal formé ou en
HTTP est refusé (`ErrInvalidScope`). Le mapping indique le service MiniCloud et
les permissions RBAC qui peuvent être contrôlées avec ce jeton ; il **ne
remplace pas** le RBAC (les rôles/assignations restent la décision finale).

| Scope compatible | Service MiniCloud | Permissions MiniCloud associées | Statut |
|---|---|---|---|
| `https://vault.azure.net/.default` | `vault` | `vault/read`, `vault/write`, `vault/reveal`, `transit/read`, `transit/write`, `transit/encrypt`, `transit/decrypt` | Mapping `Supporté` ; consommé par le data plane Key Vault (`/api/v1/keyvault/...`) |
| `https://storage.azure.com/.default` | `s3` | `resources/read`, `resources/write`, `resources/delete` | Mapping `Supporté` ; consommé par le handler Blob monté (`/api/v1/storage/objects/...`), avec backend MinIO ou injecté |
| `https://ossrdbms-aad.database.windows.net/.default` | `sql` | `resources/read`, `resources/write`, `resources/action` | Mapping `Supporté` ; endpoint de validation de jeton `POST /api/v1/sql/token` monté (pas de listener proxy SQL par défaut) |
| `https://servicebus.azure.net/.default` | `messaging` | `resources/read`, `resources/write`, `resources/action` | Mapping `Supporté` ; consommé par `POST /api/v1/messaging/token` et le management/runtime HTTP Messaging (scope `servicebus.azure.net` ou `management.azure.com`). Le gateway JWT/CBS accepte aussi l'audience `https://eventhubs.azure.net` pour la validation de jeton ; `ResolveScope` ne mappe pas ce scope pour les routes de management HTTP. |
| `https://management.azure.com/.default` | `management` | Actions control plane (`resources/*`, `locks/manage`, `rbac/manage`, `audit/read`, `projects/manage`, `serviceprincipals/manage`, `quotas/read`, `settings/read`, `settings/manage`, `providers/manage`, `backups/manage`) | Mapping `Supporté` ; consommé par le routeur de ressources `GET/HEAD` monté et par le management DNS |

Le scope natif `api://minicloud/...` reste géré par la surface OIDC MiniCloud
existante et n'est pas transformé en scope par ce package.

## Matrice services × surfaces

| Service / composant | Surface compatible | SDK / outils cibles | Auth MSI/SPN | Statut | Limites et refus attendus |
|---|---|---|---|---|---|
| Control plane / ressources | `GET/HEAD /subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}/{name}` et collections, alias `/api/v1/resources/...`, `/subscriptions/...`, hostnames de management | `azure-mgmt-*` (lecture), `az` CLI via cloud custom, SDK HTTP | Bearer MSI/SPN, scope `management.azure.com` | `Partiel` | Le socle `internal/cloudcompat` fournit IDs de ressources, erreurs, LRO, pagination ; `ResourceAPIHandler` est **monté** en `GET/HEAD` et résout les ressources MiniCloud via le store/RBAC. Pas de `PUT/DELETE` ressources, pas de déploiements de templates, pas de policy/RBAC natifs, pas de couverture complète `azure-mgmt-*`. |
| Identity / OIDC | Découverte OIDC, JWKS, `/authorize`, `/token`, `/userinfo`, `/revoke`, `/introspect` ; `/v1` et `/v2.0` | MSAL Python/Node/Go/Java/C#, `azure-identity` | Utilisateur, SPN secret/cert, MSI (émission de jetons) | `Supporté` | Voir `docs/compatibility/msal-cloud-identity.md`. Autorité publique hors périmètre ; `azure-identity` doit pointer vers l'autorité MiniCloud. |
| MSI | Sidecar local IMDS/App Service | `azure-identity` `ManagedIdentityCredential`, MSAL Python `ManagedIdentityClient`, MSAL Node/Go `ManagedIdentityApplication` | MSI système/user-assigned | `Supporté` | Détails dans `docs/compatibility/msal-cloud-identity.md`. **Multi-identités compatible Azure** : identité système + plusieurs user-assigned sur un même pod, sélection `client_id`/`object_id`/`msi_res_id`, identité système par défaut sans sélecteur. Jetons MSI 5 min, enregistrés pour révocation/introspection immédiates côté MiniCloud ; rôles à privilèges élevés (`owner`, `rbac/manage`, etc.) refusés pour les identités managées. Test E2E CI avec MSAL Python réel (système + user-assigned) ; aucun nom de variable préfixé par un fournisseur cloud requis. |
| Key Vault (secrets, keys, certificates) | REST Key Vault data plane exposé sous `/api/v1/keyvault/{vault}/secrets`, `.../keys`, `.../certificates` (+ versions, opérations de clés), `api-version`, bundles/items, pages `nextLink`, erreurs `SecretNotFound`/`Forbidden` ; routage hostname `*.vault.*` | `azure-keyvault-secrets`, `azure-keyvault-keys`, `azure-keyvault-certificates` avec base URL pointant vers le préfixe/domaine MiniCloud | MSI/SPN/utilisateur, scope `vault.azure.net` → service `vault` + RBAC `vault/*` | `Partiel` | Routes authentifiées, RBAC et auditées sans valeur ; dépôt canonique unifié (`keyvault_vaults`/`keyvault_vault_versions`) chiffré via `secrets.Service`/clé maître, partagé par les coffres plateforme (ex-`/vault/sets`), les ressources `security/keyvault` et les coffres internes `secret://`, avec isolation inter-tenant testée, inventaire/historique sans valeur et alias `/vault/sets` compatible. Limites : pas de hostname public réel, pas de Managed HSM ni de clés matérielles, pas de surface Terraform dédiée au data plane (les commandes `minicloudctl vault` et l'écran **Coffres & clés** `/vault` couvrent l'inventaire et les opérations) ; opérations/algorithmes non supportés = erreur explicite ; noms d'entrées legacy admis uniquement sur coffres plateforme, grammaire Azure stricte pour ressource/interne. |
| Stockage objet / Blob | Blob REST monté sur `/api/v1/storage/objects/` (alias `/api/v1/storage/blob/`, `/api/v1/storage/`, `/api/v1/objects/`, `/api/v1/blob/`), hostnames `*.blob.*`/`*.blob.core.windows.net`, adossé au même backend MinIO que S3 (containers, blobs, metadata, ETag/`If-Match`, `nextLink`) | `azure-storage-blob`, MinIO/S3 SDK, CLI | MSI/SPN, scope `storage.azure.com` → service `s3` ; clé de compte/SAS cible | `Partiel` | Un seul backend MinIO/S3, aucun second backend Blob. Le backend est construit depuis `MINICLOUD_MINIO_ENDPOINT`/clés ou injecté par `SetBlobBackend` (tests/intégration) ; sans backend, erreur propre. Pas d'ADLS Gen2, pas de SAS/versioning complet, pas de tiers externe. |
| Messagerie / Event Streams | Pont HTTP management/runtime neutre (`/api/v1/messaging/...`, avec `{namespace}` ou le préfixe `namespaces/{ns}`, queues, topics, subscriptions, messages/settle) + `POST /api/v1/messaging/token` (CBS put-token/JWT). Les alias de chemins Event Hubs `eventhubs`/`consumergroups` sont retirés (voir `docs/operations/migration-vendor-neutral.md`). Le même moteur de messagerie sert les routes management/runtime, sans préfixe d'API spécifique à un fournisseur ni duplication. | adaptateurs HTTP compatibles, clients AMQP 1.0/JMS/MQTT 5 vers Artemis | MSI/SPN, scope `servicebus.azure.net`/`management.azure.com` → service `messaging` ; le gateway token accepte aussi `eventhubs.azure.net` ; CBS/JWT et users/clients natifs | `Partiel` | **HTTP bridge only** : pas de listener AMQP 1.0/CBS/MQTT/JMS wire exposé par ces routes, pas de discovery de namespaces, pas de Kafka Event Streams, pas d'offsets/checkpoints/partitions Event Streams réels (les champs de management sont des métadonnées). Sans adaptateur, `503 ServiceUnavailable` : `SetMessagingBackend`/`SetMessagingBroker`/`SetMessagingAdministrator` ou `AttachMessagingArtemis()` (tenté par `server.New` si `deps.Resources` existe ; il n'aboutit que si un provider `messaging/broker` expose `MessagingArtemisAdminSource`, sinon aucune attache et `503`). L'adaptateur Artemis délègue la création/suppression des files/topics à l'admin Artemis, mais les subscriptions et boîtes aux lettres de messages restent un fallback **process-local** (perdu au redémarrage, non visible par les clients Artemis natifs) ; `AllowMemoryFallback` est explicite et réservé au développement. Opérations hors matrice (sessions, scheduling, transactions, rules/filters, batch, renew-lock) refusées `501 OperationNotSupported` ; backend unique ActiveMQ Artemis, pas de second courtier. |
| SQL PostgreSQL/MariaDB | Protocoles wire standards + TLS ; API MiniCloud de credentials courts + endpoint de validation de jeton `POST /api/v1/sql/token` | `psql`, `mariadb`, `psycopg`, PyMySQL, SQLAlchemy, drivers Go/JDBC | MSI/SPN (scope `ossrdbms-aad.database.windows.net`), mot de passe court via `credentials:issue` | `Partiel` | Les ressources SQL, l'émission/révocation de credentials courts (appliqués au moteur PostgreSQL/MariaDB via connexion admin) et le nettoyage contrôleur existent (`docs/operations/database-credentials.md`). `POST /api/v1/sql/token` est monté et valide les jetons MSI/SPN, mais aucun listener/proxy réseau SQL n'est démarré par défaut ; l'API de runtime `/api/v1/gateways...` est montée par `RegisterGatewayRoutes` dans `server.go` pour démarrer/arrêter des écouteurs (état runtime non persistant, manager injectable ou construit paresseusement avec le vérificateur de jetons du serveur) ; aucun jeton AAD natif du moteur. MySQL n'est pas déployé (alias legacy MariaDB). |
| Cache Valkey/Memcached | Endpoints TLS internes, auth ACL/password ou jeton via `POST /api/v1/cache/token` | Clients Valkey/RESP et Memcached, `azure-identity` pour le jeton | MSI/SPN (scope) + ACL/password | `Partiel` | Les ressources cache existent ; l'endpoint de validation de jeton MSI/SPN est monté, mais aucun listener/proxy réseau cache n'est démarré par défaut ; l'API `/api/v1/gateways...` est montée via `RegisterGatewayRoutes` pour piloter le runtime d'écouteurs (état non persistant). Le durcissement TLS/auth complet reste cible. Memcached sans SASL : accès privé documenté uniquement. |
| DNS | Management DNS-like monté sous `/api/v1/dns/zones/`, zones/recordsets, `api-version`, ETag/`If-Match`, pagination + RFC2136/TSIG/DDNS/ACME existants | `azure-mgmt-dns` (sous-ensemble), clients DNS/HTTP | MSI/SPN, scope `management.azure.com` | `Partiel` | Handler monté et `server.New` attache automatiquement `StoreDNSBackend` quand un store est présent ; `SetDNSBackend` permet de remplacer le backend, sinon sans store/backend les appels répondent `503`. Sous-ensemble zones/recordsets (`A`, `AAAA`, `CAA`, `CNAME`, `MX`, `NS`, `PTR`, `SOA`, `SRV`, `TXT`), pas de Private DNS Zones complètes ni couverture exhaustive `azure-mgmt-dns`. Les records persistés utilisent la clé `dnsProperties` ; voir `docs/operations/migration-vendor-neutral.md` pour la précaution de migration de l'ancienne clé `azureProperties`. |
| Web / Container Apps / VPN | Endpoints HTTP(S)/WebDAV/WireGuard existants ; VPN self-service API MiniCloud ; management compatible cible | Clients HTTP/HTTPS, WebDAV, WireGuard, SDK de management si applicable | OIDC utilisateur ; `shared/vpn/connect` pour VPN ; MSI/SPN pour l'API management (cible) | `Partiel` | Les services existent et le VPN est administrable via API/CLI/portail/Terraform MiniCloud (`docs/operations/shared-services.md`), et la lecture de ressources permet de lire les ressources ; les surfaces de management compatible en écriture ne sont pas branchées. Pas de plan de contrôle App Service/Container Apps complet. |
| Notify / Audit / Monitor | API HTTP notify/audit existantes, export/metrics OpenTelemetry/Prometheus ; management compatible cible | Clients HTTP, OpenTelemetry, Prometheus, SDK de monitoring si compatible | MSI/SPN pour l'API (cible) | `Partiel` | Seules les API MiniCloud et l'observabilité exposée existent ; pas d'API de monitoring/Log Analytics complète. |
| Socle transverse `internal/cloudcompat` | Erreurs JSON (`code`, `message`, `innererror`, `requestId`), `x-ms-request-id`, `x-ms-version`, `api-version`, LRO `202` (`Location`, `Azure-AsyncOperation`, `Retry-After`), page `value`/`nextLink`, ETag/`If-Match`, scopes, IDs de ressources, Blob handler, gateways SQL/cache, Messaging/DNS | Utilisé par les handlers Go internes et adaptateurs | N/A (helpers) | `Partiel` | Le package et les handlers sont testés ; Key Vault, Blob, `GET/HEAD` ressources, Messaging HTTP, DNS management et endpoints token SQL/cache sont branchés dans `server.go`. Les backends Blob/Messaging/DNS restent injectables/configurés par adaptateur (sinon `503`), le store DNS est attaché par défaut quand un store existe, et les gateways réseau SQL/cache sont montées via `RegisterGatewayRoutes` dans `server.go`. |

## Messagerie multi-protocoles — matrice réelle (Artemis reste le moteur)

Le modèle d'endpoint (`internal/messagingendpoint`) et le contrôle d'accès
partagé (`AccessController`) décrivent les quatre pattes d'un même
`messaging/broker` (un seul namespace, mêmes files/topics/abonnements). Les
routes de découverte et d'autorisation sont montées par
`RegisterMessagingRoutes()` (appelé dans `server.go`) :
`GET /api/v1/mqtt/endpoints?namespace=...`,
`POST /api/v1/mqtt/authorize` (MQTT 5) et
`POST /api/v1/messaging/authorize` (générique AMQP/JMS/MQTT/HTTP management). **MiniCloud n'implémente aucune
machine à états wire MQTT 5, AMQP 1.0, JMS/OpenWire ou CBS AMQP et ne remplace
pas ActiveMQ Artemis**, seul courtier et moteur wire. Les endpoints retournés
sont des projections du modèle et des outputs de la ressource (host, ports,
TLS, URL, auth), pas des listeners créés par MiniCloud.

| Patte | Endpoint / ports par défaut (TLS) | Auth et contrôle d'accès | Surface MiniCloud réellement exposée | Wire / moteur | Statut | Limites et refus explicites |
|---|---|---|---|---|---|---|
| AMQP 1.0 | `amqp://<host>:5672`, `amqps://<host>:5671` | Compte/client géré (`password`), certificat client/mTLS (`client-certificate`), jeton MSI/SPN (`token`) ; même RBAC, ACL et quotas par identité via `AccessController` | Modèle endpoint + discovery ; autorisation générique `POST /api/v1/messaging/authorize` (avec `protocol=amqp`) ; pont HTTP Messaging/Event Streams séparé | Aucune machine à états AMQP 1.0 ni trame CBS dans MiniCloud ; accepteur AMQP natif porté par Artemis | `Partiel` | Les clients AMQP natifs doivent se connecter directement à Artemis ; pas de listener/lien AMQP 1.0 wire ni de négociation CBS wire dans les routes HTTP MiniCloud. |
| JMS (Artemis Core) | `tcp://<host>:61616`, `ssl://<host>:61617` (alias `jms`, `core`, `openwire`) | Mêmes méthodes : mot de passe, certificat client/mTLS, jeton MSI/SPN ; mêmes ACL/quotas par identité et par patte | Modèle endpoint + discovery ; autorisation générique `POST /api/v1/messaging/authorize` (avec `protocol=jms`) | Aucune machine à états JMS/OpenWire dans MiniCloud ; accepteur Artemis Core/OpenWire porté par Artemis | `Partiel` | Pas de listener JMS/OpenWire ni de sérialisation JMS côté MiniCloud ; clients natifs vers Artemis uniquement. |
| MQTT 5 | `mqtts://<host>:8883` ; TLS **obligatoire** (`MandatoryTLS`), le port clair 1883 n'est jamais retenu pour cette patte | Mot de passe (comptes/clients gérés via `MQTTCredentialVerifier`), certificat client/mTLS, jeton MSI/SPN ; ACL par topic/file et quotas par identité via `AccessController` | Modèle endpoint + discovery ; `POST /api/v1/mqtt/authorize` impose `protocolVersion=5` et TLS puis authentifie/valide l'ACL ; `POST /api/v1/messaging/authorize` pour la parité | Aucune machine à états MQTT 5 dans MiniCloud ; la passerelle HTTP valide seulement l'autorisation et ne publie/reçoit pas de message ; accepteur MQTT 5/TLS porté par Artemis | `Partiel` | TLS absent ou version ≠ 5 → `400 InvalidRequest` ; identité/ACL refusée → `401`/`403` ; quota → `429 TooManyRequests` ; contrôleur absent → `503` ; clients MQTT natifs vers l'accepteur Artemis, pas de wire MQTT dans les routes HTTP. |
| HTTP management | `http://<host>:8161`, `https://<host>:8443`, chemin par défaut `/console` | `password` (compte/client géré) ou `token` MSI/SPN ; mêmes ACL/quotas via `AccessController` | Modèle endpoint + discovery ; autorisation générique `POST /api/v1/messaging/authorize` (avec `protocol=http-management`) | Aucun serveur/console HTTP management Artemis dans MiniCloud ; la console HTTP d'Artemis reste externe ; ne pas confondre avec le pont Messaging HTTP | `Partiel` | Pas de wire HTTP management/console Artemis ni de plan de contrôle Cloud complet sur cette patte ; seuls le modèle d'endpoint et le contrôle d'accès sont fournis. |
| CBS (AMQP put-token) | Aucun port dédié : validation via l'endpoint token HTTP ; audience CBS par défaut avec schéma `amqp`, `amqps` ou `sb` et hôte `<ns>.servicebus.windows.net/...` | Jeton MSI/SPN/JWT ; `tokenType` doit être `jwt` ; audience liée au namespace ; scope service `servicebus.azure.net` ou audience JWT `eventhubs.azure.net` acceptée par le gateway | `POST /api/v1/messaging/token` ; corps JSON `{namespace,audience,tokenType,token,operation}` ; réponse expurgée sans jeton | Validation JSON uniquement ; aucune trame/lien AMQP CBS (`put-token`), aucun état CBS négocié, aucun listener AMQP 1.0/CBS wire dans MiniCloud ; Artemis reste le moteur wire | `Partiel` | Mauvais `tokenType`/audience/namespace/suffixe → `400 InvalidRequest` ; jeton absent/invalide/expiré/mauvais scope → `401`/`403` ; opération hors matrice → `501 OperationNotSupported` ; aucun jeton brut retourné ou audité ; le suffixe d'hôte CBS par défaut est `servicebus.windows.net` (pas de suffixe `eventhubs.net` par défaut). |

Limites du pont HTTP Messaging/Event Streams et du moteur Artemis :

- **Pas de duplication de moteur ni de préfixe d'API dédié** : les routes
  publiques sont uniquement `/api/v1/messaging/...` et
  `POST /api/v1/messaging/token`, avec le même RBAC, la même audit et la même
  validation CBS/JWT.
- **Adaptateur Artemis** : `AttachMessagingArtemis()` délègue
  `EnsureQueue`/`DeleteQueue`/`EnsureTopic`/`DeleteTopic` au provider
  `messaging/broker` quand il implémente `MessagingArtemisAdminSource`. En
  revanche, l'adaptateur `providers.MessagingArtemisBackend` conserve les
  abonnements et les messages dans des boîtes aux lettres **en mémoire du
  processus** : ils ne sont pas durables, ne traversent pas un redémarrage et ne
  sont pas visibles depuis les clients AMQP/JMS/MQTT natifs d'Artemis. Le
  fallback mémoire `AllowMemoryFallback` exige un opt-in explicite (tests/local)
  et ne doit pas être activé implicitement en production.
- **Variables d'environnement** : aucune variable ne configure automatiquement
  Artemis pour Messaging ; sans provider/admin source et sans injection
  (`SetMessagingBackend*` ou `AttachMessagingArtemisConfig`), les
  requêtes management/runtime échouent en `503 ServiceUnavailable`.

## Surfaces d'administration MiniCloud liées aux briques de compatibilité

| Capacité | API | CLI | Portail | Terraform/OpenTofu | Limites |
|---|---|---|---|---|---|
| Credentials DB courts | `POST .../credentials:issue`, `GET .../credentials`, `GET .../credentials/{leaseUID}`, `POST .../credentials/{leaseUID}/rotate`, `DELETE .../credentials/{leaseUID}`, `POST /api/v1/credentials/cleanup` | `minicloudctl db credentials list\|issue\|revoke` | `ResourceDetailScreen` onglet Credentials DB | `minicloud_database_credential`, data source `minicloud_database_credentials` | PostgreSQL/MariaDB uniquement ; rotation, lecture d'un lease par UID et cleanup exposés côté HTTP ; CLI et Terraform limités à liste/émission/révocation (pas de `rotate`, `GET` unitaire ni cleanup) ; portail partiel (émission, liste, révocation) ; mot de passe visible seulement à l'émission/rotation. |
| Key Vault | `/api/v1/keyvault/{vault}/...`, inventaire `/api/v1/tenants/{tenant}/keyvault/vaults` | `minicloudctl vault` (coffres plateforme/alias) | `VaultScreen` (**Coffres & clés** unifié) et `ResourceDetailScreen` | `minicloud_vault_set`/`minicloud_vault_secret` via dépôt unifié | Dépôt canonique unique chiffré, data plane au chemin passerelle, RBAC par coffre, audit sans valeur ; pas de hostname public Cloud réel. |
| Blob / ressources / jetons SQL-cache | `/api/v1/storage/objects/...`, `/api/v1/resources/...` (`GET/HEAD`), `POST /api/v1/sql/token`, `/api/v1/cache/token`, `/api/v1/gateways...` | Non dédié | Non dédié | Non dédié | Pas de surface CLI/portail/Terraform dédiée ; Blob exige MinIO/backend injecté ; lecture de ressources seule ; les endpoints token valident sans listener/proxy réseau SQL/cache démarré par défaut (runtime pilotable via `/api/v1/gateways...`, état non persistant). |
| Messagerie / Event Streams management HTTP | `/api/v1/messaging/...` (préfixe `namespaces/{ns}` accepté), `/api/v1/messaging/token` | `minicloudctl messaging token\|queues\|topics\|subscriptions\|messages ...` | `MessagingDNSScreen` | `minicloud_messaging_queue`, `minicloud_messaging_topic`, `minicloud_messaging_subscription` | HTTP seulement, adaptateurs injectables (sinon 503), pas de listener AMQP/CBS/MQTT/JMS wire ni de découverte de namespaces ; alias Event Hubs `eventhubs`/`consumergroups` retirés ; même moteur HTTP de messagerie. |
| DNS management | `/api/v1/dns/zones/...` | `minicloudctl dns zones\|records ... --subscription-id ...` | `MessagingDNSScreen` | `minicloud_dns_zone`, `minicloud_dns_record_set` | `StoreDNSBackend` attaché par défaut quand un store existe (sinon 503) ; clé persistée `dnsProperties` (migration de `azureProperties` : voir `docs/operations/migration-vendor-neutral.md`) ; sous-ensemble zones/recordsets, pas de Private DNS complètes. |
| Services partagés (config/Meet) | `/api/v1/tenants/{tenantUid}/shared-services/...` | `minicloudctl platform config\|resync\|meet ...` | `PlatformServicesScreen` | `minicloud_shared_service`, `minicloud_shared_service_resync`, `minicloud_meet_meeting` | Meet exige un jeton utilisateur ; `DELETE` de config réinitialise aux valeurs par défaut ; voir `docs/operations/shared-services.md`. |

## Contrats transverses et refus propres

- **Erreurs** : enveloppe JSON
  `{"error":{"code":"...","message":"...","innererror":{...},"requestId":"..."}}`,
  en-têtes `x-ms-request-id` et `x-ms-version` (et écho de
  `x-ms-client-request-id`). Un `requestId` vide est généré.
- **Versions** : `api-version` en query (ARM/Key Vault/DNS) ou `x-ms-version`
  en en-tête (Storage/Messaging) ; une version absente ou non listée doit
  produire une erreur `400` (`InvalidApiVersion`/`UnsupportedApiVersion`), pas
  un fallback silencieux.
- **LRO** : `202 Accepted` avec `Location`, `Azure-AsyncOperation` et
  `Retry-After` (secondes entières, arrondi supérieur, minimum 1 s).
- **Pagination** : enveloppe `{"value":[...],"nextLink":"..."}` ; `nextLink`
  omis sur la dernière page et conserve `api-version`/filtres.
- **Concurrence** : `ETag` fort entre guillemets ; `If-Match` accepte `*`, une
  liste d'ETags ou un ETag unique ; un ETag faible ne satisfait jamais
  `If-Match`. Échec de précondition = `412 PreconditionFailed` (ou `409`
  documenté par le service).
- **IDs de ressources-like** : chemins canoniques
  `/subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}/{name}`
  avec sous-ressources `/{childType}/{childName}` et chemins de collection
  `.../providers/{namespace}/{type}` ou `.../{parentType}/{parentName}/{childType}`.
  Les noms/segments sont validés et encodés ; les IDs sont stables une fois
  publiés.

## Non supporté / hors périmètre explicite

- Autorités publiques (`login.microsoftonline.com`) et émission de jetons
  par un fournisseur externe : MiniCloud Identity reste l'autorité.
- CLI cloud public sans configuration personnalisée, PowerShell cloud, SDK
  nécessitant des endpoints publics non listés ici.
- Couverture exhaustive de tous les SDK `azure-mgmt-*` et de toutes les
  opérations ARM ; seules les opérations documentées et testées sont exposées,
  le reste renvoie une erreur propre.
- Nouveaux backends (Valkey/Memcached/Artemis/MinIO/SQL restent les backends
  uniques ; pas de second service Blob, pas de second courtier, pas de MySQL).
- Toute fonctionnalité Key Vault non implémentée (Managed HSM, purge/recover
  spécifique, etc.), tout protocole Event Streams non implémenté (Kafka, offsets/
  checkpoints/partitions réels), toute option Messaging non testée, toute
  machine à états wire MQTT 5/AMQP 1.0/JMS/CBS dans MiniCloud, tout listener
  AMQP 1.0/CBS wire ou proxy réseau SQL/cache non monté sont refusés
  explicitement et ajoutés ici avec leur code d'erreur lorsqu'ils sont
  rencontrés.

## Console Message Broker

Le service plateforme **MiniCloud Message Broker** (`broker.<domain>`) expose la
console web ActiveMQ Artemis et des comptes console par utilisateur MiniCloud
(révélation/rotation du mot de passe via le portail, mots de passe chiffrés
dans KeyVault). Cette console de gestion et ces comptes personnels sont hors
des contrats SDK/MSI décrits ci-dessus ; les clients applicatifs continuent
d'utiliser les endpoints natifs Artemis (AMQP 1.0, JMS, MQTT 5, HTTP
management) avec leurs identifiants de ressource/clients existants.
