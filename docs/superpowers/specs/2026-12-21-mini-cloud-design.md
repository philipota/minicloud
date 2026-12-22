# Mini Cloud — plateforme mini-cloud générique (design)

Date : 2026-12-21
Statut : à approuver

## 1. Intention et pourquoi

Construire un **mini-cloud générique auto-hébergé**, utilisable par toute
personne ou petite équipe qui veut exploiter des ressources cloud sans être
liée à un fournisseur public : bases de données, messagerie, stockage objet,
applications et futurs services.

Le produit reprend les **concepts clés d'un cloud public** — tenant, projet
(équivalent subscription), resource group, providers/types de ressources,
catalogue, opérations asynchrones, RBAC, secrets, quotas, verrous, audit,
portail et IaC — avec une expérience de console cloud.

Principes directeurs explicitement demandés :

- **outillage interne 100 % Go** ;
- **philosophie unitaire Linux/Unix** : un seul nœud fait office de cloud
  complet, un état local clair sur disque, des permissions Unix, systemd,
  des sockets locaux, des fichiers de configuration et de données
  explicites, pas de grappe distribuée ni d'orchestrateur lourd en v1 ;
- **API centralisée** de provisionnement et de configuration ;
- **identité et permissions centralisées** ;
- **portail** pour créer, configurer et gérer les ressources comme dans une
  console cloud ;
- **tout gérer avec OpenTofu** via un **provider custom** ;
- aucune attache à une brique particulière (Quadlet, Kubernetes, etc.) :
  le modèle et l'API sont indépendants du driver d'exécution.

Le dépôt `arp-homelab` existant reste la référence du homelab actuel ; le
nouveau produit vit dans un projet dédié `cloud/` (réutilisant les hooks,
la CI et les acquis de sécurité/design du portail existant), sans réécrire
l'ancien déploiement.

## 2. Objectifs

- **Control plane API-first** : API REST/OpenAPI centrale, source de vérité
  du désiré, modèle déclaratif typé, opérations asynchrones, idempotence,
  concurrence optimiste, audit.
- **Concepts cloud complets** pour un mini-cloud :
  - Tenant (organisation), Project (subscription), Resource Group, Resource ;
  - Provider, ResourceType, Version, Plan/SKU, Location ;
  - Operation (long-running), Actions (`backup`, `rotate-secret`, `restart`…),
    Tags, Resource Locks, Resource Health/Conditions ;
  - RBAC à portée hiérarchique, Principals (utilisateurs, groupes, service
    principals), jetons d'API, Audit/Activity Log, Quotas/Usage ;
  - Secrets centralisés, sorties de connexion, révélation/rotation auditées ;
  - Catalogue de services (marketplace) avec schémas de configuration.
- **Identité/permissions centralisées** : OIDC pour les utilisateurs,
  service principals + jetons pour l'automatisation, RBAC dans le control
  plane, filtrage systématique par tenant/projet.
- **Exécution réconciliée sur un nœud Linux** : contrôleurs qui convergent
  l'état observé vers l'état désiré, driver local basé sur les primitives
  Linux/Unix, driver interchangeable pour un futur mode cluster.
- **Portail web cloud** : navigation Tenant > Project > Resource Group >
  Resource, marketplace, assistants de création générés depuis les schémas,
  exploitation, logs, secrets, RBAC, quotas, audit, thème clair/sombre.
- **OpenTofu custom provider** : créer, lire, modifier, importer et détruire
  projets, resource groups, ressources et assignments RBAC via l'API.
- **Extensibilité** : ajouter un nouveau type de ressource (DB, messaging,
  storage, app…) sans modifier le modèle central, le portail ou le provider
  générique.
- **Managed System Identity (MSI)** : identité système attachée à une ressource
  (`managed_identity`), sans secret utilisateur, token court via endpoint
  d'attestation local, assignable au RBAC et supprimée avec la ressource ;
  modèle cohérent avec les identités managées des clouds publics.
- **MiniCloud KeyVault** : coffre natif du control plane (AES-GCM, versions,
  rotation, reveal audité) comme première verticale de service managé.
- **Installation générique** : serveur Linux systemd, domaines et IdP
  configurables, premier démarrage guidé, sans référence à un domaine ou une
  organisation particulière.

## 3. Non-objectifs et anti-objectifs

**Non-objectifs v1**

- Cluster multi-nœuds, haute disponibilité du control plane, consensus
  distribué, multi-région, SLA.
- Compatibilité avec les API ou formats propriétaires d'autres fournisseurs cloud.
- Facturation/paiement ; les plans exposent des limites et des quotas, pas
  de coûts réels.
- Machines virtuelles complètes, Kubernetes-as-a-Service multi-tenant,
  réseau virtuel utilisateur complet.
- Marketplace tiers dynamique ou plugins non maîtrisés.
- Migration automatique du homelab existant ; il pourra devenir un client
  ou un blueprint d'exemple plus tard.
- GraphQL en v1 : REST/OpenAPI est le contrat unique ; le portail consomme
  l'API REST.

**Anti-objectifs**

- Secrets réels dans Git, journaux ou réponses non autorisées.
- Contournement du RBAC par le portail, le CLI ou le provider OpenTofu :
  tous passent par les mêmes contrôles.
- Couplage du modèle de domaine à un orchestrateur ou à un service précis.
- Provisionnement synchrone bloquant l'API ou opérations non auditables.
- Ajouter un cluster Kubernetes/k3s ou une base externe pour un déploiement
  mono-nœud simple.

## 4. Contraintes

- **Outillage interne 100 % Go** : API, contrôleurs, moteur de
  réconciliation, providers, bootstrap, CLI `cloudctl`, proxy/TLS, provider
  OpenTofu, migrations, tests et scripts métier. Pas de Python/Node au
  runtime. La CI et les migrations sont en Go.
- **Philosophie unitaire Linux/Unix** :
  - un seul nœud = une unité de déploiement complète ;
  - état local dans `/var/lib/minicloud/` (ou équivalent rootless) :
    base SQLite (WAL), clé de chiffrement, répertoires de ressources,
    sauvegardes ; permissions `0700`/`0600` ;
  - un daemon unique `cloudd` (API + portail embarqué + contrôleur +
    ingress/TLS) intégré à systemd, plus `cloudctl` et le provider OpenTofu ;
  - primitives Linux : systemd, cgroups v2, namespaces, runtime OCI
    (`crun`/`runc`), sockets Unix, signaux, fichiers de config ;
  - pas de dépendance à etcd/Kubernetes/Podman daemon/Serf en v1 ;
- **Privilèges et isolation** : `cloudd` tourne comme service système
  systemd (root) pour gérer les ports 80/443, cgroups, namespaces et unités
  systemd ; chaque ressource s'exécute sous un UID système dédié non-root,
  dans sa propre unité et son slice cgroup, avec user namespace/namespaces
  Linux quand disponibles. Une installation 100 % rootless pourra être un
  mode ultérieur, mais n'est pas le modèle de sécurité v1.
- **Identité des objets** : chaque entité possède un identifiant opaque
  immuable (`uid` **UUIDv7 RFC 9562** pur (sans préfixe)) et un chemin canonique lisible
  `tenant/projet/resourceGroup/type/nom` ; les noms ne sont uniques que dans
  leur parent. Deux tenants peuvent donc avoir un projet `prod` ; le chemin
  API et l'import OpenTofu sont toujours scopés par le tenant.
- **Tout est configurable via l'API et le portail, sans exception** :
  domaines, TLS/ACME, OIDC/IdP, mappings de rôles, providers et leurs
  paramètres (images, versions, plans, limites, ports, stockage, réseau),
  quotas par défaut, rétention, sauvegardes et destination, notifications,
  politiques de sécurité/session, ingress, journalisation, etc. sont des
  ressources de configuration versionnées en base, exposées par l'API et
  éditables dans le portail, validées, auditées et appliquées par opération.
  Seuls les paramètres de démarrage minimaux (adresse d'écoute, répertoire
  d'état, source de la clé maître) restent locaux au bootstrap ; après le
  premier démarrage, tout passe par l'API/le portail (assistant de premier
  démarrage sur l'API locale).
- **API générique, indépendante d'un outil** : le contrat REST/OpenAPI est
  un modèle cloud générique (tenants, projets, resource groups, ressources,
  opérations, RBAC, configuration), sans endpoint ni concept propre à
  OpenTofu, Kubernetes, systemd, OCI ou à un provider particulier. Le
  provider OpenTofu, `cloudctl`, le portail et tout futur client sont des
  clients ordinaires de la même API, avec les mêmes contrôles RBAC/audit ;
  aucun client ne dispose d'un chemin privilégié ou d'un format spécial.
- **Portail** : SvelteKit + Svelte 5 + TypeScript + Tailwind, compilé en
  statique et embarqué dans le binaire Go `cloudd`. Node uniquement au
  build ; choix déjà retenu pour le portail.
- **Base du control plane** : SQLite embarqué en pur Go
  (`modernc.org/sqlite`, WAL, ORM Ent typé et schémas Go). Un mode externe
  PostgreSQL pourra être ajouté plus tard sans changer le domaine.
- **Identité** : OIDC externe configurable ; profil IdP embarqué optionnel
  pour installation clé en main. Service principals et jetons gérés par le
  control plane pour ne dépendre d'aucune fonctionnalité IdP propriétaire.
- **Sécurité** : TLS partout, secrets chiffrés au repos, jetons hachés,
  isolation système (utilisateurs/namespaces/cgroups), principe du moindre
  privilège, audit append-only, aucune divulgation de secret dans les logs.
- **Cible matérielle** : Linux systemd, x86_64/arm64, à partir de 2 vCPU /
  4 Go de RAM (N100 15 Go très confortable) ; mono-nœud.
- **Développement** : dépôt unique `cloud/` avec modules Go ; CI
  locale/pre-push et scan anti-secrets conservés.

## 5. Approches considérées et choix

1. **Étendre le homelab Quadlet avec un catalogue modulaire**
   - Simple et léger, réutilise l'existant.
   - Refusé comme cible : pas de vrai control plane, pas de réconciliation
     multi-tenant, pas de scheduler ni de modèle cloud.

2. **Control plane + Kubernetes/k3s**
   - Fournit réconciliation, RBAC, stockage et écosystème, mais ajoute un
     cluster, des dépendances lourdes et une complexité disproportionnée
     pour un mini-cloud mono-nœud.
   - Non retenu en v1 ; pourra devenir un driver d'exécution futur derrière
     la même API.

3. **Control plane unitaire API-first + driver Linux/Unix local (choisi)**
   - Un binaire Go `cloudd` et un état local SQLite ; exécution des
     ressources via les primitives Linux et un runtime OCI sans orchestrateur.
   - Modèle, API, portail et provider OpenTofu strictement agnostiques du
     driver : un futur driver `k8s`/cluster reste possible.
   - Colle à la demande : mini-cloud générique, simple à installer, tout en
     Go, comportement prévisible façon système Unix.

**Décisions associées**

- REST/OpenAPI unique ; pas de GraphQL v1.
- **Ingress et TLS intégrés à `cloudd`** (reverse proxy Go + ACME/Let's
  Encrypt ou certificats fournis) pour le portail et les ressources HTTP(S)
  exposées ; pas de Caddy/Traefik/cert-manager requis en v1.
- **Pas de k3s, pas de PostgreSQL externe, pas de daemon conteneur externe**
  pour le socle : OCI via `crun`/`runc` piloté par le driver Go ; images
  tirées/décompressées en Go.
- OIDC et tous les réglages sont configurés via l'API/le portail ; IdP
  embarqué optionnel pour une installation autonome.

## 6. Concepts clés et modèle de domaine

| Concept cloud | Modèle Mini Cloud | Rôle |
|---|---|---|
| Tenant | `Tenant` | Frontière d'organisation et d'identité ; possède les projets |
| Subscription | `Project` | Frontière de quotas, facturation/usage et RBAC principal |
| Resource Group | `ResourceGroup` | Conteneur de cycle de vie et de permissions des ressources |
| Resource Provider | `Provider` | Fournisseur logique (`db`, `messaging`, `storage`, `apps`…) |
| Resource Type | `ResourceType` | Type versionné avec schéma JSON, plans, sorties, actions |
| Resource | `Resource` | Instance concrète d'un type dans un resource group |
| Region | `Location` | `local` par défaut ; extensible multi-sites plus tard |
| SKU / Plan | `Plan` | Taille, limites CPU/RAM/stockage, options, quota |
| Operation | `Operation` | Job long-running de création/mise à jour/suppression/action |
| Resource Lock | `ResourceLock` | `CanNotDelete` / `ReadOnly` |
| Tag | `tags` | Métadonnées clé/valeur filtrables |
| RBAC | `RoleDefinition`, `RoleAssignment` | Permissions par scope hiérarchique |
| Principal | `User`, `Group`, `ServicePrincipal` | Utilisateur OIDC, groupe, identité machine |
| Secret / Output | `Secret`, `outputs.secretRefs` | Credentials et chaînes de connexion protégés |
| Quota / Usage | `Quota`, `Usage` | Limites par projet et consommation observée |
| Activity Log | `AuditEvent` | Traçabilité append-only des actions |

**Hiérarchie** : `Tenant → Project → ResourceGroup → Resource`.
Les scopes RBAC sont tous les niveaux, avec héritage descendant.

**Ressource (forme API)** :

```json
{
  "uid": "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d",
  "id": "acme/prod/data/db/postgresql/orders",
  "name": "orders",
  "type": "db/postgresql",
  "apiVersion": "v1",
  "tenant": "acme",
  "project": "prod",
  "resourceGroup": "data",
  "location": "local",
  "plan": "small",
  "tags": {"env": "prod"},
  "spec": {
    "version": "17",
    "storageGb": 20,
    "backups": {"enabled": true, "retentionDays": 7},
    "exposure": "internal"
  },
  "status": {
    "provisioningState": "Succeeded",
    "observedGeneration": 3,
    "conditions": [{"type": "Ready", "status": "True"}],
    "health": "Healthy",
    "usage": {"cpuMillicores": 250, "memoryMb": 512, "storageGb": 20}
  },
  "outputs": {
    "host": "127.0.0.1",
    "port": 15432,
    "database": "orders",
    "username": "app"
  },
  "secretRefs": {
    "password": "secret://orders/password",
    "connectionString": "secret://orders/connection-string"
  },
  "etag": "3",
  "createdAt": "2026-12-21T10:00:00Z",
  "updatedAt": "2026-12-21T10:05:00Z"
}
```

**ResourceType / catalogue** : chaque type expose `provider`, `kind`,
`versions`, `specSchema` (JSON Schema), `plans` (limites et paramètres par
plan), `outputsSchema`, `secretNames`, `actions` (`backup`, `restore`,
`rotate-secret`, `restart`…), `capabilities` (`tls`, `backup`, `exposure`,
`metrics`, `logs`) et `documentation`. Le portail génère ses formulaires à
partir de ce contrat.

## 7. Architecture

```text
                        ┌──────────────────────────────┐
  Utilisateurs ────────▶│ Portail SvelteKit embarqué   │
  (OIDC)                └──────────────┬───────────────┘
                                       │ REST /api/v1 + session/CSRF
  OpenTofu / CLI ──────▶ ┌─────────────▼───────────────┐
  (service principal)    │  cloudd (Go, systemd)       │
                         │  API · RBAC · quotas · audit│
                         │  portail · ingress/TLS ACME │
                         │  controller · reconcilers   │
                         └──────┬───────────────┬──────┘
                                │               │
                  SQLite WAL + secrets.key   OCI runtime + systemd slices
                  /var/lib/minicloud/         (crun/runc, cgroups, netns)
                                │               │
                         ┌──────▼──────┐  ┌─────▼───────────────────┐
                         │ état local  │  │ ressources : Postgres,  │
                         │ backups     │  │ Redis, MQTT, S3, apps…  │
                         └─────────────┘  └─────────────────────────┘
```

**Composants et arborescence Go proposée** :

```text
cloud/
  cmd/
    cloudd/               # daemon unique : API, portail, controller, ingress
    cloudctl/             # bootstrap, admin, CLI, migrations, backup/restore
  internal/
    domain/               # entités, états, invariants
    store/                # SQLite pur Go, ORM Ent typé (schémas Go)
    api/                  # handlers OpenAPI, validation, filtres
    auth/                 # OIDC, service principals, tokens, sessions
    rbac/                 # rôles, scopes, évaluateur, tests
    secrets/              # chiffrement AES-GCM, versions, rotation
    catalog/              # providers/types/plans/schémas
    operations/           # files, idempotence, LRO, retries
    reconcile/            # boucle désiré/observé, drift, finalizers
    runtime/              # interface Runtime + driver unix/oci
    runtime/oci/          # spec OCI, crun/runc, images, cgroups, netns
    ingress/              # reverse proxy Go, ACME/TLS, routage ressources
    providers/
      postgresql/ redis/ mqtt/ s3/
    quota/ audit/         # quotas/usage, activity log
    settings/             # réglages versionnés, schémas, validation, rollback
    fs/                   # arborescence /var/lib/minicloud, permissions
  portal/                 # SvelteKit statique embarqué (build-time Node)
  provider-opentofu/      # module Go, Terraform Plugin Framework
  deploy/                 # unité systemd, templates, manifests
  docs/
```

**Principes Unix** : un état lisible sur disque, des fichiers de config et de
secrets aux permissions strictes, des sockets Unix pour le contrôle local,
des processus supervisés par systemd, des signaux propres (SIGTERM =
arrêt gracieux), des logs JSON + journald, des sauvegardes par fichiers et
SQLite online backup. L'API ne bloque jamais sur une opération longue :
elle persiste l'intention, crée une `Operation` et retourne `202 Accepted`
avec `Location`. Le contrôleur est le seul à modifier l'état observé.

## 8. API centralisée

### Conventions

- Base `/api/v1`, JSON, OpenAPI 3.1 généré (Huma v2 ou équivalent Go).
- Erreurs normalisées : `{"error":{"code","message","fields","requestId"}}`.
- `PUT` déclaratif et idempotent pour créer/remplacer le désiré ; `PATCH`
  pour tags/spec partielle ; `DELETE` idempotent ; `ETag`/`If-Match` pour la
  concurrence optimiste.
- Mutation async : `202` + `Location: /api/v1/operations/{id}` ; `GET`
  ressource expose `status.provisioningState` ; `Retry-After` supporté.
- `Idempotency-Key` accepté sur les mutations.
- Pagination `limit`/`cursor` ; filtres `type`, `tag`, `health`.
- Les chemins canoniques sont scopés par le tenant ; les noms sont uniques
  dans leur parent, les `uid` opaques sont acceptés en import/CLI.
- Toutes les réponses sont filtrées par les permissions du principal.
- **Configuration de la plateforme** : sections versionnées avec le même
  modèle (`ETag`/`If-Match`, validation JSON Schema, dry-run, opération,
  audit) ; les secrets sont en écriture seule et ne sont jamais relus.
- **API auto-descriptive** : `/api/v1/catalog` et `/api/v1/settings/schema`
  exposent les schémas JSON des types et réglages ; aucun client n'a besoin
  d'une connaissance figée de la plateforme.

### Endpoints principaux

```text
GET    /api/v1/me                         # identité, tenant(s), permissions, CSRF
GET    /api/v1/catalog                    # providers/types/plans utilisables
GET    /api/v1/providers/{provider}/types/{type}
GET    /api/v1/settings                   # sections de configuration + schémas
GET/PUT/PATCH /api/v1/settings/{section}  # ex. identity, tls, ingress, backup, retention, quotas, notifications, runtime
POST   /api/v1/settings/{section}/plan    # dry-run / validation avant application
GET/PUT/PATCH /api/v1/providers/{provider}/config
GET/PUT/PATCH /api/v1/providers/{provider}/types/{type}/plans/{plan}

GET    /api/v1/tenants
GET    /api/v1/tenants/{tenant}/projects
POST   /api/v1/tenants/{tenant}/projects
GET/PATCH/DELETE /api/v1/tenants/{tenant}/projects/{project}

GET    /api/v1/tenants/{tenant}/projects/{project}/resourceGroups
PUT    /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}
GET/PATCH/DELETE /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}

GET    /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/resources
PUT    /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}
GET/PATCH/DELETE .../providers/{provider}/{type}/{name}
POST   .../providers/{provider}/{type}/{name}/actions/{action}
GET    .../providers/{provider}/{type}/{name}/logs
POST   .../providers/{provider}/{type}/{name}/secrets/{secret}/reveal
POST   .../providers/{provider}/{type}/{name}/secrets/{secret}/rotate
PUT/DELETE .../locks/{lockName}
POST   .../plan                         # dry-run : diff, remplacement requis, quota

GET    /api/v1/operations/{id}
GET    /api/v1/tenants/{tenant}/projects/{project}/operations

GET/POST/DELETE /api/v1/.../roleAssignments
GET    /api/v1/roles
GET/POST/PATCH/DELETE /api/v1/tenants/{tenant}/servicePrincipals
POST   /api/v1/tenants/{tenant}/servicePrincipals/{id}/tokens
POST   /api/v1/tenants/{tenant}/members          # provisioning/invitation explicite
POST   /api/v1/auth/token               # client_id/client_secret -> bearer court
GET    /api/v1/tenants/{tenant}/projects/{project}/quotas
GET    /api/v1/tenants/{tenant}/projects/{project}/usage
GET    /api/v1/tenants/{tenant}/projects/{project}/audit
```

Actions et secrets sont soumis aux permissions spécifiques et toujours
audités. Un secret n'est jamais inclus dans une liste, un log ou un audit ;
seul l'endpoint `reveal` autorisé le retourne.

## 9. Identité, permissions et multi-tenant

### Utilisateurs et appartenance aux tenants

- **Un issuer OIDC par déploiement** (configurable) ; le multi-IdP par
  tenant n'est pas au périmètre v1.
- OIDC Authorization Code + PKCE pour le portail (session HttpOnly, CSRF,
  CSP stricte, cookies sécurisés).
- Validation des jetons OIDC (issuer, audience, JWKS, expiry) pour les appels
  API bearer ; mapping `sub`/`email`/`groups` vers les principals.
- À la première connexion OIDC valide, l'utilisateur est provisionné dans le
  répertoire local du control plane (`User`), sans auto-appartenance à un
  tenant. L'appartenance et le rôle sont explicites : un `Owner` ajoute un
  membre par API/portail (email ou subject OIDC), ou des groupes OIDC sont
  mappés vers des assignments de rôle. Pas de synchronisation d'annuaire en
  v1 ; invitations/ajout admin via `/tenants/{tenant}/members` et
  `roleAssignments`.
- Annuaire/IdP externe configurable ; profil IdP embarqué optionnel pour une
  installation autonome (utilisateurs et groupes lus depuis les claims).

### Service principals et automatisation

- `ServicePrincipal` par tenant : `client_id`, secret généré affiché une
  seule fois, hash stocké ; échange `client_id`/`client_secret` contre un
  jeton bearer court (ou jeton d'API scopé avec expiration/rotation).
- Révocation immédiate, rotation, dernier usage, audit.
- Le provider OpenTofu et `cloudctl` utilisent ces credentials.

### RBAC

- Rôles intégrés v1 : `Owner`, `Contributor`, `Operator`, `Reader`.
- Permissions par action (`resources/read`, `resources/write`,
  `resources/delete`, `resources/action`, `secrets/reveal`,
  `locks/manage`, `rbac/manage`, `audit/read`, `projects/manage`,
  `serviceprincipals/manage`, `quotas/read`, `settings/read`,
  `settings/manage`, `providers/manage`, `backups/manage`). Les réglages
  plateforme sont réservés aux rôles de scope tenant (`Owner` par défaut).
- `RoleAssignment` : principal + rôle + scope (`tenant`, `project`,
  `resourceGroup`, `resource`), héritage descendant, deny by default.
- Évaluation centralisée dans le control plane ; le portail n'a aucun
  privilège propre.

### Isolation locale

- Base : toutes les requêtes sont scopées par tenant/projet, tests dédiés
  cross-tenant.
- Runtime : répertoire dédié par ressource/projet (`0700`), UID système
  dédié non-root par ressource, user namespace et namespaces réseau quand
  supportés, unité systemd et slice cgroup v2 avec limites CPU/RAM,
  répertoires de données séparés et allocation de ports internes ; secrets
  dans des fichiers `0600` ou variables d'environnement éphémères, jamais
  dans les logs.
- Quotas : **réservation dure à l'admission** pour les ressources
  dénombrables et les capacités déclarées (nombre de ressources, CPU/RAM
  via cgroups v2, stockage alloué comptabilisé par ressource). L'usage
  disque **réel** au-delà du volume réservé est surveillé et signalé ; une
  enforcement par project quotas filesystem est activée si le système de
  fichiers le supporte (vérifié au bootstrap), sinon le stockage alloué est
  la limite contractuelle. Une baisse de quota sous l'usage courant est
  refusée à l'admission ou laisse les ressources existantes en état
  `Degraded` sans suppression automatique.

## 10. Réconciliation, secrets et driver d'exécution

### Cycle de vie, mises à jour et persistance

1. L'API valide la requête (schéma JSON, plan, quota, permissions, verrous)
   et persiste le désiré + une `Operation` liée à une génération.
2. Le contrôleur réclame l'opération, appelle le provider, qui produit des
   primitives runtime ; l'état observé/conditions/usage/sorties sont mis à
   jour uniquement si la génération correspond encore.
3. **Politique de mise à jour** : chaque `ResourceType` déclare pour chaque
   champ/transition de plan une politique `inPlace`, `restart` (rolling ou
   court) ou `replace` ; le provider expose `PlanUpdate(current, desired)`
   utilisé par `POST .../plan`, le portail et le provider OpenTofu. Un
   remplacement (`replace`) exige une confirmation explicite
   (`?replace=true`/`Replace: true` ou `RequiresReplace` OpenTofu), sauvegarde
   les données si le type le supporte, puis crée/détruit selon la stratégie
   déclarée. Un changement de plan/version sans politique compatible est
   refusé ou passe par `replace`.
4. **Désiré modifié pendant une opération** : la nouvelle génération est
   persistée ; l'opération en cours termine sur sa génération (sans écraser
   l'état désiré), puis une nouvelle opération est planifiée pour la dernière
   génération. Les opérations obsolètes sont annulées/coalescées selon le
   type ; une suppression en attente bloque les mises à jour suivantes.
5. En cas d'échec : retries avec backoff, condition `Degraded`/`Failed`,
   opération en erreur lisible, pas de perte du désiré.
6. Drift : boucle périodique `Observe` compare runtime et désiré, signale/
   réconcilie les écarts ; suppression avec finalizers et politique de
   rétention des données (par défaut supprimer après confirmation).
7. **Persistance des workloads** : chaque ressource a une unité systemd
   persistante (générée sous `/etc/systemd/system/minicloud-*.service` avec
   slice dédiée) et démarre au boot indépendamment de `cloudd`. Un
   redémarrage/mise à jour de `cloudd` ne coupe pas les bases, brokers ni
   volumes ; `cloudd` réconcilie l'état au redémarrage.
8. Actions : opérations dédiées (`backup`, `restore`, `rotate-secret`,
   `restart`, `start`/`stop` pour les types qui les supportent).

### Interface runtime

```go
type Runtime interface {
    Ensure(ctx context.Context, desired ResourceSpec) (ObservedState, error)
    Observe(ctx context.Context, ref ResourceRef) (ObservedState, error)
    Delete(ctx context.Context, ref ResourceRef, opts DeleteOptions) error
    Action(ctx context.Context, ref ResourceRef, action Action, params map[string]any) (ActionResult, error)
    Logs(ctx context.Context, ref ResourceRef, opts LogOptions) (LogPage, error)
}
```

- **Driver `unix` v1** : génère une spec OCI et lance les workloads via
  `crun`/`runc` sous un scope systemd/cgroup dédié ; images OCI tirées et
  décompressées en Go (`go-containerregistry` ou équivalent) ; volumes et
  config dans `/var/lib/minicloud/resources/<id>/` ; réseau local par
  namespaces/veth ou ports loopback dédiés avec allocation dynamique ;
  redémarrage/healthchecks pilotés par `cloudd` + systemd.
- **Exposition** : `internal` par défaut (loopback/port interne ou socket) ;
  `public` pour HTTP(S) via l'ingress Go intégré (ACME ou certificat fourni) ;
  ports TCP dédiés optionnels pour MQTT/S3/DB avec TLS géré par la
  plateforme. Aucun reverse proxy externe obligatoire.
- **Extensibilité** : un nouveau provider Go implémente le contrat
  `ResourceType` + reconciler ; le type apparaît automatiquement dans
  `/catalog`, le portail et le provider OpenTofu générique. Un driver
  `k8s`/cluster pourra être ajouté plus tard derrière `Runtime`.

### Secrets

- Master key fournie au bootstrap (fichier `0600` ou secret système, jamais
  en Git) ; chiffrement AES-256-GCM en base avec versionnage et rotation.
- Secrets matérialisés uniquement dans le répertoire/processus cible ;
  références `secret://...` dans les sorties ; `reveal` exige
  `secrets/reveal` et est audité sans valeur.
- Aucun secret dans les réponses list/get, logs, événements ou traces.

### Backups et exploitation

- `cloudctl backup` produit une **archive chiffrée autonome** (format
  standard type `age`, chiffrement en Go) contenant : backup SQLite online,
  manifestes, données/volumes des ressources et clé maître **emballée par
  une clé de sauvegarde externe** (fichier/identité `age` ou clé fournie
  via variable d'environnement, jamais stockée dans la même archive). La
  clé de sauvegarde est conservée séparément par l'exploitant.
- Destination : fichier local ou S3 (credentials S3 fournis par
  configuration/environnement au CLI, pas dans la base de contrôle) ;
  checksums et vérification d'intégrité.
- Restauration : `cloudctl restore` restaure l'état complet, avec option de
  restauration sélective d'une ressource ; procédure testée sur installation
  neuve, restauration du control DB, des unités et des volumes.
- Santé : `/healthz`, `/readyz`, métriques Prometheus, logs structurés JSON
  + journald, audit append-only ; alertes minimales sur opérations en échec
  et ressources unhealthy.

## 11. Catalogue initial de services

V1 démontre plusieurs catégories avec des providers Go réels, chacun avec
schéma, plans, sorties, secrets, actions, health et logs :

| Provider/type | Plans (indicatif) | Fonctionnalités v1 | Actions |
|---|---|---|---|
| `db/postgresql` | small/medium/large | version, stockage, mot de passe généré, sauvegarde, endpoint interne/TLS | backup, restore, rotate-secret, restart |
| `db/redis` | small/medium | cache clé/valeur persistant optionnel, mot de passe, endpoint interne | flush, rotate-secret, restart |
| `messaging/mqtt` | small/medium | broker MQTT/TLS, utilisateurs/mots de passe générés, endpoint interne/public optionnel | rotate-secret, restart |
| `storage/s3` | small/medium | bucket S3-compatible, credentials applicatifs, quota de stockage, endpoint interne/TLS | rotate-secret |

Extensions prévues par le même contrat : MySQL/MariaDB, RabbitMQ/NATS,
applications conteneurisées/static sites, bases managées avec réplication
ultérieure. Les images, versions, plans, limites, ports, stockage et
paramètres réseau par défaut de chaque provider sont des réglages exposés
par l'API/le portail (valeurs par défaut intégrées au provider, modifiables
et auditées) ; les choix initiaux (PostgreSQL officiel, Redis/Valkey,
Mosquitto ou EMQX, MinIO/Silo) ne sont que des valeurs par défaut.

## 12. Portail cloud

- **Navigation** : sélecteur Tenant/Project, breadcrumb
  `Projet > Resource Group > Ressource`, recherche globale, centre
  d'opérations/notifications.
- **Pages** :
  - Vue d'ensemble : santé, ressources par type, quotas/usage, opérations
    récentes, alertes ;
  - Marketplace : catégories DB, Messaging, Storage, Apps ; fiches types,
    plans, capacités, schéma de configuration ;
  - Création : assistant multi-étapes généré depuis `specSchema` + choix du
    plan + estimation quota + options réseau/TLS/tags ; validation live ;
  - Resource Group : cycle de vie, ressources, RBAC, verrous ;
  - Ressource : vue générale (état, conditions, plan, tags), configuration
    (édition spec), connexions/secrets (révéler/rotation), logs/métriques,
    opérations, actions, RBAC, verrou, suppression avec confirmation ;
  - Identité & accès : rôles, assignments, service principals, jetons ;
  - Réglages de la plateforme : identité/OIDC, domaines/TLS/ACME, ingress,
    providers/types/plans, quotas par défaut, rétention/suppression,
    sauvegardes et destinations, notifications, politiques de sécurité,
    journalisation, mises à jour — formulaires générés depuis les schémas
    API, prévisualisation/validation, confirmation, secrets en écriture
    seule et historique d'audit ;
  - Audit/Activity Log et quotas/usage.
- **UX** : composants réutilisés du portail existant (SvelteKit 5,
  TypeScript, Tailwind), formulaires dynamiques accessibles, états
  chargement/erreur/vide, responsif, thèmes clair/sombre, captures dans la
  doc. Le SPA est compilé et embarqué dans `cloudd`.

## 13. Provider OpenTofu custom

- Module Go séparé `provider-opentofu/` basé sur Terraform Plugin Framework.
- Configuration provider : `endpoint`, `client_id`, `client_secret` (ou
  `token`), éventuellement `tenant`/`project` par défaut.
- Ressources typées v1 : `minicloud_project`, `minicloud_resource_group`,
  `minicloud_postgresql`, `minicloud_redis`, `minicloud_mqtt`,
  `minicloud_s3`, `minicloud_role_assignment`, `minicloud_service_principal`.
- **Types futurs/génériques** : le schéma d'un provider OpenTofu étant
  statique, `minicloud_resource` expose un contrat fixe (`provider`, `type`,
  `name`, `project`, `resource_group`, `plan`, `spec` sous forme de chaîne
  JSON/HCL `jsonencode(...)`, `tags`, `etag`, sorties et secrets) et appelle
  l'API générique. Le catalogue/API/portail découvrent les nouveaux types
  automatiquement ; des ressources typées supplémentaires peuvent être
  générées par codegen (schéma OpenAPI/JSON Schema → HCL) mais ne sont pas
  requises pour qu'un type soit gérable.
- Data sources : `minicloud_catalog`, `minicloud_resource`,
  `minicloud_project`, `minicloud_roles`.
- Comportements : CRUD idempotents, `Import` par ID, lecture d'état/drift,
  attente des opérations longues avec timeouts, gestion des `secretRefs`
  sensibles, erreurs API exploitables.
- Tests d'acceptance contre un control plane de test + exemples `.tf`
  (créer projet/RG, déployer DB + MQTT + S3, exposer sorties, détruire) et
  documentation générée. Distribution locale/registry OpenTofu documentée.
- Bootstrap initial (créer le premier tenant/admin) se fait par
  `cloudctl bootstrap` ; ensuite tout est gérable par API/OpenTofu.

## 14. Installation, exploitation et sécurité

- `cloudctl bootstrap` (Go) : détecte Linux/systemd, vérifie ou installe le
  runtime OCI (`crun`/`runc`), vérifie les prérequis cgroups v2/user
  namespaces et le support éventuel de project quotas filesystem, crée
  l'arborescence `/var/lib/minicloud` (`0700`) et le répertoire systemd des
  unités de ressources, génère la clé de chiffrement (`0600`), installe
  l'unité système `minicloud.service` (exécution root, durcie), démarre
  `cloudd` avec les seuls paramètres de démarrage locaux (écoute, état, clé
  maître). Le premier démarrage expose un assistant local sur l'API/le
  portail pour créer le tenant/admin initial et configurer le domaine, TLS,
  OIDC/IdP, providers, backups et quotas ; **tous les réglages ultérieurs
  sont faits via l'API ou le portail**, sans édition de fichiers ni
  commande spécifique. Aucun script métier Python ; un wrapper shell minimal
  peut télécharger/exécuter `cloudctl`.
- Configuration universelle via API/portail : chaque section (`identity`,
  `tls`, `ingress`, `backup`, `retention`, `quotas`, `notifications`,
  `security`, `runtime`, providers/types/plans) est versionnée en base,
  validée par schéma, prévisualisable (`plan`), auditée et appliquée par
  opération ; les changements sensibles (domaine/TLS/OIDC) sont appliqués
  avec vérification de santé et conservation de l'ancienne configuration en
  cas d'échec. Les secrets sont en écriture seule.
- Mises à jour : migrations Go forward, redémarrage gracieux systemd,
  compatibilité N-1 du modèle, `cloudctl backup` avant upgrade ; la
  fréquence/canal de mise à jour et les sauvegardes planifiées sont des
  réglages API/portail.
- Sécurité : tests d'isolation cross-tenant, RBAC matrix, fuzzing/validation
  des schémas, rate limiting/quotas API, protection CSRF/sessions OIDC,
  scopes de jetons, chiffrement des secrets, audit, scan anti-secrets CI.

## 15. Tests et critères d'acceptation

- **Domaine/API** : validation schémas/plans/quotas, ETags, idempotence,
  opérations async, erreurs normalisées, OpenAPI contract tests.
- **Identité/RBAC** : OIDC, service principals, expiration/révocation,
  isolation tenant/projet, matrice rôle × endpoint.
- **Réconciliation** : tests avec fake runtime + e2e sur conteneurs/processus
  réels ; création, update, drift, suppression, actions, échecs/retries,
  reprise après crash.
- **Providers** : au moins PostgreSQL, Redis, MQTT et S3 créés, connectés
  réellement (smoke tests), mis à jour et détruits.
- **Portail** : Vitest + Playwright/e2e, captures de toutes les pages,
  parcours création/configuration/suppression, RBAC viewer/admin.
- **OpenTofu** : acceptance `apply`/`plan`/`refresh`/`import`/`destroy`,
  drift, authentification service principal, exemples exécutés.
- **Sécurité** : aucun secret dans logs/API non autorisée, cross-tenant
  refusé, verrous respectés, audit complet, permissions Unix vérifiées.
- **Configuration universelle** : chaque réglage listé au §14 est modifiable
  via API et via portail, avec validation/dry-run, audit et persistance ;
  aucun réglage fonctionnel n'exige l'édition d'un fichier ou une commande
  locale.
- **API générique** : tests vérifiant qu'aucune route ni aucun champ public
  n'est spécifique à OpenTofu, Kubernetes, systemd ou un provider ; ajouter
  un type de ressource au catalogue le rend immédiatement visible/gérable
  via l'API générique, le portail et `minicloud_resource`.
- **Critère de démo finale** : sur une installation neuve, `cloudctl
  bootstrap`, configuration initiale via l'assistant API/portail (domaine,
  TLS, OIDC, providers, quotas, backups), création d'un projet et d'un
  resource group via portail/API, déploiement PostgreSQL + MQTT + S3 via
  OpenTofu, connexion et utilisation, attribution d'un rôle Reader à un
  autre utilisateur, révélation/rotation de secret, consultation
  logs/audit, puis `tofu destroy`.

## 16. Découpage proposé

1. **Socle Unix** : domaine, SQLite/migrations, auth OIDC/service principals,
   RBAC, audit, OpenAPI, opérations, quotas, catalog, filesystem
   `/var/lib/minicloud`, `cloudd`/`cloudctl` squelette et unité systemd.
2. **Exécution** : contrôleur/réconcilieur, driver OCI/systemd, ingress/TLS,
   secrets, providers PostgreSQL/Redis/MQTT/S3, tests d'intégration réels.
3. **Portail** : SPA cloud complète, formulaires dynamiques, RBAC,
   secrets/actions, captures et e2e.
4. **OpenTofu** : provider Go, ressources/data sources, import/drift,
   acceptance tests, exemples et distribution.
5. **Industrialisation** : `cloudctl bootstrap` générique, backups/
   restauration, métriques/alertes, documentation, démo de bout en bout.

## 17. Décisions de cadrage issues de la revue builder

- **Privilèges** : `cloudd` root systemd durci, ressources sous UID dédiés
  non-root + cgroups/namespaces ; rootless reporté.
- **Identité** : OIDC unique par déploiement, provisioning automatique de
  l'utilisateur à la première connexion, appartenance à un tenant explicite
  (invitation/ajout admin, mapping groupes OIDC) ; pas de sync annuaire v1.
- **OpenTofu** : ressources typées pour les services v1 + `minicloud_resource`
  générique à `spec` JSON ; les nouveaux types passent par le générique
  (codegen typé optionnel).
- **Mises à jour** : politique `inPlace`/`restart`/`replace` déclarée par
  type, plan dry-run obligatoire pour les remplacements, générations pour
  gérer les changements pendant une opération.
- **Quotas** : réservation dure à l'admission (CPU/RAM/storage alloué),
  enforcement cgroups ; usage disque réel surveillé, project quotas si
  supportés.
- **Persistance** : unités systemd persistantes par ressource, indépendantes
  du cycle de vie de `cloudd`.
- **Identifiants** : `uid` opaques immuables générés en UUIDv7 pur (RFC 9562) + chemins canoniques scopés
  tenant ; noms uniques dans leur parent.
- **Backup** : archive chiffrée `age` autonome, clé de sauvegarde externe,
  restauration complète ou sélective.
- **Configuration** : après le bootstrap minimal (écoute/état/clé maître),
  toute la configuration de la plateforme et des providers passe par l'API
  et le portail, jamais par un fichier ou une commande spécifique.
- **API générique** : contrat cloud générique indépendant des outils
  (OpenTofu, runtime, providers) ; tous les clients passent par les mêmes
  routes, le même RBAC et le même audit.

## 18. Ce qui reste au builder au moment du plan

- Nom définitif/branding du produit et chemin de module Go.
- Valeurs par défaut des briques par provider (image/version MQTT,
  implémentation S3, plans) et détail du réseau local/ports/namespaces par
  ressource — toutes surchargeables via l'API/le portail.
- Défauts de rétention/suppression des volumes et de sauvegarde par
  provider (surchargeables via l'API/le portail).
- Premier profil IdP embarqué (Authelia/LLDAP ou autre) fourni par défaut,
  tout le paramétrage OIDC/IdP étant ensuite dans l'API/le portail.
- Stratégie de publication du provider OpenTofu (registry public vs
  distribution locale/entreprise).
