# MiniCloud — MiniCloud Git SaaS partagé aligné sur les services partagés

Date : 2026-12-27
Statut : proposé — à approuver

## 1. Intention et pourquoi

MiniCloud propose aujourd'hui Forgejo uniquement en **PaaS dédié** : la ressource
`dev/git` déploie une instance Forgejo par souscription, avec compte admin et source
OIDC déclarés dans la spec. Les services partagés (`chat`, `meet`, `drive`, `vpn`)
suivent une autre voie : instance partagée, comptes automatiques, RBAC dédié,
configuration versionnée, resynchronisation et URLs génériques.

L'objectif est de pouvoir **choisir PaaS ou SaaS pour Git**, sans créer une intégration
Forgejo spéciale dans le control plane. Le mode SaaS doit être **uniforme** avec les
autres services partagés : même contrat d'adaptateur, même cycle de vie des comptes,
mêmes surfaces API/CLI/portail/OpenTofu, même RBAC et même résolution d'URLs. Le mode
PaaS `dev/git` reste inchangé et les deux modes peuvent coexister.

Le SaaS Git est **soft multi-tenant** : une instance Forgejo partagée sert plusieurs
tenants, avec des comptes et des espaces/organisations isolés applicativement par le
backend Forgejo. L'isolation forte reste le mode PaaS dédié.

## 2. Objectifs

- Ajouter le service plateforme partagé `git` (`MiniCloud Git`) à côté des quatre
  services existants.
- Réutiliser strictement le contrat HTTP des adaptateurs de services partagés :
  `PUT /api/v1/accounts/{externalID}`, `POST /api/v1/accounts/{externalID}/disable`,
  `DELETE /api/v1/accounts/{externalID}`, `GET /api/v1/health`.
- Ajouter la permission RBAC `shared/git/use`, exposée dans les droits effectifs
  (`canUse`) et accordée par défaut aux rôles intégrés qui ont déjà les autres droits
  de services partagés.
- Synchroniser automatiquement un compte Git partagé pour chaque utilisateur actif,
  avec le même cycle de vie (création, mise à jour, désactivation, suppression,
  réconciliation périodique et resynchronisation).
- Résoudre l'URL Git SaaS avec le mapping uniforme : `endpoint` personnalisé prioritaire,
  sinon `https://git.<host-public-url>` (`endpointSource=platform`), sinon
  `https://git.<tenantUid>.<internalDomain>` (`endpointSource=tenant`), avec les
  alternatives exposées.
- Exposer `git` dans le portail (`/platform/services`), la CLI
  (`platform shared-accounts --service git`, configuration/resync génériques) et
  OpenTofu (`minicloud_shared_service` avec `service="git"`).
- Fournir au backend partagé un profil utilisateur exploitable (nom, email, groupes)
  lors de la synchronisation des comptes.
- Documenter le choix PaaS vs SaaS, le contrat backend et la limite de sécurité du
  soft multi-tenant.

## 3. Non-objectifs

- Ne pas déployer ni embarquer le moteur Forgejo partagé ou son pont HTTP dans le
  control plane MiniCloud ; ils restent des composants backend séparés, comme les
  backends Chat/Meet/Drive/VPN.
- Ne pas ajouter de gestion MiniCloud des dépôts, organisations, équipes ou permissions
  Forgejo : Forgejo reste la source de vérité de ces objets.
- Ne pas garantir une isolation forte entre tenants sur l'instance partagée ; un admin
  Forgejo global voit tous les tenants. Le PaaS `dev/git` reste le choix pour une
  isolation dédiée.
- Ne pas migrer automatiquement une ressource `dev/git` existante vers le SaaS et ne
  pas modifier les conventions d'UID de tenant ou d'URLs canoniques.
- Ne pas ajouter de routes API spécifiques à Git en dehors des surfaces génériques des
  services partagés.

## 4. Contraintes

- Les quatre services partagés existants ne doivent pas régresser ; leurs IDs, routes,
  champs de configuration et comportements restent compatibles.
- Ajouter `git` à `domain.DefaultSharedServiceIDs` change le nombre d'enregistrements
  automatiques attendus par utilisateur ; les utilisateurs existants doivent être
  backfillés de façon idempotente.
- Aucun secret (jeton admin Forgejo, secret OIDC, mot de passe) dans la configuration
  partagée, l'API, l'audit, les logs ou les erreurs d'adaptateur. Le jeton d'accès au
  pont Git vit dans l'environnement du serveur (`MINICLOUD_GIT_BEARER_TOKEN`), comme
  pour les autres backends.
- TLS vérifié et erreurs backend expurgées comme pour `httpService`.
- Les URLs génériques utilisent `Tenant.UID` immuable ; un renommage du tenant ne change
  pas les URLs.

## 5. Approches considérées

1. **Adaptateur Forgejo natif dans MiniCloud** : le control plane appelle directement
   l'API Admin Forgejo, avec un jeton admin et une logique spécifique Git.
   - Avantage : pas de composant pont.
   - Rejeté : casse l'uniformité des services partagés et couple le control plane à
     Forgejo (admin, comptes, organisations, OIDC multi-tenant).
2. **Pont HTTP uniforme (retenu)** : `GitAdapter` dans `internal/sharedservices` est un
   adaptateur fin identique à Chat/Drive, qui appelle le contrat HTTP standard. Un pont
   backend Forgejo (externe au control plane) implémente ce contrat et porte la logique
   Forgejo/OIDC/soft multi-tenant.
   - Avantage : même cycle de vie, même configuration, même RBAC, mêmes surfaces, aucun
     couplage Forgejo dans MiniCloud.
   - Coût : un backend/pont Forgejo doit être déployé et configuré, comme les autres
     backends partagés.
3. **Mode « shared » dans la spec `dev/git`** : une option de la ressource dédiée
   basculerait vers une instance partagée.
   - Rejeté : mélange une ressource de souscription et un service plateforme, brouille
     le cycle de vie, le RBAC et les URLs.

## 6. Conception retenue

### 6.1 Service plateforme et catalogue

- Ajouter `ServiceGit = "git"` dans `internal/sharedservices` et `"git"` à
  `domain.DefaultSharedServiceIDs`.
- Déclarer dans `platformServices()` :
  - `id: "git"`, nom « MiniCloud Git », catégorie « Développement » (ou équivalent),
    `scope: "platform"`, `shared: true`, `alwaysOn: true` ;
  - capacités : `git`, `web`, `repositories`, `oidc`, `sso`, `automatic-accounts`,
    `tls` ;
  - endpoint indicatif `https://git.{tenantUid}.{internalDomain}`.
- Ajouter `git` à `platformSharedURLServiceIDs` pour bénéficier du mapping
  auto/custom/tenant et des champs `endpoints`, `alternativeEndpoints`, `autoEndpoint`,
  `tenantEndpoint`, `endpointSource`.
- `knownSharedServiceID`, les routes d'administration, la configuration par défaut
  (`enabled: true`, `autoProvision: true`) et la resynchronisation deviennent
  automatiquement disponibles via les listes existantes.

### 6.2 Adaptateur et runtime

- `GitConfig{HTTP HTTPOptions}` et `GitAdapter` implémentent `sharedservices.Adapter` :
  - payload de compte = `accountPayload` standard (`serviceId`, `externalId`,
    `tenantUid`, `principalUid`, `name`, `email`, `groups`, `disabled`) ;
  - `Ensure`/`Update` → `PUT /accounts/{externalID}` ;
  - `Disable` → `POST /accounts/{externalID}/disable` ;
  - `Delete` → `DELETE /accounts/{externalID}` (404 idempotent) ;
  - `Reconcile` → `GET /health`.
- `RuntimeConfig` gagne `Git GitConfig` ; `NewRuntime` instancie l'adaptateur si
  `MINICLOUD_GIT_BACKEND_URL`/`HTTP.BaseURL` est fourni et qu'aucun adaptateur injecté
  ne le remplace. `Adapters["git"]` reste prioritaire pour les tests et l'injection.
- Variables d'environnement : `MINICLOUD_GIT_BACKEND_URL`,
  `MINICLOUD_GIT_BEARER_TOKEN`, `MINICLOUD_GIT_CA_PEM`.
- Le pont backend reçoit `externalId = <tenantUid>:<subject|uid>@git.minicloud` et doit
  dériver un nom d'utilisateur Forgejo global sûr et stable, créer/réconcilier le compte,
  l'organisation/équipe du tenant et les droits associés. Le contrat ne transporte aucun
  secret de compte.
- Le pont backend gère l'authentification Forgejo : configuration OIDC MiniCloud par
  tenant (l'issuer MiniCloud est `/identity/<tenantUid>/v1`) ou politique d'accès
  équivalente documentée par l'exploitant. MiniCloud n'impose pas de schéma interne
  Forgejo au-delà du contrat HTTP.

### 6.3 Profil utilisateur dans les comptes synchronisés

Aujourd'hui, `AccountFromDomain` ne transmet que les identifiants (`uid`, `tenantUid`,
`principalUid`, `serviceId`, `externalId`, `status`) ; les adaptateurs reçoivent un
profil vide pendant la synchronisation réelle. Pour que le pont Git puisse créer un
compte Forgejo avec nom/email/groupes, la synchronisation doit enrichir le compte avec
le principal annuaire :

- exposer un moyen uniforme de résoudre le profil (nom, email, groupes) du principal
  lors de la synchronisation serveur et contrôleur ;
- utiliser les **groupes effectifs** (`EffectiveGroups`, même ensemble que OIDC/RBAC,
  incluant membres explicites et claims) pour le champ `groups` transmis au pont ;
- conserver la compatibilité des méthodes `Runtime` existantes et des tests ; les
  adaptateurs existants continuent de recevoir les mêmes champs, désormais renseignés
  quand le principal existe ;
- ne pas ajouter de hook immédiat sur les changements de groupe : la réconciliation
  périodique et la resynchronisation explicite existantes propagent les changements ;
- ne jamais exposer de donnée sensible supplémentaire dans l'API des comptes.

### 6.4 RBAC et accès

- Ajouter `ActionSharedGitUse = "shared/git/use"` à `AllActions` et aux rôles intégrés
  `owner`, `contributor`, `operator` (même politique que Chat/Drive) ; `reader` reste
  sans droit d'usage par défaut.
- `GET /api/v1/tenants/{tenantUid}/shared-services/access` ajoute une entrée
  `{"serviceId":"git","canUse":...}`.
- Aucune action Git spécifique (création de dépôt, etc.) n'est ajoutée au RBAC MiniCloud ;
  Forgejo applique ses propres permissions.

### 6.5 Surfaces uniformes

- **API** : les routes existantes `shared-services/access`, `shared-services/{service}/accounts`,
  `shared-services/{service}/accounts/resync`, `shared-services/{service}/config` et
  `platform/services/{service}` acceptent `git` via les listes génériques.
- **CLI** : `minicloudctl platform shared-accounts --service git`, configuration et
  resynchronisation génériques ; `platform access` affiche Git.
- **Portail** : `PlatformServicesScreen` inclut `git` dans les services partagés,
  affiche les comptes synchronisés et la configuration persistée ; lorsqu'un utilisateur
  a `canUse` et une URL disponible, un lien « Ouvrir Git » est proposé.
- **OpenTofu** : `minicloud_shared_service` accepte `service = "git"` ; les data sources
  `minicloud_shared_service_accounts`, `minicloud_shared_service_access` et
  `minicloud_shared_service_configs` fonctionnent sans changement de schéma.

### 6.6 PaaS et SaaS côte à côte

- **PaaS** : `minicloud_resource` `dev/git` reste inchangé (Forgejo dédié, admin/OIDC
  dans la spec, host de la ressource).
- **SaaS** : `minicloud_shared_service` avec `service = "git"` active le service partagé
  et configure son endpoint. Les deux peuvent être déclarés dans le même tenant avec des
  hosts différents.
- Le homelab existant n'est pas basculé automatiquement : le choix se fait dans le HCL
  (garder `dev/git` ou déclarer `minicloud_shared_service "git"`).

### 6.7 Backfill et compatibilité

- Ajouter un backfill idempotent des comptes partagés manquants pour les utilisateurs
  existants (nouveau service `git`), exécuté au démarrage ou par le contrôleur, sans
  dupliquer les comptes existants.
- Le registre reste uniforme : les comptes `git` sont créés/backfillés même si le pont
  Git n'est pas configuré. La resynchronisation renvoie `not_configured` comme pour les
  autres services. En revanche, le contrôleur ignore les comptes dont l'adaptateur
  n'est pas configuré (comptés comme ignorés/non configurés) au lieu de les marquer en
  échec ou de générer des audits répétitifs.
- Les tests et l'inventaire sont mis à jour : 5 services partagés, 5 comptes par
  utilisateur, 12 services plateforme.

## 7. Documentation et tests

- Docs actives à mettre à jour : `docs/operations/shared-services.md`,
  `docs/reference/admin-surface-matrix.md`,
  `docs/reference/services-homelab-inventory.md`, `docs/architecture.md`,
  `docs/guide-produit-homelab.md`, `docs/usage.md`, docs provider/CLI/portail
  concernées ; ne pas modifier `docs/superpowers/` historique.
- Tests cibles :
  - adaptateur Git (`Ensure`/`Update`/`Disable`/`Delete`/`Reconcile`, erreurs sans fuite
    de jeton) et runtime à 5 adaptateurs ;
  - enrichissement du profil annuaire et backfill idempotent ;
  - accès RBAC `shared/git/use`, config/resync/accounts Git, mapping d'URLs
    auto/custom/tenant ;
  - portail (liste des services, config, ouverture Git), CLI, provider OpenTofu ;
  - suites complètes `go test ./...`, `go vet ./...`, tests provider et portail.

## 8. Limites et décisions laissées au plan

- L'implémentation concrète du pont Forgejo et le choix de son déploiement (conteneur
  séparé, sidecar, service externe) restent hors périmètre du control plane ; le contrat
  HTTP et la configuration d'environnement sont la frontière stable.
- Le nom exact des rôles/équipes Forgejo et la politique OIDC multi-tenant sont décidés
  par le déploiement du pont, avec la limite explicite du soft multi-tenant.
- L'emplacement exact du backfill (bootstrap vs contrôleur) et le mode de chargement
  groupé des profils sont laissés au plan d'implémentation.

## 9. Décisions issues de la revue de design

- Comptes/backfill Git créés indépendamment de la présence du pont ; la resync renvoie
  `not_configured` et le contrôleur ignore les comptes des adaptateurs absents sans
  échec ni audit répétitif.
- Le profil transmis au pont utilise les groupes effectifs (`EffectiveGroups`) ; les
  changements de groupe sont propagés par la réconciliation périodique et la resync
  explicite, sans hook immédiat supplémentaire.
