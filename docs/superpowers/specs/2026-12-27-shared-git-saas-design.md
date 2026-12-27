# MiniCloud — MiniCloud Git SaaS/PaaS avec annuaire centralisé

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
PaaS `dev/git` reste disponible et les deux modes peuvent coexister.

Pour les deux modes, **MiniCloud Identity reste la source de vérité** des comptes, des
groupes et des rôles applicatifs : les utilisateurs, groupes effectifs et rôles Git sont
gérés dans MiniCloud (API/CLI/portail/OpenTofu) puis synchronisés vers Forgejo. Forgejo
ne devient pas un annuaire parallèle : seuls un compte admin de secours et les objets
propres à Git (dépôts, revues, protections) restent côté Forgejo.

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
- Fournir au backend partagé un profil utilisateur exploitable (nom, email, groupes
  effectifs, rôles) lors de la synchronisation des comptes.
- Centraliser au maximum comptes, groupes et rôles des deux modes (SaaS et PaaS
  `dev/git`) dans MiniCloud : authentification par OIDC MiniCloud, pas de comptes locaux
  Forgejo hormis le compte admin de secours, synchronisation des groupes effectifs et
  des rôles applicatifs vers les organisations/équipes Forgejo.
- Documenter le choix PaaS vs SaaS, le contrat backend, le modèle annuaire et la limite
  de sécurité du soft multi-tenant.

## 3. Non-objectifs

- Ne pas déployer ni embarquer le moteur Forgejo partagé ou son pont HTTP dans le
  control plane MiniCloud ; ils restent des composants backend séparés, comme les
  backends Chat/Meet/Drive/VPN.
- Ne pas ajouter de gestion MiniCloud du contenu Git, des dépôts, des revues ou des
  protections de branches : Forgejo reste la source de vérité de ces objets. MiniCloud
  pilote les comptes, les groupes effectifs et les rôles ; le mapping exact vers les
  organisations/équipes Forgejo est porté par le pont SaaS ou le provider PaaS.
- Ne pas garantir une isolation forte entre tenants sur l'instance partagée ; un admin
  Forgejo global voit tous les tenants. Le PaaS `dev/git` reste le choix pour une
  isolation dédiée.
- Ne pas migrer automatiquement une ressource `dev/git` existante vers le SaaS et ne
  pas modifier les conventions d'UID de tenant ou d'URLs canoniques.
- Ne pas ajouter de routes API spécifiques à Git en dehors des surfaces génériques des
  services partagés et des actions génériques de resynchronisation annuaire.
- Ne pas créer un second système de rôles Git dans MiniCloud : les rôles synchronisés
  sont les rôles applicatifs existants (`minicloud_application_role` et mappings
  groupe → rôle) de l'application OIDC Git du tenant.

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
- Les comptes Forgejo synchronisés n'ont pas de mot de passe local utilisable : seule
  l'authentification OIDC MiniCloud est utilisée ; le compte admin de secours reste
  réservé à l'exploitation.
- La synchronisation est un état désiré complet : un groupe/ rôle retiré dans MiniCloud
  doit être retiré côté Forgejo à la réconciliation suivante (pas seulement ajouté).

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
  - payload de compte = `accountPayload` standard étendu avec les groupes effectifs et
    les rôles (`serviceId`, `externalId`, `tenantUid`, `principalUid`, `name`, `email`,
    `groups`, `roles`, `disabled`) ;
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
  l'organisation/équipe du tenant et les droits associés à partir des groupes effectifs
  et des rôles reçus. Le contrat ne transporte aucun secret de compte.
- Le pont backend gère l'authentification Forgejo : configuration OIDC MiniCloud par
  tenant (l'issuer MiniCloud est `/identity/<tenantUid>/v1`) ou politique d'accès
  équivalente documentée par l'exploitant. MiniCloud n'impose pas de schéma interne
  Forgejo au-delà du contrat HTTP.
- La mise à jour d'un compte (`PUT`) représente l'état désiré complet : le pont retire
  les appartenances aux groupes/équipes et les rôles qui ne sont plus présents.

### 6.3 Profil utilisateur dans les comptes synchronisés

Aujourd'hui, `AccountFromDomain` ne transmet que les identifiants (`uid`, `tenantUid`,
`principalUid`, `serviceId`, `externalId`, `status`) ; les adaptateurs reçoivent un
profil vide pendant la synchronisation réelle. Pour que le pont Git et le provider PaaS
créent un compte Forgejo avec nom/email/groupes/rôles, la synchronisation doit enrichir
le compte avec le principal annuaire :

- exposer un moyen uniforme de résoudre le profil (nom, email) du principal lors de la
  synchronisation serveur et contrôleur ;
- utiliser les **groupes effectifs** (`EffectiveGroups`, même ensemble que OIDC/RBAC,
  incluant membres explicites et claims) pour le champ `groups` transmis au pont ;
- calculer les `roles` à partir des rôles applicatifs MiniCloud de l'application OIDC Git
  du tenant (`AppRolesForGroups`, mappings groupe → rôle existants) ;
- conserver la compatibilité des méthodes `Runtime` existantes et des tests ; les
  adaptateurs existants continuent de recevoir les mêmes champs, désormais renseignés
  quand le principal existe, et peuvent ignorer `roles` s'ils ne les utilisent pas ;
- ne pas ajouter de hook immédiat sur les changements de groupe ou de rôle : la
  réconciliation périodique et la resynchronisation explicite existantes propagent les
  changements ;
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

### 6.6 PaaS et SaaS côte à côte, annuaire unifié

- **SaaS** : `minicloud_shared_service` avec `service = "git"` active le service partagé
  et configure son endpoint. MiniCloud assure par tenant une application OIDC Git gérée
  `minicloud-git` (client ID fixe, callback dérivé de l'endpoint Git, rôles applicatifs
  par défaut `admin`, `write`, `read`) : les rôles sont donc toujours résolus depuis un
  client ID connu via `AppRolesForGroups`, et les mappings groupe → rôle restent gérés
  dans les surfaces existantes. Le secret client est provisionné/roté via les surfaces
  génériques d'application et remis au pont Forgejo par son déploiement (jamais dans la
  configuration `shared-services`). Le pont reçoit comptes + groupes effectifs + rôles
  et les réconcilie dans le namespace du tenant.
- **PaaS** : `minicloud_resource` `dev/git` conserve l'instance Forgejo dédiée, le host
  et l'admin de secours, mais intègre le même annuaire centralisé. Plusieurs ressources
  `dev/git` indépendantes sont supportées par tenant, chacune avec sa propre
  configuration de droits dérivée de son `spec.oidc.clientId` et synchronisée
  séparément. Le provider expose une capacité de synchronisation annuaire (état désiré
  comptes/groupes/rôles pour le tenant) appliquée via l'API/CLI admin Forgejo ; elle est
  active par défaut lorsque `oidc` est configuré (opt-out explicite possible dans la
  spec si nécessaire). Si `spec.admin` est absent, le provider génère et conserve un
  compte admin technique interne non exposé pour piloter la synchronisation ; le compte
  `spec.admin` reste le compte de secours de l'exploitant. La réconciliation périodique
  et une action générique `sync-directory` (API/CLI/portail) propagent les changements
  sans hook immédiat.
- Les deux modes utilisent le même modèle de droits : MiniCloud porte l'identité et les
  mappings groupes/rôles ; le pont SaaS ou le provider PaaS matérialise les comptes,
  organisations/équipes et permissions dans Forgejo. Un utilisateur désactivé ou supprimé
  dans MiniCloud est désactivé/supprimé dans les deux modes à la réconciliation.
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
- La suppression d'un utilisateur ne supprime jamais les dépôts ni le contenu Git : elle
  retire/désactive uniquement le compte et ses accès. Pour rendre cette suppression
  fiable lorsque le backend est indisponible, le registre des comptes partagés conserve
  un tombstone `Deleted` au lieu de supprimer immédiatement la ligne ; le contrôleur
  retente le `DELETE` jusqu'à confirmation par le backend, puis purge l'entrée. L'API
  des comptes masque les tombstones.
- Les tests et l'inventaire sont mis à jour : 5 services partagés, 5 comptes par
  utilisateur, 12 services plateforme.

## 7. Documentation et tests

- Docs actives à mettre à jour : `docs/operations/shared-services.md`,
  `docs/reference/admin-surface-matrix.md`,
  `docs/reference/services-homelab-inventory.md`, `docs/architecture.md`,
  `docs/guide-produit-homelab.md`, `docs/usage.md`, docs provider/CLI/portail
  concernées ; ne pas modifier `docs/superpowers/` historique.
- Tests cibles :
  - adaptateur Git (`Ensure`/`Update`/`Disable`/`Delete`/`Reconcile`, payload
    groupes/rôles, erreurs sans fuite de jeton) et runtime à 5 adaptateurs ;
  - enrichissement du profil annuaire (groupes effectifs + rôles applicatifs), backfill
    idempotent et absence de régression des adaptateurs existants ;
  - synchronisation annuaire PaaS `dev/git` (comptes actifs, groupes/équipes, rôles,
    désactivation/suppression, retrait des droits obsolètes, admin de secours conservé,
    plusieurs ressources `dev/git` indépendantes, admin technique si `spec.admin` absent) ;
  - application OIDC SaaS gérée `minicloud-git` (rôles par défaut, mappings, rotation du
    secret via surfaces génériques) et tombstone de suppression retenté par le
    contrôleur sans suppression des dépôts ;
  - accès RBAC `shared/git/use`, config/resync/accounts Git, mapping d'URLs
    auto/custom/tenant ;
  - portail (liste des services, config, ouverture Git), CLI, provider OpenTofu ;
  - suites complètes `go test ./...`, `go vet ./...`, tests provider et portail.

## 8. Limites et décisions laissées au plan

- L'implémentation concrète du pont Forgejo et le choix de son déploiement (conteneur
  séparé, sidecar, service externe) restent hors périmètre du control plane ; le contrat
  HTTP et la configuration d'environnement sont la frontière stable.
- Le mapping exact des groupes/rôles vers les organisations/équipes Forgejo est porté
  par le pont SaaS et le provider PaaS ; il matérialise l'état désiré MiniCloud sans
  créer de source de vérité parallèle.
- La politique OIDC multi-tenant (issuers par tenant) est décidée par le déploiement du
  pont, avec la limite explicite du soft multi-tenant.
- L'emplacement exact du backfill (bootstrap vs contrôleur) et le mode de chargement
  groupé des profils sont laissés au plan d'implémentation.

## 9. Décisions issues de la revue de design

- Comptes/backfill Git créés indépendamment de la présence du pont ; la resync renvoie
  `not_configured` et le contrôleur ignore les comptes des adaptateurs absents sans
  échec ni audit répétitif.
- Le profil transmis utilise les groupes effectifs (`EffectiveGroups`) et les rôles
  applicatifs MiniCloud de l'application OIDC Git ; les changements sont propagés par la
  réconciliation périodique et la resync explicite, sans hook immédiat supplémentaire.
- La centralisation annuaire s'applique aux deux modes : SaaS via le pont et contrat
  HTTP, PaaS `dev/git` via la capacité de synchronisation annuaire du provider ; les
  comptes locaux Forgejo sont limités au compte admin de secours.
- MiniCloud ne crée pas de second système de rôles : les rôles synchronisés sont les
  rôles applicatifs existants (`minicloud_application_role` + mappings groupe → rôle).
- L'application OIDC SaaS `minicloud-git` est créée/assurée par MiniCloud par tenant
  (client ID fixe, rôles `admin`/`write`/`read`) ; le secret est remis au pont par le
  déploiement via les surfaces génériques d'application. Chaque ressource PaaS `dev/git`
  indépendante utilise son propre `spec.oidc.clientId` et sa propre synchro.
- La suppression d'un compte SaaS utilise un tombstone `Deleted` retenté jusqu'à
  confirmation du backend, et ne touche jamais aux dépôts/contenus Git.
- En PaaS, un admin technique interne généré par le provider permet la synchro même
  sans `spec.admin` ; `spec.admin` reste le compte de secours de l'exploitant.
