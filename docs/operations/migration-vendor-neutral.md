# Migration — surfaces neutres (vendor-neutral)

Le refactor de neutralisation des surfaces publiques a renommé les commandes
CLI, les ressources Terraform/OpenTofu, la route et les libellés du portail,
certains noms d'actions d'audit et la clé persistée des records DNS. Les
chemins HTTP de management Messaging/DNS restent neutres, mais les alias de
chemins Event Hubs ont été retirés.

Ce guide liste les correspondances ancien → nouveau et les vérifications à
faire avant/après mise à jour. Les limites et contrats détaillés restent dans
`docs/compatibility/cloud-sdk-matrix.md`,
`docs/operations/cloud-compat-surfaces.md` et
`docs/reference/admin-surface-matrix.md`.

## CLI

Le préfixe `minicloud azure` n'existe plus : utiliser `minicloudctl messaging` et
`minicloudctl dns`.

| Ancien | Nouveau |
|---|---|
| `minicloud azure servicebus token ...` | `minicloudctl messaging token ...` |
| `minicloud azure servicebus queues ...` | `minicloudctl messaging queues ...` |
| `minicloud azure servicebus topics ...` | `minicloudctl messaging topics ...` |
| `minicloud azure servicebus subscriptions ...` | `minicloudctl messaging subscriptions ...` |
| `minicloud azure servicebus messages ...` | `minicloudctl messaging messages ...` |
| `minicloud azure dns zones ...` | `minicloudctl dns zones ...` |
| `minicloud azure dns records ...` | `minicloudctl dns records ...` |

Mettre à jour les scripts, tâches CI et alias shell qui appelaient `minicloud
azure ...`.

## Terraform / OpenTofu

Les anciens types de ressources ne sont plus enregistrés par le provider.

| Ancienne ressource | Nouvelle ressource |
|---|---|
| `minicloud_azure_servicebus_queue` | `minicloud_messaging_queue` |
| `minicloud_azure_servicebus_topic` | `minicloud_messaging_topic` |
| `minicloud_azure_servicebus_subscription` | `minicloud_messaging_subscription` |
| `minicloud_azure_dns_zone` | `minicloud_dns_zone` |
| `minicloud_azure_dns_record_set` | `minicloud_dns_record_set` |

Procédure recommandée après sauvegarde de l'état :

1. Remplacer les types dans les fichiers `.tf`.
2. Renommer les adresses d'état avec `tofu state mv` (ou `terraform state mv`),
   par exemple :
   `tofu state mv minicloud_azure_servicebus_queue.orders minicloud_messaging_queue.orders`.
3. Lancer `tofu plan` / `terraform plan` et vérifier qu'aucun remplacement
   inattendu n'est proposé. Les ressources disposent d'importers si une
   réimportation est nécessaire.

## Portail

| Ancien | Nouveau |
|---|---|
| Route `/platform/azure` | Route `/platform/messaging-dns` |
| `AzureManagementScreen` | `MessagingDNSScreen` |
| Libellé « Azure — Service Bus & DNS » | Libellé « Messagerie & DNS » |

L'ancienne route n'est pas conservée dans les redirections legacy : mettre à
jour les favoris et liens internes.

## Chemins API

Les chemins de base restent inchangés : `/api/v1/messaging/...`,
`POST /api/v1/messaging/token` et `/api/v1/dns/zones/...`. Les alias de
chemins Event Hubs sont retirés et ne sont plus interprétés comme des
topics/subscriptions ; ils répondent désormais `501 OperationNotSupported`.
Le préfixe `namespaces/{ns}` reste accepté comme alias du segment
`{namespace}`.

| Ancien chemin | Nouveau chemin |
|---|---|
| `/api/v1/messaging/{ns}/eventhubs[/{hub}]` (et `eventhub`, `hubs`, `hub`) | `/api/v1/messaging/{ns}/topics[/{topic}]` |
| `/api/v1/messaging/{ns}/eventhubs/{hub}/messages...` | `/api/v1/messaging/{ns}/topics/{topic}/messages...` |
| `/api/v1/messaging/{ns}/eventhubs/{hub}/consumergroups[/{cg}]` | `/api/v1/messaging/{ns}/topics/{topic}/subscriptions[/{sub}]` |
| `/api/v1/messaging/{ns}/eventhubs/{hub}/consumergroups/{cg}/messages/{lock}/{action}` | `/api/v1/messaging/{ns}/topics/{topic}/subscriptions/{sub}/messages/{lock}/{action}` |

Pour le DNS management, utiliser `/api/v1/dns/zones/...` ; `/api/v1/resources/...`
sert au routeur ARM-like en lecture `GET/HEAD` dans `server.go`.

## Actions d'audit

| Ancienne action | Nouvelle action |
|---|---|
| `azure.servicebus.request` | `messaging.request` |
| `azure.servicebus.token.authenticate` | `messaging.token.authenticate` |
| `azure.dns.request` | `dns.request` |
| `azure.messaging.authorize` | `messaging.authorize` |
| `azure.messaging.endpoints.read` | `messaging.endpoints.read` |
| `azure.cache.token.authenticate` | `cache.token.authenticate` |
| `azure.sql.token.authenticate` | `sql.token.authenticate` |

Mettre à jour les filtres, tableaux de bord, alertes et exports d'audit.
Prévoir temporairement des filtres couvrant l'ancien libellé pour les
événements historiques déjà enregistrés.

## Clé persistée DNS (`azureProperties` → `dnsProperties`)

Les records DNS persistés dans les outputs de ressources écrivent désormais
la clé `dnsProperties` (et non plus `azureProperties`). Des ressources
persistées avant le refactor peuvent encore contenir l'ancienne clé : la
lecture de `azureProperties` reste assurée en repli tant que `dnsProperties`
est absent, puis la clé est réécrite au format `dnsProperties` à la première
mise à jour du record (couvert par
`TestDNSStoreBackendLegacyAzurePropertiesFallback`).

Précautions :

- sauvegarder l'état/les données du control plane avant mise à jour ;
- ne pas considérer `azureProperties` comme format d'écriture ni rétrograder
  une instance après migration sans sauvegarde ;
- vérifier après mise à jour que les zones et records DNS existants sont
  toujours listés et lisibles via l'API, la CLI et le portail ;
- lors d'une restauration/import d'anciennes données, contrôler la présence de
  l'ancienne clé avant de considérer les records comme migrés.

## Contrat MSAL/MSI et variables d'environnement

MiniCloud injecte dans les pods les variables suivantes :

- `IDENTITY_ENDPOINT`, `IDENTITY_HEADER`
- `MSI_ENDPOINT`, `MSI_SECRET`
- `AZURE_POD_IDENTITY_AUTHORITY_HOST`

`AZURE_POD_IDENTITY_AUTHORITY_HOST` est restaurée et requise : MSAL Python,
TypeScript, Java et C# la lisent explicitement pour le fallback IMDS/VM. Ne pas
la supprimer via un filtre de variables ou un runtime personnalisé, et ne pas
la renommer en variable neutre. MiniCloud n'injecte pas
`IDENTITY_SERVER_THUMBPRINT`, `IMDS_ENDPOINT` ni les variables de région
(`REGION_NAME`, `MSAL_FORCE_REGION`) : les laisser absentes/vides pour éviter
de basculer vers Azure Arc, Service Fabric ou une autorité régionale.

## Ce qui reste volontairement compatible wire

Ces noms ne font pas partie du renommage des surfaces MiniCloud et doivent
rester inchangés côté clients et configuration :

- **Scopes et audiences** : `https://vault.azure.net`,
  `https://storage.azure.com`,
  `https://ossrdbms-aad.database.windows.net`,
  `https://servicebus.azure.net`, `https://management.azure.com` ; le gateway
  token accepte aussi l'audience JWT secondaire `https://eventhubs.azure.net`
  et le suffixe d'hôte CBS par défaut reste `servicebus.windows.net`.
- **Hostnames et en-têtes de protocole** : routage SDK par hostname
  (`*.vault.*`, `*.blob.*`/`*.blob.core.windows.net`, hostnames
  `management`/`arm`), préfixes de chemin `/keyvault/`, `/vault/`,
  `/storage/blob/`, `/storage/`, `/blob/`, `/arm/`, IDs ARM-like
  (`Microsoft.Network/dnsZones`, etc.), en-têtes `x-ms-request-id`,
  `x-ms-version`, `api-version`, `ETag`/`If-Match`, et `Metadata: true` /
  `X-IDENTITY-HEADER` côté MSI.
- **Bibliothèques et packages externes** : `azure-identity`,
  `azure-mgmt-*`, `azure-keyvault-*`, `azure-storage-blob`, MSAL et les noms
  de variables exigés par ces bibliothèques.
- **Connecteurs DNS fournisseurs** : les IDs du catalogue
  `/api/v1/dns/providers` (`ovh`, `ovh-dynhost`, `cloudflare`, `hetzner`,
  `desec`, `digitalocean`, `rfc2136`, `dyndns2`, `duckdns`, `dynv6`, `dynu`,
  `noip`, `freedns`) restent ceux des API externes correspondantes.

## Checklist sauvegarde et vérification

- [ ] Sauvegarder l'état Terraform/OpenTofu et la configuration/les données du
      control plane (`state_dir`, ressources et outputs, sauvegardes locales),
      et vérifier que la restauration est possible.
- [ ] Mettre à jour scripts/CI CLI (`minicloud azure` → `minicloudctl messaging` /
      `minicloudctl dns`), fichiers HCL et liens/boucles du portail.
- [ ] Après renommage d'état Terraform/OpenTofu, vérifier qu'un `plan` ne
      recrée pas les files/topics/subscriptions/zones/records existants.
- [ ] Vérifier que les clients API n'appellent plus
      `.../eventhubs...` ni `.../consumergroups...`, et que
      `namespaces/{ns}` reste réservé à l'alias de namespace.
- [ ] Mettre à jour les requêtes d'audit et vérifier l'émission des nouvelles
      actions (`messaging.*`, `dns.request`, `cache.token.authenticate`,
      `sql.token.authenticate`).
- [ ] Vérifier la lecture des zones/records DNS existants après mise à jour
      (clé `dnsProperties`, anciennes données `azureProperties`).
- [ ] Vérifier que les manifestes/runtimes conservent
      `AZURE_POD_IDENTITY_AUTHORITY_HOST` et les autres variables MSI/MSAL
      injectées, et qu'un pod obtient bien un jeton MSI/MSAL.
- [ ] Faire un test de fumée des surfaces : CLI `messaging`/`dns`, endpoints
      `/api/v1/openapi.json`, `/api/v1/messaging/...`, `/api/v1/dns/zones/...`,
      route portail `/platform/messaging-dns`.
- [ ] Ne consigner aucun jeton, mot de passe ou secret dans les journaux de
      migration ou les rapports de vérification.
