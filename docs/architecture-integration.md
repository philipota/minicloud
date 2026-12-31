# Intégration des services et jobs récurrents

Cette page présente le **socle générique d'intégration des services** et le
**moteur de jobs persistants** de MiniCloud (vague 0). Le socle est
volontairement indépendant d'un backend particulier : il s'applique aux
services SaaS partagés, aux instances PaaS et aux services natifs. La vague Git
SaaS/PaaS utilise ce socle ; les vagues suivantes (Drive/DB Studio,
SQL/S3/Messaging/VPN, natifs) s'appuient sur les mêmes contrats sans ajouter de
logique backend dans le contrôleur.

Références : [design](superpowers/specs/2026-12-27-platform-integration-jobs-design.md)
et [plan d'implémentation](superpowers/plans/2026-12-27-platform-integration-jobs-foundation.md).
Les schémas Mermaid des comptes partagés, des rôles/audiences et des patrons
d'intégration par service sont dans
[Patrons d'intégration et schémas ops/dev](architecture-patterns.md).

## 1. Vue d'ensemble — ServiceController et IntegrationAdapters

![Socle d'intégration unifié : sources de vérité MiniCloud, ServiceController, scheduler de jobs persistants, IntegrationAdapters par capacités et backends SaaS/PaaS/natifs](assets/diagrams/platform-service-integration.svg)

Le socle sépare trois responsabilités :

1. **Sources de vérité MiniCloud** : utilisateurs, groupes effectifs, rôles
   applicatifs, configurations déclaratives, références de secrets, audit et
   état persistant des jobs (`JobDefinition`/`JobRun`).
2. **Contrôleur générique** :
   - `ServiceIntegration` décrit une instance (`serviceId`, `instanceId`,
     `kind` SaaS/PaaS/natif, capacités, endpoints, refs de secrets) ;
   - `Registry` associe une instance à des adaptateurs par capacité
     (`DirectoryApplier`, `DirectoryObserver`, `ProbeAdapter`, …) ;
   - `integration.Controller` (rôle conceptuel **ServiceController**) résout
     l'état désiré, observe si la capacité est disponible, détecte la dérive,
     applique l'état désiré complet et répare selon la politique demandée ;
   - le scheduler `internal/jobs` gère les définitions, runs, curseurs,
     batching, leases, backoff, reprise après crash et déclenchements manuels.
3. **Adaptateurs et backends** : chaque backend reste responsable de sa
   traduction interne (Forgejo, PostgreSQL, MinIO, Artemis, etc.). Aucun
   backend n'est réimplémenté dans le control plane.

## 2. Cycle asynchrone, tombstones et auto-réparation

![Cycle asynchrone : écriture découplée de l'état désiré, scheduler, ServiceController, IntegrationAdapter, retries/tombstones/auto-réparation, observabilité et familles de jobs récurrentes](assets/diagrams/platform-reconciliation-jobs.svg)

- **Écriture découplée** : les mutations utilisateur/groupe/rôle persistent
  l'état désiré et rendent la main ; les adaptateurs ne sont pas appelés
  synchroniquement par les handlers de mutation.
- **Jobs persistants** : `JobDefinition` et `JobRun` sont stockés dans les
  tables `job_definitions`/`job_runs` (Ent). Le scheduler exécute les scopes
  dus sous lease leader, avec curseur, lots bornés, backoff exponentiel
  plafonné à 15 min et reprise des runs `running`/`queued` bloqués après crash.
- **Isolation** : un scope par tenant/service (par exemple
  `tenant:<tenantUid>/service:<service>` pour `directory-sync-shared`) isole
  les échecs et backoffs ; un handler ou scope disparu désactive la définition
  en `status: orphaned` au lieu d'échouer en boucle.
- **Suppressions fiables** : la suppression d'un utilisateur marque ses comptes
  partagés `Deleted` (tombstone) ; le job rejoue l'opération backend jusqu'à
  confirmation, puis purge la ligne. Aucun contenu applicatif (dépôts,
  fichiers, données) n'est supprimé par le scheduler.
- **Audit et sécurité** : audit `jobs.run` anti-spam (transitions de statut et
  échecs uniquement) et `jobs.run.manual` au déclenchement ; toutes les
  erreurs persistées, renvoyées ou auditées passent par
  `jobs.SanitizeError` (jetons, secrets, clés JSON entre guillemets).

## 3. Jobs et surfaces d'administration

Jobs enregistrés par le bootstrap :

| Job | Scopes | Intervalle | Rôle |
| --- | --- | --- | --- |
| `directory-sync-shared` | un par tenant et service partagé | 30 s | backfill et projection des comptes/groupes effectifs/rôles vers les adaptateurs configurés ; suppression des tombstones après confirmation backend |
| `directory-sync-paas` | un par tenant | 30 s | synchronise comptes/groupes/rôles des ressources `dev/git` dédiées via l'API admin Forgejo du provider |
| `job-history-cleanup` | `platform` | 6 h | purge des runs terminés au-delà de la rétention (30 jours par défaut) |

Surfaces :

- **API** : `GET /api/v1/jobs` (`settings/read`, limité au tenant appelant) et
  `POST /api/v1/jobs/{name}/run` (`settings/manage`, `202 Accepted`, run mis en
  file ; `404` inconnu/hors tenant, `409` désactivé/orphelin, `503` sans
  scheduler).
- **CLI** : `minicloudctl platform jobs list [--output table|json]` et
  `minicloudctl platform jobs run --name <job> [--scope <scope>]`.
- **Portail** : **Plateforme → Services MiniCloud → Jobs récurrents** (statut,
  dernière erreur, prochaine exécution, bouton **Lancer**, runs récents).
- **Configuration des services partagés** : `minicloud_shared_service` en
  OpenTofu, panneau de configuration persistée et routes génériques
  `/shared-services/{service}/config|accounts/resync`. Voir
  [Services partagés](operations/shared-services.md) et
  [Utilisation](usage.md).

## 4. Limites et vagues suivantes

- Git est disponible en **SaaS partagé** (`git`, adaptateur HTTP/Forgejo,
  application OIDC gérée `minicloud-git`, rôles `read`/`write`/`admin`) et en
  **PaaS dédié** (`dev/git`, synchronisation `directory-sync-paas`) ; le pont
  Forgejo partagé et son déploiement restent externes au control plane.
- **Classifications** : Notify et les services natifs (Identity, KeyVault, DNS)
  sont portés par le control plane. DB Studio est un **PaaS gouverné** par
  MiniCloud : ressources `dbstudio/studio` + `sql/postgresql` déployées par
  tenant, avec une projection/OIDC/RBAC native dans le control plane ; ce n'est
  pas un SaaS partagé via le contrat `sharedservices`. Les autres services
  SaaS/PaaS gardent leurs adaptateurs existants ; les rôles applicatifs sont
  calculés depuis les mappings groupe → rôle pour Git/Forgejo et Chat, et les
  autres services utilisent les permissions RBAC et le contrôleur MiniCloud
  (Broker, ntfy, VPN).
- Les routes de resynchronisation explicites existantes restent synchrones ;
  les mutations utilisateur et les jobs récurrents sont asynchrones.
- Les opérations à revendication de sécurité distincte (par exemple SLA
  `pendingRevocation` avec échéance dédiée) et la migration complète des
  boucles historiques (DB Studio, credentials, MSI/PKI/DNS/TLS) vers le
  scheduler relèvent des vagues suivantes documentées dans le
  [design](superpowers/specs/2026-12-27-platform-integration-jobs-design.md).
