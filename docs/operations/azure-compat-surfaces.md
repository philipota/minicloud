# Surfaces Azure-compatibles : exploitation et limites honnêtes

Ce document décrit les surfaces HTTP Azure-compatibles effectivement montées dans
`internal/server/server.go`, ce qui dépend d'un adaptateur injecté et ce qui reste
hors périmètre. La matrice de référence détaillée est
`docs/compatibility/azure-sdk-matrix.md`.

## Service Bus / Event Hubs — pont HTTP, pas de listener AMQP wire

Routes montées :

- `POST /api/v1/azure/servicebus/token` : validation d'un jeton MSI/SPN ou d'une
  requête CBS put-token, réponse nettoyée (`principal`, `operation`, `permission`).
- `GET/PUT/DELETE /api/v1/azure/servicebus/{namespace}/queues[/{queue}]`
- `GET/PUT/DELETE /api/v1/azure/servicebus/{namespace}/topics[/{topic}]`
- `GET/PUT/DELETE /api/v1/azure/servicebus/{namespace}/topics/{topic}/subscriptions[/{sub}]`
- `POST/GET .../{queue|topic}/messages`, `POST .../messages/{lock}/{action}`
  (`complete|abandon|deadletter`) et équivalents subscriptions.
- Alias acceptés dans le parseur : préfixe `namespaces/{ns}`, `eventhubs`/`consumergroups`
  à la place de `topics`/`subscriptions`.

Surfaces d'administration : CLI `minicloud azure servicebus token|queues|topics|subscriptions|messages ...`,
portail **Azure — Service Bus & DNS** (`AzureManagementScreen`), Terraform
`minicloud_azure_servicebus_queue`, `minicloud_azure_servicebus_topic`,
`minicloud_azure_servicebus_subscription`.

Limites explicites :

- **HTTP bridge uniquement** : aucune passerelle/listener **AMQP 1.0 + CBS wire** n'est
  exposée par ces routes ; les clients AMQP natifs doivent utiliser le backend Artemis
  directement (hors de cette API HTTP). Les opérations hors matrice (sessions,
  scheduling, transactions, rules/filters, batch, renew-lock, Event Hubs Kafka) sont
  refusées en `501 OperationNotSupported`.
- **Pas de route de découverte des namespaces** : le namespace est un segment d'URL
  fourni par l'appelant.
- **Adaptateurs injectables** : le broker runtime et l'administrateur de management
  sont injectés par `SetAzureServiceBusBackend` / `SetAzureServiceBusBroker` /
  `SetAzureServiceBusAdministrator` (ou via un adaptateur Artemis si l'application
  appelle `AttachAzureServiceBusArtemisConfig`). `server.go` ne branche ni Artemis ni
  variable d'environnement par défaut : sans adaptateur, les requêtes répondent `503`
  `ServiceUnavailable`.
- L'OpenAPI ne documente que les préfixes génériques `/api/v1/azure/servicebus/token`
  et `/api/v1/azure/servicebus/`, pas chaque sous-route.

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

- Le handler exige un backend `azurecompat.DNSBackend` injecté par
  `SetAzureDNSBackend`. `StoreAzureDNSBackend` existe dans
  `internal/server/azure_dns_store.go` pour mapper les ressources `network/dns-zone`,
  mais `server.go` ne l'attache pas par défaut et aucune variable d'environnement ne le
  configure : sans injection, les appels répondent `503 ServiceUnavailable`.
- Sous-ensemble zones/recordsets uniquement (`A`, `AAAA`, `CAA`, `CNAME`, `MX`, `NS`,
  `PTR`, `SOA`, `SRV`, `TXT`), pas de Private DNS Zones complètes ni de couverture
  exhaustive `azure-mgmt-dns`.
- L'OpenAPI ne documente que le préfixe générique `/api/v1/azure/dns/`.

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
- **Jetons SQL/cache** : `POST /api/v1/azure/sql/token` et
  `POST /api/v1/azure/cache/token` valident un jeton MSI/SPN avec les scopes Azure
  (`ossrdbms-aad.database.windows.net`, scope cache) et renvoient des credentials
  expurgés. Ce sont des endpoints de validation de jeton, pas des listeners réseau SQL
  ou cache : le manager de gateways réseau (`internal/gatewayruntime`,
  `AzureGatewayHandler`) existe et est testé, mais ses routes `/api/v1/azure/gateways...`
  ne sont pas montées dans `server.go` par défaut.
- **Key Vault** : data plane monté sous `/api/v1/keyvault/{vault}/...` (paths SDK et
  hostnames `*.vault.*` routés), persistant chiffré par `(tenant, vault)` sous
  `state_dir`, sans Managed HSM ni hostname public Azure réel.

## Adaptateurs et tests

Les backends Service Bus, DNS, Blob, credentials DB et services partagés sont des
interfaces Go injectables : les tests d'intégration utilisent des fakes
(`internal/integration/surfaces_test.go` pour Key Vault persistant + Blob injectable et
credentials DB avec fausse base) et les tests serveur couvrent les refus `503` sans
adaptateur, le RBAC et l'audit sans secret. Aucun secret réel n'est requis dans les
tests, docs ou logs.
