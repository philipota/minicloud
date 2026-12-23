# Matrice de compatibilité Azure (SDK, surfaces, limites)

Cette matrice décrit ce qui est **réellement disponible aujourd'hui**, ce qui
n'est que **partiel**, et ce qui reste une **cible**. Une surface marquée
`Cible` ou `Non supporté` ne doit jamais répondre par un succès silencieux :
l'implémentation devra renvoyer une erreur Azure explicite (`404`, `409`, `501`
ou code dédié) et l'absence de l'opération est listée ci-dessous.

## Légende

| Statut | Signification |
|---|---|
| `Supporté` | Comportement vérifié par des tests wire-level dans le dépôt et exposé par le serveur. |
| `Partiel` | Une partie du contrat existe ; les limites sont explicites. |
| `Cible` | Contrat planifié ; non exposé par le serveur à ce stade. |
| `Non supporté` | Hors périmètre ; refus propre obligatoire. |

Dernière mise à jour : 2026-12-23. Le socle transverse
`internal/azurecompat` est testé et consommé par le serveur pour le data plane
Key Vault (`/api/v1/keyvault/{vault}/...`) : erreurs JSON Azure, LRO `202`,
`nextLink`, ETag/`If-Match`, mapping des scopes Azure et IDs ARM-like. Les
handlers **prêts mais non montés** dans `internal/server/server.go` sont
signalés explicitement ci-dessous (`AzureBlobHandler`, `AzureARMHandler`,
`AzureSQLTokenHandler`, `AzureCacheTokenHandler`) : ils existent et sont testés
wire-level, mais aucune route HTTP par défaut ne les expose encore.

## Authentification et identité

| Besoin | Surface / SDK cible | Auth MSI/SPN | Statut | Limites |
|---|---|---|---|---|
| Utilisateur (web/CLI) | OIDC/OAuth v2 `/identity/{tenant}/v1` et `/v2.0`, MSAL Python/Node/Go/Java/C# (`authorization_code` + PKCE, refresh, `userinfo`) | Utilisateur ; pas MSI/SPN | `Supporté` | L'application doit déclarer ses redirect URIs et ses scopes. Les autorités Azure publiques ne sont pas prises en charge ; configurer l'autorité MiniCloud. |
| Service principal par secret | `ClientSecretCredential` (`azure-identity`), `ConfidentialClientApplication` (MSAL) avec `client_credentials` | SPN | `Supporté` | Utiliser le `clientId` et le secret du service principal MiniCloud. Le service principal lié porte le RBAC et l'audit. |
| Service principal par certificat | `ClientCertificateCredential` (`azure-identity`), `private_key_jwt` / MSAL certificat | SPN | `Supporté` | Certificat enregistré sur l'application ; assertion courte (≤ 10 min) à `jti` anti-rejeu. Algorithmes disponibles : ES256/RS256/PS256/EdDSA. |
| MSI système ou user-assigned dans un pod | Endpoint local du sidecar (`IDENTITY_ENDPOINT` / `MSI_ENDPOINT`), `ManagedIdentityCredential` (`azure-identity` Python/Node/Go/Java/C#) | MSI | `Supporté` | Le certificat reste dans le sidecar ; aucun secret longue durée dans le conteneur. GET/POST, `Metadata: true` ou `X-IDENTITY-HEADER`, `api-version`, `resource` ou `scope`, sélecteurs `client_id`/`object_id`/`msi_res_id`. Plusieurs identités exigent un sélecteur. MSAL Python ne gère pas les MSI (utiliser `azure-identity`). |
| `DefaultAzureCredential` | `azure-identity` | MSI ou SPN | `Partiel` | Fonctionne uniquement si la chaîne atteint une source supportée (`ManagedIdentityCredential` via le sidecar, ou secret/certificat SPN configuré). Les autres sources (Azure CLI, Azure Arc, etc.) ne sont pas supportées. |
| Échange de jeton fédéré / `WorkloadIdentityCredential` | Kubernetes/OIDC subject token → jeton MiniCloud | Fédéré (cible) | `Cible` | Non implémenté aujourd'hui ; utiliser une MSI sidecar ou un SPN secret/certificat. |
| Middleware d'auth Azure universel | Bearer JWT MSI/SPN/user sur surfaces ARM-like et data planes | MSI + SPN | `Partiel` | Le socle de mapping des scopes et d'en-têtes/erreurs Azure existe et est utilisé par le data plane Key Vault. Les handlers Blob, token SQL/cache et ARM valident le bearer et le scope quand ils sont montés, mais il n'existe pas de montage unique universel sur toutes les routes. |
| Jeton expiré / mauvais tenant / mauvais scope / principal supprimé | Tous endpoints | MSI/SPN | `Partiel` | Key Vault renvoie `401`/`403` en erreur Azure sans fuite de jeton ; les gateways SQL/cache/ARM/Blob sont testées au niveau handler. Le branchement effectif dépend des routes montées. |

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
| `https://storage.azure.com/.default` | `s3` | `resources/read`, `resources/write`, `resources/delete` | Mapping `Supporté` ; handler Azure Blob prêt et testé, non monté dans les routes serveur |
| `https://ossrdbms-aad.database.windows.net/.default` | `sql` | `resources/read`, `resources/write`, `resources/action` | Mapping `Supporté` ; gateway SQL prête et testée, non montée dans les routes serveur |
| `https://servicebus.azure.net/.default` | `messaging` | `resources/read`, `resources/write`, `resources/action` | Mapping `Supporté` ; passerelle Service Bus/Event Hubs `Cible` |
| `https://management.azure.com/.default` | `management` | Actions control plane (`resources/*`, `locks/manage`, `rbac/manage`, `audit/read`, `projects/manage`, `serviceprincipals/manage`, `quotas/read`, `settings/read`, `settings/manage`, `providers/manage`, `backups/manage`) | Mapping `Supporté` ; routeur ARM-like prêt et testé, non monté dans les routes serveur |

Le scope natif `api://minicloud/...` reste géré par la surface OIDC MiniCloud
existante et n'est pas transformé en scope Azure par ce package.

## Matrice services × surfaces

| Service / composant | Surface Azure-compatible | SDK / outils cibles | Auth MSI/SPN | Statut | Limites et refus attendus |
|---|---|---|---|---|---|
| Control plane / ressources | ARM-like `/subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}/{name}` + listes, `api-version`, erreurs JSON, `x-ms-request-id`, pagination `nextLink`, LRO, ETag/`If-Match` | `azure-mgmt-*`, `az` CLI via cloud custom, SDK HTTP | Bearer MSI/SPN, scope `management.azure.com` | `Partiel` | Le socle `internal/azurecompat` fournit IDs ARM, erreurs, LRO, pagination ; `Server.AzureARMHandler()` expose un routeur ARM-like GET/HEAD testé mais **non monté** dans `server.go` (pas d'URL HTTP publique par défaut). Pas de couverture complète `azure-mgmt-*`, pas de PUT/DELETE ARM, pas de déploiements ARM templates, pas de Azure Policy/RBAC Azure natif. |
| Identity / OIDC | Découverte OIDC, JWKS, `/authorize`, `/token`, `/userinfo`, `/revoke`, `/introspect` ; `/v1` et `/v2.0` | MSAL Python/Node/Go/Java/C#, `azure-identity` | Utilisateur, SPN secret/cert, MSI (émission de jetons) | `Supporté` | Voir `docs/compatibility/msal-azure-identity.md`. Autorité Azure publique hors périmètre ; `azure-identity` doit pointer vers l'autorité MiniCloud. |
| MSI | Sidecar local IMDS/App Service | `azure-identity` `ManagedIdentityCredential` | MSI système/user-assigned | `Supporté` | Détails et limites dans `docs/compatibility/msal-azure-identity.md`. Identité multiple : sélecteur obligatoire ; identité absente refusée proprement. |
| Key Vault (secrets, keys, certificates) | REST Azure Key Vault data plane exposé sous `/api/v1/keyvault/{vault}/secrets`, `.../keys`, `.../certificates` (+ versions, opérations de clés), `api-version`, bundles/items, pages `nextLink`, erreurs `SecretNotFound`/`Forbidden` | `azure-keyvault-secrets`, `azure-keyvault-keys`, `azure-keyvault-certificates` avec base URL pointant vers le préfixe MiniCloud | MSI/SPN/utilisateur, scope `vault.azure.net` → service `vault` + RBAC `vault/*` | `Partiel` | Routes authentifiées, RBAC et auditées sans valeur ; persistance chiffrée par couple `(tenant, vault)` sous `state_dir` (`0600`, clé `keyvault.key`) et isolation inter-tenant testée. Limites : pas de hostname public `*.vault.azure.net`, pas de Managed HSM ni de clés matérielles, pas de surface CLI/portail/Terraform dédiée au data plane Azure (les commandes/ressources `vault` ciblent les vault sets MiniCloud), opérations/algorithmes non supportés = erreur Azure explicite. |
| Stockage objet / Azure Blob | Handler Azure Blob REST prêt (`azurecompat.BlobHandler`) sur le **même** backend MinIO que S3 (containers, blobs, metadata, ETag/`If-Match`, `nextLink`) | `azure-storage-blob`, MinIO/S3 SDK, CLI | MSI/SPN, scope `storage.azure.com` → service `s3` ; clé de compte/SAS optionnelle cible | `Partiel` | Un seul backend MinIO/S3, aucun second backend Blob. `Server.AzureBlobHandler()` et `MinIOObjectBackend` sont prêts et testés wire-level, mais **non montés** dans `server.go` (aucune route HTTP publique par défaut). Pas d'ADLS Gen2, pas de SAS/versioning complet, pas de tiers Azure. |
| Service Bus / Event Hubs | Passerelle/adaptateur AMQP 1.0 + CBS/JWT (files, topics, subscriptions, send/receive), management/ARM-like | `azure-servicebus`, `azure-eventhub`, clients AMQP 1.0/JMS/MQTT 5 | MSI/SPN, scope `servicebus.azure.net` → service `messaging` ; CBS/JWT et users/clients natifs | `Cible` | Backend unique ActiveMQ Artemis ; pas de second courtier. La passerelle CBS et le management Azure ne sont pas exposés. Pas de Kafka Event Hubs, pas de garantie de toutes les options premium/sessions/transactions : les opérations non supportées doivent être refusées explicitement. |
| SQL PostgreSQL/MariaDB | Protocoles wire standards + TLS ; API MiniCloud de credentials courts + handler de gateway de jeton (`AzureSQLTokenHandler`, prêt non monté) | `psql`, `mariadb`, `psycopg`, PyMySQL, SQLAlchemy, drivers Go/JDBC | MSI/SPN (scope `ossrdbms-aad.database.windows.net`), mot de passe court via `credentials:issue` | `Partiel` | Les ressources SQL, l'émission/révocation de credentials courts (appliqués au moteur PostgreSQL/MariaDB via connexion admin) et le nettoyage contrôleur existent (`docs/operations/database-credentials.md`). Le handler de validation de jeton MSI/SPN comme credential SQL est testé mais **non monté** dans `server.go` ; aucun jeton AAD natif du moteur. MySQL n'est pas déployé (alias legacy MariaDB), aucune image/ressource MySQL exposée. |
| Cache Valkey/Memcached | Endpoints TLS internes, auth ACL/password ou jeton via handler de gateway cache (`AzureCacheTokenHandler`, prêt non monté) | Clients Valkey/RESP et Memcached, `azure-identity` pour le jeton | MSI/SPN (scope Azure) + ACL/password | `Partiel` | Les ressources cache existent ; le handler de validation MSI/SPN est prêt et testé mais non monté dans `server.go`. Le durcissement TLS/auth complet reste cible. Memcached sans SASL : accès privé documenté uniquement. |
| DNS | Management Azure DNS-like (zones/records) + ARM-like, RFC2136/TSIG/DDNS/ACME existants | `azure-mgmt-dns`, clients DNS/HTTP | MSI/SPN, scope `management.azure.com` | `Partiel` | La ressource DNS native, RFC2136/DDNS et ACME existent ; la surface REST Azure DNS (`azure-mgmt-dns`) n'est pas exposée. Sous-ensemble zones/records uniquement ; pas de Private DNS Zones complètes. |
| Web / Container Apps / VPN | Endpoints HTTP(S)/WebDAV/WireGuard existants ; VPN self-service API MiniCloud ; management/ARM-like cible | Clients HTTP/HTTPS, WebDAV, WireGuard, `azure-*` management si applicable | OIDC utilisateur ; `shared/vpn/connect` pour VPN ; MSI/SPN pour l'API management (cible) | `Partiel` | Les services existent et le VPN est administrable via API/CLI/portail/Terraform MiniCloud (`docs/operations/shared-services.md`), mais les surfaces de management Azure-like ne sont pas branchées. Pas de plan de contrôle Azure App Service/Container Apps complet. |
| Notify / Audit / Monitor | API HTTP notify/audit existantes, export/metrics OpenTelemetry/Prometheus ; management ARM-like cible | Clients HTTP, OpenTelemetry, Prometheus, SDK Azure Monitor si compatible | MSI/SPN pour l'API (cible) | `Partiel` | Seules les API MiniCloud et l'observabilité exposée existent ; pas d'API Azure Monitor/Log Analytics complète. |
| Socle transverse `internal/azurecompat` | Erreurs JSON (`code`, `message`, `innererror`, `requestId`), `x-ms-request-id`, `x-ms-version`, `api-version`, LRO `202` (`Location`, `Azure-AsyncOperation`, `Retry-After`), page `value`/`nextLink`, ETag/`If-Match`, scopes, IDs ARM, Blob handler, gateways SQL/cache | Utilisé par les handlers Go internes et adaptateurs | N/A (helpers) | `Partiel` | Le package et les handlers sont testés ; seuls Key Vault (routes), les scopes Key Vault et une partie du formatage d'erreurs sont effectivement branchés dans `server.go`. Blob, ARM, SQL/cache ne sont pas montés. |

## Surfaces d'administration MiniCloud liées aux briques Azure

| Capacité | API | CLI | Portail | Terraform/OpenTofu | Limites |
|---|---|---|---|---|---|
| Credentials DB courts | `POST .../credentials:issue`, `GET .../credentials`, `DELETE .../credentials/{leaseUID}` | `minicloud db credentials list\|issue\|revoke` | `ResourceDetailScreen` onglet Credentials DB | `minicloud_database_credential`, data source `minicloud_database_credentials` | PostgreSQL/MariaDB uniquement ; pas de route rotate ; mot de passe visible seulement à l'émission. |
| Key Vault Azure | `/api/v1/keyvault/{vault}/...` | Non dédié | Non dédié | Non dédié | Data plane au chemin passerelle, pas de hostname `*.vault.azure.net` ; persistance chiffrée locale. |
| Blob/ARM/SQL/cache | Handlers Go prêts, non montés | — | — | — | Aucune route HTTP publique par défaut ; à monter explicitement hors de ce lot. |

## Contrats transverses et refus propres

- **Erreurs** : enveloppe JSON
  `{"error":{"code":"...","message":"...","innererror":{...},"requestId":"..."}}`,
  en-têtes `x-ms-request-id` et `x-ms-version` (et écho de
  `x-ms-client-request-id`). Un `requestId` vide est généré.
- **Versions** : `api-version` en query (ARM/Key Vault/SQL) ou `x-ms-version`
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
  opérations ARM ; seules les opérations documentées et testées seront
  exposées, le reste devant renvoyer une erreur Azure propre.
- Nouveaux backends (Valkey/Memcached/Artemis/MinIO/SQL restent les backends
  uniques ; pas de second service Blob, pas de second courtier, pas de MySQL).
- Toute fonctionnalité Key Vault non implémentée (Managed HSM, purge/recover
  spécifique, etc.), tout protocole Event Hubs non implémenté (Kafka) et toute
  option Service Bus non testée sont refusés explicitement et ajoutés ici avec
  leur code d'erreur lorsqu'ils sont rencontrés.
