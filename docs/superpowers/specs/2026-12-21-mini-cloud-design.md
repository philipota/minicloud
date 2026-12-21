# Mini Azure — plateforme mini-cloud générique (design)

Date : 2026-12-21
Statut : à approuver

## 1. Intention et pourquoi

Construire un **mini-cloud générique auto-hébergé**, utilisable par toute
personne ou petite équipe qui veut exploiter des ressources cloud sans être
liée à un fournisseur public : bases de données, messagerie, stockage objet,
applications et futurs services.

Le produit reprend les **concepts clés d'Azure** — tenant, projet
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
- **portail** pour créer, configurer et gérer les ressources comme sur
  Azure ;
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
- **Concepts Azure complets** pour un mini-cloud :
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
- **Portail web Azure-like** : navigation Tenant > Project > Resource Group >
  Resource, marketplace, assistants de création générés depuis les schémas,
  exploitation, logs, secrets, RBAC, quotas, audit, thème clair/sombre.
- **OpenTofu custom provider** : créer, lire, modifier, importer et détruire
  projets, resource groups, ressources et assignments RBAC via l'API.
- **Extensibilité** : ajouter un nouveau type de ressource (DB, messaging,
  storage, app…) sans modifier le modèle central, le portail ou le provider
  générique.
- **Installation générique** : serveur Linux systemd, domaines et IdP
  configurables, premier démarrage guidé, sans référence à un domaine ou une
  organisation particulière.

## 3. Non-objectifs et anti-objectifs

**Non-objectifs v1**

- Cluster multi-nœuds, haute disponibilité du control plane, consensus
  distribué, multi-région, SLA.
- Compatibilité API Azure ARM réelle, templates ARM/Bicep.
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
  - état local dans `/var/lib/miniazure/` (ou équivalent rootless) :
    base SQLite (WAL), clé de chiffrement, répertoires de ressources,
    sauvegardes ; permissions `0700`/`0600` ;
  - un daemon unique `cloudd` (API + portail embarqué + contrôleur +
    ingress/TLS) intégré à systemd, plus `cloudctl` et le provider OpenTofu ;
  - primitives Linux : systemd, cgroups v2, namespaces, runtime OCI
    (`crun`/`runc`), sockets Unix, signaux, fichiers de config ;
  - pas de dépendance à etcd/Kubernetes/Podman daemon/Serf en v1.
- **Portail** : SvelteKit + Svelte 5 + TypeScript + Tailwind, compilé en
  statique et embarqué dans le binaire Go `cloudd`. Node uniquement au
  build ; choix déjà retenu pour le portail.
- **Base du control plane** : SQLite embarqué en pur Go
  (`modernc.org/sqlite`, WAL, migrations Go embarquées). Un mode externe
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
     multi-tenant, pas de scheduler ni de modèle Azure-like.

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
- OIDC configurable par configuration/API ; IdP embarqué optionnel pour une
  installation autonome.

## 6. Concepts clés et modèle de domaine

| Concept Azure | Modèle Mini Azure | Rôle |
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
  "id": "proj-prod/rg-data/db/postgresql/orders",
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
                  /var/lib/miniazure/         (crun/runc, cgroups, netns)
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
    store/                # SQLite pur Go, migrations go:embed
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
    fs/                   # arborescence /var/lib/miniazure, permissions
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
- Toutes les réponses sont filtrées par les permissions du principal.

### Endpoints principaux

```text
GET    /api/v1/me                         # identité, tenant(s), permissions, CSRF
GET    /api/v1/catalog                    # providers/types/plans utilisables
GET    /api/v1/providers/{provider}/types/{type}

GET    /api/v1/tenants
GET    /api/v1/tenants/{tenant}/projects
POST   /api/v1/tenants/{tenant}/projects
GET/PATCH/DELETE /api/v1/projects/{project}

GET    /api/v1/projects/{project}/resourceGroups
PUT    /api/v1/projects/{project}/resourceGroups/{group}
GET/PATCH/DELETE /api/v1/projects/{project}/resourceGroups/{group}

GET    /api/v1/projects/{project}/resourceGroups/{group}/resources
PUT    /api/v1/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}
GET/PATCH/DELETE .../providers/{provider}/{type}/{name}
POST   .../providers/{provider}/{type}/{name}/actions/{action}
GET    .../providers/{provider}/{type}/{name}/logs
POST   .../providers/{provider}/{type}/{name}/secrets/{secret}/reveal
POST   .../providers/{provider}/{type}/{name}/secrets/{secret}/rotate
PUT/DELETE .../locks/{lockName}

GET    /api/v1/operations/{id}
GET    /api/v1/projects/{project}/operations

GET/POST/DELETE /api/v1/.../roleAssignments
GET    /api/v1/roles
GET/POST/PATCH/DELETE /api/v1/tenants/{tenant}/servicePrincipals
POST   /api/v1/tenants/{tenant}/servicePrincipals/{id}/tokens
POST   /api/v1/auth/token               # client_id/client_secret -> bearer court
GET    /api/v1/projects/{project}/quotas
GET    /api/v1/projects/{project}/usage
GET    /api/v1/projects/{project}/audit
```

Actions et secrets sont soumis aux permissions spécifiques et toujours
audités. Un secret n'est jamais inclus dans une liste, un log ou un audit ;
seul l'endpoint `reveal` autorisé le retourne.

## 9. Identité, permissions et multi-tenant

### Utilisateurs

- OIDC Authorization Code + PKCE pour le portail (session HttpOnly, CSRF,
  CSP stricte, cookies sécurisés).
- Validation des jetons OIDC (issuer, audience, JWKS, expiry) pour les appels
  API bearer ; mapping `sub`/`email`/`groups` vers les principals.
- Annuaire/IdP externe configurable ; profil IdP embarqué optionnel pour une
  installation autonome.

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
  `serviceprincipals/manage`, `quotas/read`).
- `RoleAssignment` : principal + rôle + scope (`tenant`, `project`,
  `resourceGroup`, `resource`), héritage descendant, deny by default.
- Évaluation centralisée dans le control plane ; le portail n'a aucun
  privilège propre.

### Isolation locale

- Base : toutes les requêtes sont scopées par tenant/projet, tests dédiés
  cross-tenant.
- Runtime : répertoire dédié par ressource/projet (`0700`), utilisateur
  système/unix ou user namespace dédié, slice/systemd scope avec limites
  cgroups v2 (CPU/RAM), répertoires de données séparés, namespaces réseau
  et politiques de ports internes ; secrets dans des fichiers `0600` ou
  variables d'environnement éphémères, jamais dans les logs.
- Quotas : vérifiés à l'admission et au reconcile ; consommation suivie par
  projet/type (cgroups + comptabilité des volumes).

## 10. Réconciliation, secrets et driver d'exécution

### Cycle de vie

1. L'API valide la requête (schéma JSON, plan, quota, permissions, verrous)
   et persiste le désiré + une `Operation`.
2. Le contrôleur réclame l'opération, appelle le provider, qui produit des
   primitives runtime ; l'état observé/conditions/usage/sorties sont mis à
   jour.
3. En cas d'échec : retries avec backoff, condition `Degraded`/`Failed`,
   opération en erreur lisible, pas de perte du désiré.
4. Drift : boucle périodique `Observe` compare runtime et désiré, signale/
   réconcilie les écarts ; suppression avec finalizers et politique de
   rétention des données (par défaut supprimer après confirmation).
5. Actions : opérations dédiées (`backup`, `restore`, `rotate-secret`,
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
  config dans `/var/lib/miniazure/resources/<id>/` ; réseau local par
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

- Sauvegarde de l'état : `cloudctl backup` (SQLite online backup + archive
  des répertoires de données + manifestes + clé de chiffrement exportée de
  façon sécurisée) vers un fichier/dossier ou stockage S3 configuré ;
  restauration `cloudctl restore` testée.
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
ultérieure. Les images et processus exacts sont encapsulés par chaque
provider ; le choix initial (PostgreSQL officiel, Redis/Valkey, Mosquitto
ou EMQX, MinIO/Silo) est un détail d'implémentation à valider par provider.

## 12. Portail Azure-like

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
  - Audit/Activity Log et quotas/usage.
- **UX** : composants réutilisés du portail existant (SvelteKit 5,
  TypeScript, Tailwind), formulaires dynamiques accessibles, états
  chargement/erreur/vide, responsif, thèmes clair/sombre, captures dans la
  doc. Le SPA est compilé et embarqué dans `cloudd`.

## 13. Provider OpenTofu custom

- Module Go séparé `provider-opentofu/` basé sur Terraform Plugin Framework.
- Configuration provider : `endpoint`, `client_id`, `client_secret` (ou
  `token`), éventuellement `tenant`/`project` par défaut.
- Ressources typées v1 : `miniazure_project`, `miniazure_resource_group`,
  `miniazure_postgresql`, `miniazure_redis`, `miniazure_mqtt`,
  `miniazure_s3`, `miniazure_role_assignment`, `miniazure_service_principal`,
  plus un `miniazure_resource` générique pour les types futurs.
- Data sources : `miniazure_catalog`, `miniazure_resource`,
  `miniazure_project`, `miniazure_roles`.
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
  runtime OCI (`crun`/`runc`), crée l'arborescence `/var/lib/miniazure`
  (`0700`), la clé de chiffrement (`0600`), l'unité systemd `miniazure.service`,
  démarre `cloudd`, initialise le premier tenant/admin et affiche l'URL du
  portail. Aucun script métier Python ; un wrapper shell minimal peut
  télécharger/exécuter `cloudctl`.
- Configuration générique : domaine public, email ACME ou certificats
  fournis, issuer OIDC/client, profil IdP embarqué optionnel, stockage,
  limites par défaut.
- Mises à jour : migrations Go forward, redémarrage gracieux systemd,
  compatibilité N-1 du modèle, `cloudctl backup` avant upgrade.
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
- **Critère de démo finale** : sur une installation neuve, `cloudctl
  bootstrap`, création d'un projet et d'un resource group via portail/API,
  déploiement PostgreSQL + MQTT + S3 via OpenTofu, connexion et utilisation,
  attribution d'un rôle Reader à un autre utilisateur, révélation/rotation
  de secret, consultation logs/audit, puis `tofu destroy`.

## 16. Découpage proposé

1. **Socle Unix** : domaine, SQLite/migrations, auth OIDC/service principals,
   RBAC, audit, OpenAPI, opérations, quotas, catalog, filesystem
   `/var/lib/miniazure`, `cloudd`/`cloudctl` squelette et unité systemd.
2. **Exécution** : contrôleur/réconcilieur, driver OCI/systemd, ingress/TLS,
   secrets, providers PostgreSQL/Redis/MQTT/S3, tests d'intégration réels.
3. **Portail** : SPA Azure-like complète, formulaires dynamiques, RBAC,
   secrets/actions, captures et e2e.
4. **OpenTofu** : provider Go, ressources/data sources, import/drift,
   acceptance tests, exemples et distribution.
5. **Industrialisation** : `cloudctl bootstrap` générique, backups/
   restauration, métriques/alertes, documentation, démo de bout en bout.

## 17. Ce qui reste à préciser au moment du plan

- Nom définitif/branding du produit et chemin de module Go.
- Choix exacts des briques par provider (image MQTT, implémentation S3)
  et détail du réseau local/ports/namespaces par ressource — sans impact
  sur le contrat.
- Politique de rétention/suppression des volumes par défaut et détail des
  sauvegardes par provider.
- Périmètre exact du premier profil IdP embarqué (Authelia/LLDAP ou autre)
  et variables de configuration OIDC externe.
- Stratégie de publication du provider OpenTofu (registry public vs
  distribution locale/entreprise).
