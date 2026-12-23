# Matrice de compatibilité Azure (SDK, surfaces, limites)

Cette matrice décrit ce qui est **réellement disponible aujourd'hui**, ce qui
n'est que **partiel**, et ce qui reste une **cible**. Une surface marquée
`Cible` ou `Non supporté` ne doit jamais répondre par un succès silencieux :
l'implémentation renvoie une erreur Azure explicite (`404`, `409`, `501` ou code
dédié) et l'absence de l'opération est listée ci-dessous.

## Légende

| Statut | Signification |
|---|---|
| `Supporté` | Comportement vérifié par des tests wire-level dans le dépôt et exposé par le serveur. |
| `Partiel` | Une partie du contrat existe ; les limites sont explicites. |
| `Cible` | Contrat planifié ; non exposé par le serveur à ce stade. |
| `Non supporté` | Hors périmètre ; refus propre obligatoire. |

Dernière mise à jour : 2026-12-23. Le socle transverse
`internal/azurecompat` est testé et consommé par le serveur pour : le data plane
Key Vault (`/api/v1/keyvault/{vault}/...`), le Blob REST monté sur
`/api/v1/azure/blob/` (alias `/api/v1/storage/`, `/api/v1/blob/`) et routé par
hostname, le routeur ARM-like `GET/HEAD`, les endpoints de validation de jeton
SQL/cache (`POST /api/v1/azure/sql/token`, `/api/v1/azure/cache/token`), la
gestion/runtime HTTP Service Bus/Event Hubs
(`/api/v1/azure/servicebus/...`, plus l'alias `/api/v1/azure/eventhubs/...`
avec handler dédié `AzureEventHubsHandler`/`AzureEventHubsTokenHandler` et
enregistrement idempotent `RegisterAzureEventHubsRoutes`, ou motifs montés
directement dans `server.go`) et le management Azure DNS-like
(`/api/v1/azure/dns/...`). Plusieurs de
ces surfaces exigent un **adaptateur injecté** (backend Blob, broker/admin
Service Bus, backend DNS) et répondent `503 ServiceUnavailable` sans lui ; voir
les limites par service et `docs/operations/azure-compat-surfaces.md`.

## Authentification et identité

| Besoin | Surface / SDK cible | Auth MSI/SPN | Statut | Limites |
|---|---|---|---|---|
| Utilisateur (web/CLI) | OIDC/OAuth v2 `/identity/{tenant}/v1` et `/v2.0`, MSAL Python/Node/Go/Java/C# (`authorization_code` + PKCE, refresh, `userinfo`) | Utilisateur ; pas MSI/SPN | `Supporté` | L'application doit déclarer ses redirect URIs et ses scopes. Les autorités Azure publiques ne sont pas prises en charge ; configurer l'autorité MiniCloud. |
| Service principal par secret | `ClientSecretCredential` (`azure-identity`), `ConfidentialClientApplication` (MSAL) avec `client_credentials` | SPN | `Supporté` | Utiliser le `clientId` et le secret du service principal MiniCloud. Le service principal lié porte le RBAC et l'audit. |
| Service principal par certificat | `ClientCertificateCredential` (`azure-identity`), `private_key_jwt` / MSAL certificat | SPN | `Supporté` | Certificat enregistré sur l'application ; assertion courte (≤ 10 min) à `jti` anti-rejeu. Algorithmes disponibles : ES256/RS256/PS256/EdDSA. |
| MSI système ou user-assigned dans un pod | Endpoint local du sidecar (`IDENTITY_ENDPOINT` / `MSI_ENDPOINT`), `ManagedIdentityCredential` (`azure-identity` Python/Node/Go/Java/C#) | MSI | `Supporté` | Le certificat reste dans le sidecar ; aucun secret longue durée dans le conteneur. GET/POST, `Metadata: true` ou `X-IDENTITY-HEADER`, `api-version`, `resource` ou `scope`, sélecteurs `client_id`/`object_id`/`msi_res_id`. Plusieurs identités exigent un sélecteur. MSAL Python ne gère pas les MSI (utiliser `azure-identity`). |
| `DefaultAzureCredential` | `azure-identity` | MSI ou SPN | `Partiel` | Fonctionne uniquement si la chaîne atteint une source supportée (`ManagedIdentityCredential` via le sidecar, ou secret/certificat SPN configuré). Les autres sources (Azure CLI, Azure Arc, etc.) ne sont pas supportées. |
| Échange de jeton fédéré / `WorkloadIdentityCredential` | Kubernetes/OIDC subject token → jeton MiniCloud | Fédéré (cible) | `Cible` | Non implémenté aujourd'hui ; utiliser une MSI sidecar ou un SPN secret/certificat. |
| Middleware d'auth Azure universel | Bearer JWT MSI/SPN/user sur surfaces ARM-like et data planes | MSI + SPN | `Partiel` | Le socle de mapping des scopes et d'en-têtes/erreurs Azure existe et est utilisé par Key Vault, Blob, ARM, Service Bus et DNS. Toutes les surfaces n'ont pas la même politique de scope (les routes de management Service Bus/DNS acceptent le scope service ou management + RBAC ; SQL/cache token valident le bearer). |
| Jeton expiré / mauvais tenant / mauvais scope / principal supprimé | Tous endpoints | MSI/SPN | `Partiel` | Key Vault renvoie `401`/`403` en erreur Azure sans fuite de jeton ; Blob/ARM/Service Bus/DNS et gateways SQL/cache sont testés au niveau serveur. La disponibilité réelle dépend des backends injectés (sinon `503`). |

### Scopes Azure mappés par `internal/azurecompat`

Les scopes sont normalisés en `https://<hôte-minuscule>/.default` (les formes
sans `/.default`, avec slash final, casse ou hôte en majuscules sont acceptées).
Un scope inconnu est refusé (`ErrUnsupportedScope`) ; un scope mal formé ou en
HTTP est refusé (`ErrInvalidScope`). Le mapping indique le service MiniCloud et
les permissions RBAC qui peuvent être contrôlées avec ce jeton ; il **ne
remplace pas** le RBAC (les rôles/assignations restent la décision finale).

| Scope Azure | Service MiniCloud | Permissions MiniCloud associées | Statut |
|---|---|---|---|
| `https://vault.azure.net/.default` | `vault` | `vault/read`, `vault/write`, `vault/reveal`, `transit/read`, `transit/write`, `transit/encrypt`, `transit/decrypt` | Mapping `Supporté` ; consommé par le data plane Key Vault (`/api/v1/keyvault/...`) |
| `https://storage.azure.com/.default` | `s3` | `resources/read`, `resources/write`, `resources/delete` | Mapping `Supporté` ; consommé par le handler Blob monté (`/api/v1/azure/blob/...`), avec backend MinIO ou injecté |
| `https://ossrdbms-aad.database.windows.net/.default` | `sql` | `resources/read`, `resources/write`, `resources/action` | Mapping `Supporté` ; endpoint de validation de jeton `POST /api/v1/azure/sql/token` monté (pas de listener proxy SQL par défaut) |
| `https://servicebus.azure.net/.default` | `messaging` | `resources/read`, `resources/write`, `resources/action` | Mapping `Supporté` ; consommé par `POST /api/v1/azure/servicebus/token` et le management/runtime HTTP Service Bus (scope `servicebus.azure.net` ou `management.azure.com`). Le gateway JWT/CBS accepte aussi l'audience `https://eventhubs.azure.net` pour la validation de jeton ; `ResolveScope` ne mappe pas ce scope pour les routes de management HTTP. |
| `https://management.azure.com/.default` | `management` | Actions control plane (`resources/*`, `locks/manage`, `rbac/manage`, `audit/read`, `projects/manage`, `serviceprincipals/manage`, `quotas/read`, `settings/read`, `settings/manage`, `providers/manage`, `backups/manage`) | Mapping `Supporté` ; consommé par ARM-like `GET/HEAD` monté et par le management Azure DNS |

Le scope natif `api://minicloud/...` reste géré par la surface OIDC MiniCloud
existante et n'est pas transformé en scope Azure par ce package.

## Matrice services × surfaces

| Service / composant | Surface Azure-compatible | SDK / outils cibles | Auth MSI/SPN | Statut | Limites et refus attendus |
|---|---|---|---|---|---|
| Control plane / ressources | ARM-like `GET/HEAD /subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}/{name}` et collections, alias `/api/v1/azure/arm/...`, `/api/v1/arm/...`, `/azure/arm/...`, hostnames de management | `azure-mgmt-*` (lecture), `az` CLI via cloud custom, SDK HTTP | Bearer MSI/SPN, scope `management.azure.com` | `Partiel` | Le socle `internal/azurecompat` fournit IDs ARM, erreurs, LRO, pagination ; `AzureARMHandler` est **monté** en `GET/HEAD` et résout les ressources MiniCloud via le store/RBAC. Pas de `PUT/DELETE` ARM, pas de déploiements ARM templates, pas de Azure Policy/RBAC Azure natif, pas de couverture complète `azure-mgmt-*`. |
| Identity / OIDC | Découverte OIDC, JWKS, `/authorize`, `/token`, `/userinfo`, `/revoke`, `/introspect` ; `/v1` et `/v2.0` | MSAL Python/Node/Go/Java/C#, `azure-identity` | Utilisateur, SPN secret/cert, MSI (émission de jetons) | `Supporté` | Voir `docs/compatibility/msal-azure-identity.md`. Autorité Azure publique hors périmètre ; `azure-identity` doit pointer vers l'autorité MiniCloud. |
| MSI | Sidecar local IMDS/App Service | `azure-identity` `ManagedIdentityCredential` | MSI système/user-assigned | `Supporté` | Détails et limites dans `docs/compatibility/msal-azure-identity.md`. Identité multiple : sélecteur obligatoire ; identité absente refusée proprement. |
| Key Vault (secrets, keys, certificates) | REST Azure Key Vault data plane exposé sous `/api/v1/keyvault/{vault}/secrets`, `.../keys`, `.../certificates` (+ versions, opérations de clés), `api-version`, bundles/items, pages `nextLink`, erreurs `SecretNotFound`/`Forbidden` ; routage hostname `*.vault.*` | `azure-keyvault-secrets`, `azure-keyvault-keys`, `azure-keyvault-certificates` avec base URL pointant vers le préfixe/domaine MiniCloud | MSI/SPN/utilisateur, scope `vault.azure.net` → service `vault` + RBAC `vault/*` | `Partiel` | Routes authentifiées, RBAC et auditées sans valeur ; persistance chiffrée par couple `(tenant, vault)` sous `state_dir` (`0600`, clé `keyvault.key`) et isolation inter-tenant testée. Limites : pas de hostname public Azure réel, pas de Managed HSM ni de clés matérielles, pas de surface CLI/portail/Terraform dédiée au data plane Azure (les commandes/ressources `vault` ciblent les vault sets MiniCloud), opérations/algorithmes non supportés = erreur Azure explicite. |
| Stockage objet / Azure Blob | Blob REST monté sur `/api/v1/azure/blob/` (alias `/api/v1/storage/`, `/api/v1/blob/`), hostnames `*.blob.*`/`*.blob.core.windows.net`, adossé au même backend MinIO que S3 (containers, blobs, metadata, ETag/`If-Match`, `nextLink`) | `azure-storage-blob`, MinIO/S3 SDK, CLI | MSI/SPN, scope `storage.azure.com` → service `s3` ; clé de compte/SAS cible | `Partiel` | Un seul backend MinIO/S3, aucun second backend Blob. Le backend est construit depuis `MINICLOUD_MINIO_ENDPOINT`/clés ou injecté par `SetAzureBlobBackend` (tests/intégration) ; sans backend, erreur propre. Pas d'ADLS Gen2, pas de SAS/versioning complet, pas de tiers Azure. |
| Service Bus / Event Hubs | Pont HTTP management/runtime (`/api/v1/azure/servicebus/...`, y compris namespaces, files, topics/eventhubs, subscriptions/consumergroups, messages/settle) + `POST /api/v1/azure/servicebus/token` (CBS put-token/JWT) ; alias Event Hubs `/api/v1/azure/eventhubs/...` et `POST /api/v1/azure/eventhubs/token` fournis par `AzureEventHubsHandler`/`AzureEventHubsTokenHandler` et enregistrables via `RegisterAzureEventHubsRoutes()` (idempotent, compatible avec des motifs déjà montés directement dans `server.go`). L'alias réécrit uniquement le préfixe vers Service Bus et réutilise le même moteur, sans duplication. | `azure-servicebus`, `azure-eventhub` via adaptateurs HTTP, clients AMQP 1.0/JMS/MQTT 5 vers Artemis | MSI/SPN, scope `servicebus.azure.net`/`management.azure.com` → service `messaging` ; le gateway token accepte aussi `eventhubs.azure.net` ; CBS/JWT et users/clients natifs | `Partiel` | **HTTP bridge only** : pas de listener AMQP 1.0/CBS/MQTT/JMS wire exposé par ces routes, pas de discovery de namespaces, pas de Kafka Event Hubs, pas d'offsets/checkpoints/partitions Event Hubs réels (les champs de management sont des métadonnées). Sans adaptateur, `503 ServiceUnavailable` : `SetAzureServiceBusBackend`/`SetAzureServiceBusBroker`/`SetAzureServiceBusAdministrator` ou `AttachAzureServiceBusArtemis()` (tenté par `server.New` si `deps.Resources` existe ; il n'aboutit que si un provider `messaging/broker` expose `ServiceBusArtemisAdminSource`, sinon aucune attache et `503`). L'adaptateur Artemis délègue la création/suppression des files/topics à l'admin Artemis, mais les subscriptions et boîtes aux lettres de messages restent un fallback **process-local** (perdu au redémarrage, non visible par les clients Artemis natifs) ; `AllowMemoryFallback` est explicite et réservé au développement. Opérations hors matrice (sessions, scheduling, transactions, rules/filters, batch, renew-lock) refusées `501 OperationNotSupported` ; backend unique ActiveMQ Artemis, pas de second courtier. |
| SQL PostgreSQL/MariaDB | Protocoles wire standards + TLS ; API MiniCloud de credentials courts + endpoint de validation de jeton `POST /api/v1/azure/sql/token` | `psql`, `mariadb`, `psycopg`, PyMySQL, SQLAlchemy, drivers Go/JDBC | MSI/SPN (scope `ossrdbms-aad.database.windows.net`), mot de passe court via `credentials:issue` | `Partiel` | Les ressources SQL, l'émission/révocation de credentials courts (appliqués au moteur PostgreSQL/MariaDB via connexion admin) et le nettoyage contrôleur existent (`docs/operations/database-credentials.md`). `POST /api/v1/azure/sql/token` est monté et valide les jetons MSI/SPN, mais aucun listener/proxy réseau SQL n'est monté dans `server.go` (le `gatewayruntime` et `AzureGatewayHandler` existent et sont testés, routes `/api/v1/azure/gateways...` à monter explicitement) ; aucun jeton AAD natif du moteur. MySQL n'est pas déployé (alias legacy MariaDB). |
| Cache Valkey/Memcached | Endpoints TLS internes, auth ACL/password ou jeton via `POST /api/v1/azure/cache/token` | Clients Valkey/RESP et Memcached, `azure-identity` pour le jeton | MSI/SPN (scope Azure) + ACL/password | `Partiel` | Les ressources cache existent ; l'endpoint de validation de jeton MSI/SPN est monté, mais pas de listener/proxy réseau cache monté par défaut (`gatewayruntime` prêt à câbler). Le durcissement TLS/auth complet reste cible. Memcached sans SASL : accès privé documenté uniquement. |
| DNS | Management Azure DNS-like monté sous `/api/v1/azure/dns/` (alias `/api/v1/dns/azure/`), zones/recordsets, `api-version`, ETag/`If-Match`, pagination + RFC2136/TSIG/DDNS/ACME existants | `azure-mgmt-dns` (sous-ensemble), clients DNS/HTTP | MSI/SPN, scope `management.azure.com` | `Partiel` | Handler monté mais **backend injectable uniquement** (`SetAzureDNSBackend`) : `StoreAzureDNSBackend` existe pour mapper les ressources `network/dns-zone` mais n'est pas attaché par défaut dans `server.go`, sinon `503`. Sous-ensemble zones/recordsets (`A`, `AAAA`, `CAA`, `CNAME`, `MX`, `NS`, `PTR`, `SOA`, `SRV`, `TXT`), pas de Private DNS Zones complètes ni couverture exhaustive `azure-mgmt-dns`. |
| Web / Container Apps / VPN | Endpoints HTTP(S)/WebDAV/WireGuard existants ; VPN self-service API MiniCloud ; management/ARM-like cible | Clients HTTP/HTTPS, WebDAV, WireGuard, `azure-*` management si applicable | OIDC utilisateur ; `shared/vpn/connect` pour VPN ; MSI/SPN pour l'API management (cible) | `Partiel` | Les services existent et le VPN est administrable via API/CLI/portail/Terraform MiniCloud (`docs/operations/shared-services.md`), et l'ARM-like en lecture permet de lire les ressources ; les surfaces de management Azure-like en écriture ne sont pas branchées. Pas de plan de contrôle Azure App Service/Container Apps complet. |
| Notify / Audit / Monitor | API HTTP notify/audit existantes, export/metrics OpenTelemetry/Prometheus ; management ARM-like cible | Clients HTTP, OpenTelemetry, Prometheus, SDK Azure Monitor si compatible | MSI/SPN pour l'API (cible) | `Partiel` | Seules les API MiniCloud et l'observabilité exposée existent ; pas d'API Azure Monitor/Log Analytics complète. |
| Socle transverse `internal/azurecompat` | Erreurs JSON (`code`, `message`, `innererror`, `requestId`), `x-ms-request-id`, `x-ms-version`, `api-version`, LRO `202` (`Location`, `Azure-AsyncOperation`, `Retry-After`), page `value`/`nextLink`, ETag/`If-Match`, scopes, IDs ARM, Blob handler, gateways SQL/cache, Service Bus/DNS | Utilisé par les handlers Go internes et adaptateurs | N/A (helpers) | `Partiel` | Le package et les handlers sont testés ; Key Vault, Blob, ARM `GET/HEAD`, Service Bus HTTP (alias Event Hubs prêt via `RegisterAzureEventHubsRoutes`), DNS management et endpoints token SQL/cache sont branchés dans `server.go`. Les backends Blob/Service Bus/DNS restent injectables/configurés par adaptateur (sinon `503`) et les gateways réseau SQL/cache ne sont pas montés par défaut. |

## Messagerie multi-protocoles — matrice réelle (Artemis reste le moteur)

Le modèle d'endpoint (`internal/messagingendpoint`) et le contrôle d'accès
partagé (`AccessController`) décrivent les quatre pattes d'un même
`messaging/broker` (un seul namespace, mêmes files/topics/abonnements). Les
routes de découverte et d'autorisation sont montées par
`RegisterAzureMQTTRoutes()` (appelé dans `server.go`) :
`GET /api/v1/azure/messaging/endpoints?namespace=...`,
`POST /api/v1/azure/messaging/authorize` et
`POST /api/v1/azure/messaging/mqtt/authorize`. **MiniCloud n'implémente aucune
machine à états wire MQTT 5, AMQP 1.0, JMS/OpenWire ou CBS AMQP et ne remplace
pas ActiveMQ Artemis**, seul courtier et moteur wire. Les endpoints retournés
sont des projections du modèle et des outputs de la ressource (host, ports,
TLS, URL, auth), pas des listeners créés par MiniCloud.

| Patte | Endpoint / ports par défaut (TLS) | Auth et contrôle d'accès | Surface MiniCloud réellement exposée | Wire / moteur | Statut | Limites et refus explicites |
|---|---|---|---|---|---|---|
| AMQP 1.0 | `amqp://<host>:5672`, `amqps://<host>:5671` | Compte/client géré (`password`), certificat client/mTLS (`client-certificate`), jeton MSI/SPN (`token`) ; même RBAC, ACL et quotas par identité via `AccessController` | Modèle endpoint + discovery ; autorisation générique `POST /api/v1/azure/messaging/authorize` (avec `protocol=amqp`) ; pont HTTP Service Bus/Event Hubs séparé | Aucune machine à états AMQP 1.0 ni trame CBS dans MiniCloud ; accepteur AMQP natif porté par Artemis | `Partiel` | Les clients AMQP natifs doivent se connecter directement à Artemis ; pas de listener/lien AMQP 1.0 wire ni de négociation CBS wire dans les routes HTTP MiniCloud. |
| JMS (Artemis Core) | `tcp://<host>:61616`, `ssl://<host>:61617` (alias `jms`, `core`, `openwire`) | Mêmes méthodes : mot de passe, certificat client/mTLS, jeton MSI/SPN ; mêmes ACL/quotas par identité et par patte | Modèle endpoint + discovery ; autorisation générique `POST /api/v1/azure/messaging/authorize` (avec `protocol=jms`) | Aucune machine à états JMS/OpenWire dans MiniCloud ; accepteur Artemis Core/OpenWire porté par Artemis | `Partiel` | Pas de listener JMS/OpenWire ni de sérialisation JMS côté MiniCloud ; clients natifs vers Artemis uniquement. |
| MQTT 5 | `mqtts://<host>:8883` ; TLS **obligatoire** (`MandatoryTLS`), le port clair 1883 n'est jamais retenu pour cette patte | Mot de passe (comptes/clients gérés via `AzureMQTTCredentialVerifier`), certificat client/mTLS, jeton MSI/SPN ; ACL par topic/file et quotas par identité via `AccessController` | Modèle endpoint + discovery ; `POST /api/v1/azure/messaging/mqtt/authorize` impose `protocolVersion=5` et TLS puis authentifie/valide l'ACL ; `POST /api/v1/azure/messaging/authorize` pour la parité | Aucune machine à états MQTT 5 dans MiniCloud ; la passerelle HTTP valide seulement l'autorisation et ne publie/reçoit pas de message ; accepteur MQTT 5/TLS porté par Artemis | `Partiel` | TLS absent ou version ≠ 5 → `400 InvalidRequest` ; identité/ACL refusée → `401`/`403` ; quota → `429 TooManyRequests` ; contrôleur absent → `503` ; clients MQTT natifs vers l'accepteur Artemis, pas de wire MQTT dans les routes HTTP. |
| HTTP management | `http://<host>:8161`, `https://<host>:8443`, chemin par défaut `/console` | `password` (compte/client géré) ou `token` MSI/SPN ; mêmes ACL/quotas via `AccessController` | Modèle endpoint + discovery ; autorisation générique `POST /api/v1/azure/messaging/authorize` (avec `protocol=http-management`) | Aucun serveur/console HTTP management Artemis dans MiniCloud ; la console HTTP d'Artemis reste externe ; ne pas confondre avec le pont Service Bus HTTP | `Partiel` | Pas de wire HTTP management/console Artemis ni de plan de contrôle Azure complet sur cette patte ; seuls le modèle d'endpoint et le contrôle d'accès sont fournis. |
| CBS (AMQP put-token) | Aucun port dédié : validation via l'endpoint token HTTP ; audience CBS par défaut avec schéma `amqp`, `amqps` ou `sb` et hôte `<ns>.servicebus.windows.net/...` | Jeton MSI/SPN/JWT ; `tokenType` doit être `jwt` ; audience liée au namespace ; scope service `servicebus.azure.net` ou audience JWT `eventhubs.azure.net` acceptée par le gateway | `POST /api/v1/azure/servicebus/token` (+ alias `POST /api/v1/azure/eventhubs/token` via `RegisterAzureEventHubsRoutes`) ; corps JSON `{namespace,audience,tokenType,token,operation}` ; réponse expurgée sans jeton | Validation JSON uniquement ; aucune trame/lien AMQP CBS (`put-token`), aucun état CBS négocié, aucun listener AMQP 1.0/CBS wire dans MiniCloud ; Artemis reste le moteur wire | `Partiel` | Mauvais `tokenType`/audience/namespace/suffixe → `400 InvalidRequest` ; jeton absent/invalide/expiré/mauvais scope → `401`/`403` ; opération hors matrice → `501 OperationNotSupported` ; aucun jeton brut retourné ou audité ; le suffixe d'hôte CBS par défaut est `servicebus.windows.net` (pas de suffixe `eventhubs.net` par défaut). |

Limites du pont HTTP Service Bus/Event Hubs et du moteur Artemis :

- **Pas de duplication de moteur** : `AzureEventHubsHandler` réécrit le préfixe
  `/api/v1/azure/eventhubs` vers `/api/v1/azure/servicebus` et appelle le même
  handler Service Bus ; `AzureEventHubsTokenHandler` fait de même pour le jeton.
  Les alias `eventhubs`/`consumergroups`, le RBAC, l'audit et la validation
  CBS/JWT sont donc strictement identiques. L'alias est disponible via
  `RegisterAzureEventHubsRoutes()` (idempotent : il ne réenregistre pas les
  motifs si `server.go` les monte déjà directement).
- **Adaptateur Artemis** : `AttachAzureServiceBusArtemis()` délègue
  `EnsureQueue`/`DeleteQueue`/`EnsureTopic`/`DeleteTopic` au provider
  `messaging/broker` quand il implémente `ServiceBusArtemisAdminSource`. En
  revanche, l'adaptateur `providers.ServiceBusArtemisBackend` conserve les
  abonnements et les messages dans des boîtes aux lettres **en mémoire du
  processus** : ils ne sont pas durables, ne traversent pas un redémarrage et ne
  sont pas visibles depuis les clients AMQP/JMS/MQTT natifs d'Artemis. Le
  fallback mémoire `AllowMemoryFallback` exige un opt-in explicite (tests/local)
  et ne doit pas être activé implicitement en production.
- **Variables d'environnement** : aucune variable ne configure automatiquement
  Artemis pour Service Bus ; sans provider/admin source et sans injection
  (`SetAzureServiceBusBackend*` ou `AttachAzureServiceBusArtemisConfig`), les
  requêtes management/runtime échouent en `503 ServiceUnavailable`.

## Surfaces d'administration MiniCloud liées aux briques Azure

| Capacité | API | CLI | Portail | Terraform/OpenTofu | Limites |
|---|---|---|---|---|---|
| Credentials DB courts | `POST .../credentials:issue`, `GET .../credentials`, `DELETE .../credentials/{leaseUID}` | `minicloud db credentials list\|issue\|revoke` | `ResourceDetailScreen` onglet Credentials DB | `minicloud_database_credential`, data source `minicloud_database_credentials` | PostgreSQL/MariaDB uniquement ; pas de route rotate ; mot de passe visible seulement à l'émission. |
| Key Vault Azure | `/api/v1/keyvault/{vault}/...` | Non dédié | Non dédié | Non dédié | Data plane au chemin passerelle/hostname, persistance chiffrée locale ; pas de surface dédiée. |
| Blob / ARM / jetons SQL-cache | `/api/v1/azure/blob/...`, `/api/v1/azure/arm/...` (`GET/HEAD`), `POST /api/v1/azure/sql/token`, `/api/v1/azure/cache/token` | Non dédié | Non dédié | Non dédié | Pas de surface CLI/portail/Terraform dédiée ; Blob exige MinIO/backend injecté ; ARM lecture seule ; token endpoints sans proxy réseau monté. |
| Service Bus / Event Hubs management HTTP | `/api/v1/azure/servicebus/...`, `/api/v1/azure/servicebus/token` ; alias `/api/v1/azure/eventhubs/...`, `/api/v1/azure/eventhubs/token` via `RegisterAzureEventHubsRoutes()` ou motifs direct dans `server.go` | `minicloud azure servicebus token\|queues\|topics\|subscriptions\|messages ...` | `AzureManagementScreen` | `minicloud_azure_servicebus_queue`, `minicloud_azure_servicebus_topic`, `minicloud_azure_servicebus_subscription` | HTTP seulement, adaptateurs injectables (sinon 503), pas de listener AMQP/CBS/MQTT/JMS wire ni de découverte de namespaces ; alias Event Hubs = même moteur HTTP Service Bus. |
| DNS management Azure | `/api/v1/azure/dns/...` | `minicloud azure dns zones\|records ... --subscription-id ...` | `AzureManagementScreen` | `minicloud_azure_dns_zone`, `minicloud_azure_dns_record_set` | Backend DNS injectable uniquement (sinon 503), sous-ensemble zones/recordsets, pas de Private DNS complètes. |
| Services partagés (config/Meet) | `/api/v1/tenants/{tenant}/shared-services/...` | `minicloud platform config\|resync\|meet ...` | `PlatformServicesScreen` | `minicloud_shared_service`, `minicloud_shared_service_resync`, `minicloud_meet_meeting` | Meet exige un jeton utilisateur ; pas de DELETE de config ; voir `docs/operations/shared-services.md`. |

## Contrats transverses et refus propres

- **Erreurs** : enveloppe JSON
  `{"error":{"code":"...","message":"...","innererror":{...},"requestId":"..."}}`,
  en-têtes `x-ms-request-id` et `x-ms-version` (et écho de
  `x-ms-client-request-id`). Un `requestId` vide est généré.
- **Versions** : `api-version` en query (ARM/Key Vault/DNS) ou `x-ms-version`
  en en-tête (Storage/Service Bus) ; une version absente ou non listée doit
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
- **IDs ARM-like** : chemins canoniques
  `/subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}/{name}`
  avec sous-ressources `/{childType}/{childName}` et chemins de collection
  `.../providers/{namespace}/{type}` ou `.../{parentType}/{parentName}/{childType}`.
  Les noms/segments sont validés et encodés ; les IDs sont stables une fois
  publiés.

## Non supporté / hors périmètre explicite

- Autorités Azure publiques (`login.microsoftonline.com`) et émission de jetons
  Azure : MiniCloud Identity reste l'autorité.
- Azure CLI sans configuration de cloud personnalisé, Azure PowerShell, Azure
  SDK nécessitant des endpoints cloud publics non listés ici.
- Couverture exhaustive de tous les SDK `azure-mgmt-*` et de toutes les
  opérations ARM ; seules les opérations documentées et testées sont exposées,
  le reste renvoie une erreur Azure propre.
- Nouveaux backends (Valkey/Memcached/Artemis/MinIO/SQL restent les backends
  uniques ; pas de second service Blob, pas de second courtier, pas de MySQL).
- Toute fonctionnalité Key Vault non implémentée (Managed HSM, purge/recover
  spécifique, etc.), tout protocole Event Hubs non implémenté (Kafka, offsets/
  checkpoints/partitions réels), toute option Service Bus non testée, toute
  machine à états wire MQTT 5/AMQP 1.0/JMS/CBS dans MiniCloud, tout listener
  AMQP 1.0/CBS wire ou proxy réseau SQL/cache non monté sont refusés
  explicitement et ajoutés ici avec leur code d'erreur lorsqu'ils sont
  rencontrés.
