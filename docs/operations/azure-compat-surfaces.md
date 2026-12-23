# Surfaces Azure-compatibles : exploitation et limites honnêtes

Ce document décrit les surfaces HTTP Azure-compatibles effectivement montées dans
`internal/server/server.go`, ce qui dépend d'un adaptateur injecté et ce qui reste
hors périmètre. La matrice de référence détaillée est
`docs/compatibility/azure-sdk-matrix.md`.

## Service Bus / Event Hubs — pont HTTP, alias Event Hubs, pas de listener AMQP wire

Routes montées par `server.go` :

- `POST /api/v1/azure/servicebus/token` : validation d'un jeton MSI/SPN ou d'une
  requête CBS put-token, réponse nettoyée (`principal`, `operation`, `permission`).
- `GET/PUT/DELETE /api/v1/azure/servicebus/{namespace}/queues[/{queue}]`
- `GET/PUT/DELETE /api/v1/azure/servicebus/{namespace}/topics[/{topic}]`
- `GET/PUT/DELETE /api/v1/azure/servicebus/{namespace}/topics/{topic}/subscriptions[/{sub}]`
- `POST/GET .../{queue|topic}/messages`, `POST .../messages/{lock}/{action}`
  (`complete|abandon|deadletter`) et équivalents subscriptions.
- Alias acceptés dans le parseur : préfixe `namespaces/{ns}`, `eventhubs`/`consumergroups`
  à la place de `topics`/`subscriptions`.

Alias HTTP Event Hubs monté par `server.go` (`internal/server/azure_eventhubs_handlers.go`
fournit aussi l'helper additif idempotent) :

- `POST /api/v1/azure/eventhubs/token` → `s.handleAzureServiceBusToken`
- `GET/HEAD/POST/PUT/PATCH/DELETE /api/v1/azure/eventhubs/{rest...}` →
  `s.auth(s.handleAzureServiceBus)` ; le parseur Service Bus accepte le préfixe
  `/api/v1/azure/eventhubs` et les alias `eventhubs`/`consumergroups`.
- `RegisterAzureEventHubsRoutes()` / `AzureEventHubsHandler()` /
  `AzureEventHubsTokenHandler()` restent disponibles (réécriture explicite du
  préfixe `/eventhubs` vers `/servicebus`), sans second moteur : alias
  `eventhubs`/`consumergroups`, RBAC, audit `azure.servicebus.*`, validation CBS/JWT
  et erreurs Azure restent ceux de Service Bus. L'helper détecte les motifs déjà
  présents et ne crée pas de doublon ServeMux.

Surfaces d'administration : CLI `minicloud azure servicebus token|queues|topics|subscriptions|messages ...`,
portail **Azure — Service Bus & DNS** (`AzureManagementScreen`), Terraform
`minicloud_azure_servicebus_queue`, `minicloud_azure_servicebus_topic`,
`minicloud_azure_servicebus_subscription`.

Limites explicites :

- **HTTP bridge uniquement** : aucune passerelle/listener **AMQP 1.0 + CBS wire**,
  **MQTT 5** ou **JMS/OpenWire** n'est exposée par ces routes ; les clients natifs
  doivent utiliser le backend Artemis directement (hors de cette API HTTP). Les
  opérations hors matrice (sessions, scheduling, transactions, rules/filters, batch,
  renew-lock, Event Hubs Kafka, offsets/checkpoints/partitions réels) sont refusées en
  `501 OperationNotSupported`.
- **Validation CBS/JWT HTTP JSON seulement** : `tokenType` doit être `jwt` ;
  l'audience CBS est liée au namespace et le suffixe d'hôte accepté par défaut est
  `servicebus.windows.net` (`eventhubs.net` n'est pas accepté par défaut). Le gateway
  accepte les jetons d'audience `servicebus.azure.net` et `eventhubs.azure.net` et les
  scopes `servicebus.azure.net/.default` / `management.azure.com/.default` pour le
  management HTTP ; aucun jeton brut n'est renvoyé ou audité.
- **Pas de route de découverte des namespaces** : le namespace est un segment d'URL
  fourni par l'appelant.
- **Adaptateurs et moteur Artemis** : `server.New` tente
  `AttachAzureServiceBusArtemis()` quand `deps.Resources` existe ; l'attache ne réussit
  que si un provider `messaging/broker` expose `ServiceBusArtemisAdminSource` et que le
  store est présent. Le broker/admin peut aussi être injecté par
  `SetAzureServiceBusBackend` / `SetAzureServiceBusBroker` /
  `SetAzureServiceBusAdministrator`, ou via `AttachAzureServiceBusArtemisConfig`.
  Aucune variable d'environnement ne configure Artemis pour Service Bus ; sans
  adaptateur, les requêtes répondent `503 ServiceUnavailable`. L'adaptateur Artemis
  délègue la création/suppression des files/topics à l'admin Artemis, mais les
  abonnements et boîtes aux lettres de messages restent un fallback **process-local**
  (`providers.ServiceBusArtemisBackend`) : non durable, perdu au redémarrage et non
  visible par les clients Artemis natifs. `AllowMemoryFallback` est un opt-in explicite
  réservé aux tests/développement.
- L'OpenAPI est généré depuis les motifs réellement enregistrés : il inclut
  `/api/v1/azure/servicebus/token`, `/api/v1/azure/servicebus/{rest...}`,
  `/api/v1/azure/eventhubs/token` et `/api/v1/azure/eventhubs/{rest...}` avec leurs
  méthodes réelles, ainsi que les préfixes génériques
  `/api/v1/azure/servicebus/...` et `/api/v1/azure/eventhubs/...`. Les sous-routes
  métier (`queues`, `topics`, `messages`, abonnements) ne sont pas énumérées
  individuellement.

## Messagerie multi-protocoles — MQTT 5, AMQP 1.0, JMS, HTTP management, CBS

Le modèle `internal/messagingendpoint` projette quatre pattes homogènes
(`amqp`, `jms`, `mqtt5`, `http-management`) pour un même `messaging/broker` et le
`AccessController` partagé applique tenant, RBAC, ACL par topic/file et quotas par
identité et par patte. `RegisterAzureMQTTRoutes()` (appelé dans `server.go`) monte
`GET /api/v1/azure/messaging/endpoints?namespace=...`,
`POST /api/v1/azure/messaging/authorize` et
`POST /api/v1/azure/messaging/mqtt/authorize`. **Artemis reste le seul courtier et
moteur wire** : MiniCloud ne fournit ni machine à états wire MQTT 5/AMQP 1.0/JMS, ni
nouvel accepteur ; les URLs d'endpoint sont des projections des outputs de ressource
et les clients natifs se connectent directement à Artemis.

| Patte | Endpoints par défaut (TLS) | Auth / ACL | Surface MiniCloud | Wire et limites |
|---|---|---|---|---|
| AMQP 1.0 | `amqp://<host>:5672`, `amqps://<host>:5671` | Mot de passe, certificat client/mTLS, jeton MSI/SPN ; ACL/quotas via `AccessController` | Modèle + discovery + `POST /api/v1/azure/messaging/authorize` (`protocol=amqp`) | Aucun listener/lien AMQP 1.0 ni trame CBS dans MiniCloud ; accepteur Artemis natif. |
| JMS (Artemis Core) | `tcp://<host>:61616`, `ssl://<host>:61617` (alias `jms`, `core`, `openwire`) | Mot de passe, certificat client/mTLS, jeton MSI/SPN ; ACL/quotas partagés | Modèle + discovery + `POST /api/v1/azure/messaging/authorize` (`protocol=jms`) | Aucune machine wire JMS/OpenWire ni listener côté MiniCloud ; Artemis uniquement. |
| MQTT 5 | `mqtts://<host>:8883` ; TLS **obligatoire** (port clair 1883 jamais retenu) | Comptes/clients gérés, certificat client/mTLS, jeton MSI/SPN ; ACL/quotas partagés | `POST /api/v1/azure/messaging/mqtt/authorize` impose `protocolVersion=5` + TLS et valide l'identité/ACL ; discovery et authorize générique | La passerelle HTTP valide l'autorisation et ne publie/reçoit pas ; accepteur MQTT 5/TLS Artemis. TLS/version invalide `400`, auth/ACL `401`/`403`, quota `429`, contrôleur absent `503`. |
| HTTP management | `http://<host>:8161`, `https://<host>:8443`, chemin `/console` | Mot de passe ou jeton MSI/SPN ; ACL/quotas partagés | Modèle + discovery + `POST /api/v1/azure/messaging/authorize` (`protocol=http-management`) | Pas de serveur/console HTTP Artemis ni de plan de contrôle Azure dans MiniCloud ; ne pas confondre avec le pont Service Bus HTTP. |
| CBS (AMQP put-token) | Pas de port/listener : validation sur l'endpoint token HTTP | Jeton MSI/SPN/JWT, `tokenType=jwt`, audience liée au namespace, suffixe `servicebus.windows.net` par défaut | `POST /api/v1/azure/servicebus/token` (+ alias `POST /api/v1/azure/eventhubs/token` prêt via `RegisterAzureEventHubsRoutes`) | Validation JSON uniquement, aucune trame CBS/lien AMQP wire, aucun état négocié ; mauvais type/audience `400`, jeton invalide/expiré/scope `401`/`403`, opération hors matrice `501`. |

Surfaces et tests associés : `internal/server/azure_mqtt_handlers.go` et
`azure_mqtt_handlers_test.go` (TLS MQTT, comptes/certificats/jetons, ACL/quotas,
endpoints), `internal/messagingendpoint/*_test.go` (matrice des quatre pattes) et
`internal/server/azure_eventhubs_handlers_test.go` (alias Event Hubs, send/receive/
manage/token, CBS/JWT, refus explicites). La matrice détaillée se trouve dans
`docs/compatibility/azure-sdk-matrix.md`.

## Azure DNS management — backend injectable

Routes montées (alias `/api/v1/azure/dns/...` et `/api/v1/dns/azure/...`) :

- `GET/PUT/PATCH/DELETE /subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones[/{zone}]`
- `GET /.../dnsZones/{zone}/recordsets` (filtre type) et
  `GET/PUT/PATCH/DELETE /.../dnsZones/{zone}[/recordsets]/{type}/{name}`
- `api-version` obligatoire, valeurs acceptées : `2018-05-01`, `2023-07-01`,
  `2024-06-01` ; pagination `$top`/`$skiptoken`/`nextLink`, `ETag`/`If-Match`.

Surfaces : CLI `minicloud azure dns zones list|get|put|delete` et
`records list|get|put|delete --subscription-id ... --group ... --zone ... --type ... --name ...`
(`--subscription-id` évite la collision avec l'option globale `--subscription`),
portail `AzureManagementScreen`, Terraform `minicloud_azure_dns_zone` et
`minicloud_azure_dns_record_set`.

Limites explicites :

- Le handler exige un backend `azurecompat.DNSBackend`. `server.New` attache
  automatiquement `StoreAzureDNSBackend` (`internal/server/azure_dns_store.go`) quand
  un store est présent : les zones sont persistées comme ressources
  `network/dns-zone` et les records dans leurs outputs, compatibles avec le serveur
  DNS existant. `SetAzureDNSBackend` permet de remplacer le backend ou de le retirer ;
  sans store ni backend, les appels répondent `503 ServiceUnavailable`.
- Sous-ensemble zones/recordsets uniquement (`A`, `AAAA`, `CAA`, `CNAME`, `MX`, `NS`,
  `PTR`, `SOA`, `SRV`, `TXT`), pas de Private DNS Zones complètes ni de couverture
  exhaustive `azure-mgmt-dns`.
- L'OpenAPI inclut les préfixes enregistrés `/api/v1/azure/dns/{rest...}` et
  `/api/v1/dns/azure/{rest...}` avec leurs méthodes réelles (`get`, `head`, `post`,
  `put`, `patch`, `delete`) ainsi que les préfixes génériques `/api/v1/azure/dns/` et
  `/api/v1/dns/azure/`.

## Blob REST, ARM-like, jetons SQL/cache et gateways réseau

- **Blob** : handler monté sur `/api/v1/azure/blob/` (alias `/api/v1/storage/`,
  `/api/v1/blob/`) et routage par hostname `*.blob.*`/`*.blob.core.windows.net`
  (`azureSDKRouting`). Le backend est `MinIOObjectBackend` configuré par
  `MINICLOUD_MINIO_ENDPOINT`/`MINICLOUD_MINIO_ACCESS_KEY`/`MINICLOUD_MINIO_SECRET_KEY`
  (ou injecté par `SetAzureBlobBackend`). Sans backend configuré, les requêtes
  échouent proprement ; il n'y a pas de second backend Blob ni d'ADLS Gen2/SAS complet.
- **ARM-like** : routeur minimal monté en lecture `GET/HEAD` sur
  `/api/v1/azure/arm/...`, `/api/v1/arm/...`, `/azure/arm/...` et
  `/subscriptions/...` (ainsi que hostnames de management) ; il résout les ressources
  MiniCloud existantes via le store et le RBAC. Pas de `PUT/DELETE ARM`, pas de
  déploiements ARM templates, pas de Azure Policy/RBAC Azure natif.
- **Jetons SQL/cache et gateways réseau** : `POST /api/v1/azure/sql/token` et
  `POST /api/v1/azure/cache/token` valident un jeton MSI/SPN avec les scopes Azure
  (`ossrdbms-aad.database.windows.net`, scope cache) et renvoient des credentials
  expurgés. Ce sont des endpoints de validation de jeton, pas des listeners réseau SQL
  ou cache par eux-mêmes. Les routes `/api/v1/azure/gateways` et
  `/api/v1/azure/gateways/{rest...}` sont montées par `server.go` via
  `RegisterAzureGatewayRoutes` : liste, statut, démarrage et arrêt d'écouteurs runtime
  SQL/cache (`internal/gatewayruntime`). Le manager est injectable via
  `AttachAzureGatewayManager` ou construit paresseusement depuis
  `SetAzureTokenVerifier` ; RBAC `resources/read` pour la lecture et
  `resources/action` pour les mutations ; pas d'événement d'audit dédié dans ce
  handler ; état runtime non persisté au redémarrage ; pas de TLS par défaut sans
  `TLSConfig` ; pas de CLI, portail ou Terraform dédiés ; l'OpenAPI reflète les
  méthodes réelles `get/head/post/delete`.
- **Key Vault** : data plane monté sous `/api/v1/keyvault/{vault}/...` (paths SDK et
  hostnames `*.vault.*` routés), persistant chiffré par `(tenant, vault)` sous
  `state_dir`, sans Managed HSM ni hostname public Azure réel.

## Métriques Prometheus, santé détaillée et limites

`internal/observability/metrics.go` fournit un exporter Prometheus texte (0.0.4) et
`internal/server/health_metrics.go` fournit les handlers authentifiés
`GET /metrics`, `GET /api/v1/health/details` (filtre `?component=`) et
`GET /api/v1/health/history`, enregistrés par `RegisterObservabilityRoutes`. Les
métriques exposent les statuts/latences de santé, un timestamp et, si des sources
sont injectées, des compteurs préfixés `minicloud_keyvault_requests_total`,
`minicloud_blob_requests_total`, `minicloud_gateway_requests_total`,
`minicloud_credentials_requests_total` et
`minicloud_shared_services_requests_total` ; les messages de composants et les secrets
ne sont jamais exportés (redaction des labels).

Limites explicites : `server.go` n'appelle pas encore `RegisterObservabilityRoutes`,
donc **aucune route `/metrics` Prometheus ni route d'historique n'est montée par
défaut** ; elles le sont uniquement si l'application appelle
`RegisterObservabilityRoutes` (les tests serveur et d'intégration le font
explicitement). `/api/v1/health` reste limité aux sondes `pki`, `store` et
`sharedServices`, sans filtre ni historique. Les compteurs métier sont injectables via
`ConfigureObservabilityMetrics`/`Set*MetricsSource` et ne sont pas encore alimentés
automatiquement par tous les handlers. Il n'existe pas de CLI, portail ou Terraform
dédiés aux métriques, ni de collecteur/push Prometheus externe.

## Adaptateurs et tests

Les backends Service Bus, DNS, Blob, credentials DB et services partagés sont des
interfaces Go injectables : les tests d'intégration utilisent des fakes
(`internal/integration/surfaces_test.go` pour Key Vault persistant + Blob injectable et
credentials DB avec fausse base) et les tests serveur (`azure_servicebus_handlers_test.go`,
`azure_eventhubs_handlers_test.go`, `azure_mqtt_handlers_test.go`) couvrent les refus
`503` sans adaptateur, le RBAC, les alias Event Hubs, les refus CBS/JWT/MQTT et l'audit
sans secret. `internal/integration/final_convergence_test.go` couvre le parcours
serveur complet : DNS sur store, fallback Artemis explicite, MQTT/multi-protocoles,
statut gateways, credentials HTTP/broker, métriques/health details et matrice/OpenAPI.
Aucun secret réel n'est requis dans les tests, docs ou logs.
