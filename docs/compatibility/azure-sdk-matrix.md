# Matrice de compatibilité Azure (SDK, surfaces, limites)

Cette matrice décrit ce qui est **réellement disponible aujourd'hui**, ce qui
n'est que **partiel**, et ce qui reste une **cible**. Une surface marquée
`Cible` ou `Non supporté` ne doit jamais répondre par un succès silencieux :
l'implémentation devra renvoyer une erreur Azure explicite (`404`, `409`, `501`
ou code dédié) et l'absence de l'opération est listée ci-dessous.

## Légende

| Statut | Signification |
|---|---|
| `Supporté` | Comportement vérifié par des tests wire-level dans le dépôt. |
| `Partiel` | Une partie du contrat existe ; les limites sont explicites. |
| `Cible` | Contrat planifié ; non exposé par le serveur à ce stade. |
| `Non supporté` | Hors périmètre ; refus propre obligatoire. |

Dernière mise à jour : 2026-12-23. Le socle transverse
`internal/azurecompat` fournit les erreurs JSON Azure, le LRO `202`,
`nextLink`, ETag/`If-Match`, le mapping des scopes Azure et les IDs ARM-like.
Il n'est pas encore branché sur les routes du serveur : les surfaces ARM-like,
Key Vault, Blob et Service Bus restent donc des **cibles** à ce stade.

## Authentification et identité

| Besoin | Surface / SDK cible | Auth MSI/SPN | Statut | Limites |
|---|---|---|---|---|
| Utilisateur (web/CLI) | OIDC/OAuth v2 `/identity/{tenant}/v1` et `/v2.0`, MSAL Python/Node/Go/Java/C# (`authorization_code` + PKCE, refresh, `userinfo`) | Utilisateur ; pas MSI/SPN | `Supporté` | L'application doit déclarer ses redirect URIs et ses scopes. Les autorités Azure publiques ne sont pas prises en charge ; configurer l'autorité MiniCloud. |
| Service principal par secret | `ClientSecretCredential` (`azure-identity`), `ConfidentialClientApplication` (MSAL) avec `client_credentials` | SPN | `Supporté` | Utiliser le `clientId` et le secret du service principal MiniCloud. Le service principal lié porte le RBAC et l'audit. |
| Service principal par certificat | `ClientCertificateCredential` (`azure-identity`), `private_key_jwt` / MSAL certificat | SPN | `Supporté` | Certificat enregistré sur l'application ; assertion courte (≤ 10 min) à `jti` anti-rejeu. Algorithmes disponibles : ES256/RS256/PS256/EdDSA. |
| MSI système ou user-assigned dans un pod | Endpoint local du sidecar (`IDENTITY_ENDPOINT` / `MSI_ENDPOINT`), `ManagedIdentityCredential` (`azure-identity` Python/Node/Go/Java/C#) | MSI | `Supporté` | Le certificat reste dans le sidecar ; aucun secret longue durée dans le conteneur. GET/POST, `Metadata: true` ou `X-IDENTITY-HEADER`, `api-version`, `resource` ou `scope`, sélecteurs `client_id`/`object_id`/`msi_res_id`. Plusieurs identités exigent un sélecteur. MSAL Python ne gère pas les MSI (utiliser `azure-identity`). |
| `DefaultAzureCredential` | `azure-identity` | MSI ou SPN | `Partiel` | Fonctionne uniquement si la chaîne atteint une source supportée (`ManagedIdentityCredential` via le sidecar, ou secret/certificat SPN configuré). Les autres sources (Azure CLI, Azure Arc, etc.) ne sont pas supportées. |
| Échange de jeton fédéré / `WorkloadIdentityCredential` | Kubernetes/OIDC subject token → jeton MiniCloud | Fédéré (cible) | `Cible` | Non implémenté aujourd'hui ; utiliser une MSI sidecar ou un SPN secret/certificat. |
| Middleware d'auth Azure universel | Bearer JWT MSI/SPN/user sur surfaces ARM-like et data planes | MSI + SPN | `Partiel` | Le socle de mapping des scopes et les helpers d'erreur existent. Le middleware `AuthenticateAzureRequest` et son branchement sur les routes restent à livrer. |
| Jeton expiré / mauvais tenant / mauvais scope / principal supprimé | Tous endpoints | MSI/SPN | `Cible` (middleware) | Doit produire `401`/`403` avec enveloppe Azure, sans fuite de jeton. Le socle actuel expose `AuthorizeScope` pour le contrôle de scope. |

### Scopes Azure mappés par `internal/azurecompat`

Les scopes sont normalisés en `https://<hôte-minuscule>/.default` (les formes
sans `/.default`, avec slash final, casse ou hôte en majuscules sont acceptées).
Un scope inconnu est refusé (`ErrUnsupportedScope`) ; un scope mal formé ou en
HTTP est refusé (`ErrInvalidScope`). Le mapping indique le service MiniCloud et
les permissions RBAC qui peuvent être contrôlées avec ce jeton ; il **ne
remplace pas** le RBAC (les rôles/assignations restent la décision finale).

| Scope Azure | Service MiniCloud | Permissions MiniCloud associées | Statut |
|---|---|---|---|
| `https://vault.azure.net/.default` | `vault` | `vault/read`, `vault/write`, `vault/reveal`, `transit/read`, `transit/write`, `transit/encrypt`, `transit/decrypt` | Mapping `Supporté` ; data plane Azure Key Vault `Cible` |
| `https://storage.azure.com/.default` | `s3` | `resources/read`, `resources/write`, `resources/delete` | Mapping `Supporté` ; Azure Blob REST `Cible` |
| `https://ossrdbms-aad.database.windows.net/.default` | `sql` | `resources/read`, `resources/write`, `resources/action` | Mapping `Supporté` ; gateway de jeton SQL `Cible` |
| `https://servicebus.azure.net/.default` | `messaging` | `resources/read`, `resources/write`, `resources/action` | Mapping `Supporté` ; passerelle Service Bus/Event Hubs `Cible` |
| `https://management.azure.com/.default` | `management` | Actions control plane (`resources/*`, `locks/manage`, `rbac/manage`, `audit/read`, `projects/manage`, `serviceprincipals/manage`, `quotas/read`, `settings/read`, `settings/manage`, `providers/manage`, `backups/manage`) | Mapping `Supporté` ; routeur ARM-like `Cible` |

Le scope natif `api://minicloud/...` reste géré par la surface OIDC MiniCloud
existante et n'est pas transformé en scope Azure par ce package.

## Matrice services × surfaces

| Service / composant | Surface Azure-compatible | SDK / outils cibles | Auth MSI/SPN | Statut | Limites et refus attendus |
|---|---|---|---|---|---|
| Control plane / ressources | ARM-like `/subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}/{name}` + listes, `api-version`, erreurs JSON, `x-ms-request-id`, pagination `nextLink`, LRO, ETag/`If-Match` | `azure-mgmt-*`, `az` CLI via cloud custom, SDK HTTP | Bearer MSI/SPN, scope `management.azure.com` | `Cible` | Le socle `internal/azurecompat` fournit construction/parse d'IDs ARM (sous-ressources et chemins de collection), erreurs, LRO et pagination. Le routeur ARM, le mapping vers le store et la parité `/api/v1` restent à brancher. Pas de couverture complète `azure-mgmt-*`, pas de déploiements ARM templates, pas de Azure Policy/RBAC Azure natif. |
| Identity / OIDC | Découverte OIDC, JWKS, `/authorize`, `/token`, `/userinfo`, `/revoke`, `/introspect` ; `/v1` et `/v2.0` | MSAL Python/Node/Go/Java/C#, `azure-identity` | Utilisateur, SPN secret/cert, MSI (émission de jetons) | `Supporté` | Voir `docs/compatibility/msal-azure-identity.md`. Autorité Azure publique hors périmètre ; `azure-identity` doit pointer vers l'autorité MiniCloud. |
| MSI | Sidecar local IMDS/App Service | `azure-identity` `ManagedIdentityCredential` | MSI système/user-assigned | `Supporté` | Détails et limites dans `docs/compatibility/msal-azure-identity.md`. Identité multiple : sélecteur obligatoire ; identité absente refusée proprement. |
| Key Vault (secrets, keys, certificates) | REST Azure Key Vault data plane (`api-version`, `SecretBundle`/`SecretItem`, pages `nextLink`, erreurs `SecretNotFound`/`Forbidden`) + CLI/SDK | `azure-keyvault-secrets`, `azure-keyvault-keys`, `azure-keyvault-certificates` ; CLI | MSI/SPN, scope `vault.azure.net` → service `vault` | `Cible` | Aujourd'hui seuls l'API MiniCloud `/api/v1/.../vault` et la ressource `security/keyvault` existent. Les routes REST Azure Key Vault ne sont pas exposées. Limites cibles : pas de Managed HSM, pas de clés HSM matérielles ; opérations/algorithme non supportés = erreur Azure explicite. |
| Stockage objet / Azure Blob | Azure Blob REST (containers, blobs, metadata, ETag/`If-Match`, `nextLink`, versioning/snapshots selon contrat) sur le **même** backend MinIO que S3 | `azure-storage-blob`, MinIO/S3 SDK, CLI | MSI/SPN, scope `storage.azure.com` → service `s3` ; clé de compte/SAS optionnelle cible | `Cible` | Un seul backend MinIO/S3, aucun second backend Blob. L'API S3 existe ; la surface Azure Blob REST, SAS et le mapping de versioning restent à livrer. Pas d'ADLS Gen2, pas de tiers Azure. |
| Service Bus / Event Hubs | Passerelle/adaptateur AMQP 1.0 + CBS/JWT (files, topics, subscriptions, send/receive), management/ARM-like | `azure-servicebus`, `azure-eventhub`, clients AMQP 1.0/JMS/MQTT 5 | MSI/SPN, scope `servicebus.azure.net` → service `messaging` ; CBS/JWT et users/clients natifs | `Cible` | Backend unique ActiveMQ Artemis ; pas de second courtier. La passerelle CBS et le management Azure ne sont pas encore exposés. Pas de Kafka Event Hubs, pas de garantie de toutes les options premium/sessions/transactions : les opérations non supportées doivent être refusées explicitement. |
| SQL PostgreSQL/MariaDB | Protocoles wire standards + TLS, `azure-identity` pour obtenir un jeton présenté comme credential via gateway | `psql`, `mariadb`, `psycopg`, PyMySQL, SQLAlchemy, drivers Go/JDBC | MSI/SPN, scope `ossrdbms-aad.database.windows.net` → service `sql` | `Cible` | Les ressources SQL et l'auth par secret généré existent ; la gateway TLS de validation des jetons MSI/SPN n'est pas encore livrée. MySQL n'est pas déployé (alias legacy MariaDB). Le jeton est accepté par la gateway MiniCloud, pas par un mécanisme AAD natif du moteur SQL. |
| Cache Valkey/Memcached | Endpoints TLS internes, auth ACL/password ou jeton via proxy d'auth | Clients Valkey/RESP et Memcached, `azure-identity` pour le jeton | MSI/SPN (proxy cible) + ACL/password | `Partiel` | Les ressources cache existent ; le proxy d'auth par jeton et le durcissement TLS/auth complet restent cibles. Memcached sans SASL : accès privé documenté uniquement. |
| DNS | Management Azure DNS-like (zones/records) + ARM-like, RFC2136/TSIG/DDNS/ACME existants | `azure-mgmt-dns`, clients DNS/HTTP | MSI/SPN, scope `management.azure.com` | `Partiel` | La ressource DNS native, RFC2136/DDNS et ACME existent ; la surface REST Azure DNS (`azure-mgmt-dns`) n'est pas encore exposée. Sous-ensemble zones/records uniquement ; pas de Private DNS Zones complètes. |
| Web / Container Apps / VPN | Endpoints HTTP(S)/WebDAV/WireGuard existants ; management/ARM-like et endpoints stables par service | Clients HTTP/HTTPS, WebDAV, WireGuard, `azure-*` management si applicable | OIDC utilisateur ; MSI/SPN pour l'API (cible) | `Partiel` | Les services existent ; les surfaces de management Azure-like ne sont pas encore branchées. Pas de plan de contrôle Azure App Service/Container Apps complet. |
| Notify / Audit / Monitor | API HTTP notify/audit existantes, export/metrics OpenTelemetry/Prometheus ; management ARM-like cible | Clients HTTP, OpenTelemetry, Prometheus, SDK Azure Monitor si compatible | MSI/SPN pour l'API (cible) | `Partiel` | Seules les API MiniCloud et l'observabilité exposée existent ; pas d'API Azure Monitor/Log Analytics complète. |
| Socle transverse `internal/azurecompat` | Erreurs JSON (`code`, `message`, `innererror`, `requestId`), `x-ms-request-id`, `x-ms-version`, `api-version`, LRO `202` (`Location`, `Azure-AsyncOperation`, `Retry-After`), page `value`/`nextLink`, ETag/`If-Match`, scopes, IDs ARM | Utilisé par les handlers Go internes et futurs adaptateurs | N/A (helpers) | `Partiel` | Le package compile et est testé seul. Pas encore consommé par `server.go` ni par les routes existantes ; aucun format de réponse MiniCloud existant n'est modifié. |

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
