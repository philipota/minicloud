# MiniCloud — Socle d'intégration unifié des services et jobs récurrents

Date : 2026-12-27
Statut : proposé — à approuver

Ce document définit le socle transverse, volontairement **indépendant d'un service
particulier** : les mêmes abstractions et jobs s'appliquent aux services SaaS partagés,
aux instances PaaS et aux services natifs. Le design
`2026-12-27-shared-git-saas-design.md` n'est que la première implémentation concrète
(Git SaaS/PaaS + annuaire centralisé), pas le périmètre du socle.

## 1. Intention et pourquoi

MiniCloud expose aujourd'hui :

- des services **SaaS partagés** (`chat`, `meet`, `drive`, `vpn`, et bientôt `git`)
  avec comptes automatiques, adaptateurs HTTP, configuration versionnée et RBAC ;
- des services **PaaS** (`dev/git`, `storage/drive`, SQL, S3, Messaging, VPN, etc.)
  déployés par le provider OpenTofu et réconciliés par le contrôleur ;
- des services **natifs** (`identity`, KeyVault, DNS, Notify, DB Studio) intégrés au
  control plane avec des surfaces et des contrôles RBAC propres ;
- des composants d'infrastructure (ingress, PKI, cache, sidecars) sans identité
  utilisateur.

Les niveaux d'intégration sont hétérogènes : certains services ont seulement un
déploiement et un admin local, d'autres ont OIDC, d'autres des comptes synchronisés,
d'autres des credentials éphémères. Les tâches de synchronisation, de nettoyage et de
réparation sont réparties entre plusieurs boucles et certains handlers HTTP.

L'objectif est un **socle unique** qui :

1. centralise au maximum dans MiniCloud les comptes, groupes et rôles de tous les
   services (SaaS, PaaS et natifs), avec MiniCloud Identity comme source de vérité ;
2. unifie les méthodes d'intégration avec un **contrôleur de services** générique et
   des **adaptateurs d'intégration** par backend ;
3. exécute le réalignement, la correction, le nettoyage et la réparation automatique
   dans des **jobs récurrents persistants, asynchrones et observables** ;
4. conserve les fournisseurs et moteurs existants comme backends, sans dupliquer les
   moteurs ni casser les surfaces publiques sans décision documentée.

## Schémas

![Socle d'intégration unifié : sources de vérité MiniCloud, ServiceController, scheduler de jobs persistants, IntegrationAdapters par capacités et backends SaaS/PaaS/natifs](../../assets/diagrams/platform-service-integration.png)

![Cycle asynchrone : écriture découplée de l'état désiré, scheduler, ServiceController, IntegrationAdapter, retries/tombstones/auto-réparation, observabilité et familles de jobs récurrentes](../../assets/diagrams/platform-reconciliation-jobs.png)

## 2. Objectifs

- Introduire un descripteur commun d'intégration de service : type, instance, portée,
  capacités, endpoints, santé, configuration non secrète, références de secrets.
- Introduire un **ServiceController** générique qui porte la réconciliation d'état
  désiré, la détection de dérive, les jobs et leur observabilité, sans logique propre
  à un backend.
- Introduire un contrat **IntegrationAdapter** décomposé par capacités, implémenté
  par des adaptateurs dédiés :
  - annuaire/OIDC (comptes, groupes effectifs, rôles applicatifs) ;
  - credentials éphémères et politiques/ACL ;
  - santé/sonde et sauvegarde/restauration ;
  - déploiement/cycle de vie (les providers PaaS existants restent la source
    d'exécution, encapsulés ou adaptés).
- Centraliser les comptes, groupes effectifs et rôles dans MiniCloud pour les modes
  SaaS et PaaS ; les services non-OIDC reçoivent des credentials/ACL dérivés des
  mêmes rôles.
- Rendre les actions de synchronisation, réparation, nettoyage et resynchronisation
  découplables et asynchrones lorsque l'immédiateté n'est pas nécessaire, avec état
  désiré persistant, tombstones et retries.
- Fournir des jobs récurrents de :
  - réalignement (`reconcile`, `directory-sync`, `backfill`) ;
  - correction/réparation (`repair`, `auto-heal`, `reconcile-resource`) ;
  - nettoyage (`credentials-cleanup`, `tombstone-purge`, `operation-purge`,
    `ephemeral-prune`, `job-history-cleanup`) ;
  - santé, sauvegardes, TLS/DNS/MSI/DB Studio et autres tâches périodiques.
- Exposer l'état, les déclenchements et les résultats via API, CLI, portail et
  OpenTofu/SDK selon les surfaces existantes.

## 3. Non-objectifs

- Ne pas réécrire les moteurs backend (Forgejo, PostgreSQL, MinIO, Artemis, etc.) ni
  déplacer leur logique dans MiniCloud.
- Ne pas imposer un annuaire local propre à un backend ; les comptes locaux sont
  limités aux comptes de secours/exploitation.
- Ne pas imposer une isolation forte entre tenants sur un service SaaS partagé ; le
  soft multi-tenant reste explicite et le PaaS dédié reste l'option d'isolation forte.
- Ne pas migrer toutes les boucles en une seule fois : le socle est livré par vagues,
  en conservant les interfaces existantes tant qu'elles ne sont pas remplacées de
  façon documentée.
- Ne pas exposer de secrets dans les jobs, leur historique, les API, les audits ou
  les erreurs.

## 4. État actuel constaté (preuves code)

- `internal/controller/controller.go` exécute un cycle périodique avec lease leader :
  purge d'opérations, prune éphémère, nettoyage des credentials expirés,
  `reconcileSharedServices`, `DBStudio.ReconcileAll`, opérations en attente,
  `Resources.ReconcileAll` (auto-heal) et sauvegardes automatiques.
- `internal/controller/shared_services.go` synchronise les comptes partagés par lots
  de 500 avec un curseur ; `internal/server/shared_services_lifecycle.go` appelle
  aussi les adaptateurs de façon best-effort et synchrone depuis les handlers
  utilisateur ; la suppression d'utilisateur supprime la ligne de registre avant
  confirmation backend.
- `internal/sharedservices` possède le contrat `Adapter` (Ensure/Update/Disable/Delete/
  Reconcile) et `httpService` ; les backends Chat/Meet/Drive/VPN restent externes au
  control plane.
- `internal/dbstudio/reconciler.go` possède son propre réconciliateur et son état
  persistant, hors du socle `shared-services`.
- `internal/providers` regroupe les providers PaaS : SQL gère les utilisateurs déclarés
  et la réconciliation admin ; S3 gère les buckets et un admin racine ; Messaging gère
  des utilisateurs/clients/ACL déclarés ; VPN gère des pairs déclarés ; Git/Drive
  configurent admin + OIDC mais ne synchronisent pas l'annuaire.
- Les services natifs (`notify`, DNS, KeyVault, DB Studio) utilisent RBAC et des
  surfaces dédiées ; il n'existe pas de catalogue unique de rôles de service ni de vue
  agrégée uniforme des droits effectifs par instance.
- Plusieurs boucles séparées existent en plus du contrôleur : certificats MSI
  (`internal/server/msi.go`), PKI, sync ingress/DNS, DDNS, reload TLS, hook de cleanup
  credentials ; certaines erreurs sont volontairement ignorées dans les cycles.

## 5. Approches considérées

1. **Corriger chaque service et chaque contrôleur séparément.**
   - Rapide localement, mais reproduit la fragmentation (un moteur de sync par
     service, des boucles et formats d'état différents, comportements de retry
     incohérents). Rejeté.
2. **Socle générique ServiceController + IntegrationAdapter + moteur de jobs (retenu).**
   - Un contrôleur de services porte l'état désiré, la dérive, les jobs, les retries et
     l'audit ; chaque backend fournit un adaptateur fin par capacité.
   - Les providers PaaS et `sharedservices.Adapter` existants deviennent des adaptateurs
     ou sont enveloppés sans réécriture immédiate des backends.
   - Uniforme pour SaaS, PaaS et natif, et compatible avec les vagues.
3. **Tout mettre dans l'interface `resources.Provider` existante.**
   - Adapté au déploiement des ressources, mais pas aux services SaaS partagés, aux
     services natifs ni aux jobs transverses hors ressource. Rejeté comme socle unique.

## 6. Conception retenue

### 6.1 Vocabulaire et responsabilités

- **ServiceIntegration** : descripteur d'une instance intégrée (SaaS partagé, ressource
  PaaS, ou service natif). Il déclare :
  - `kind` (`saas`, `paas`, `native`), `serviceId`, `instanceId`, portée tenant/plateforme ;
  - capacités : `oidc`, `directory-sync`, `roles`, `credentials`, `policy`, `probe`,
    `backup`, `reconcile`, `break-glass` ;
  - endpoints publics/internes résolus par le mapping existant ;
  - références de configuration non secrète et de secrets (jamais de valeur en clair) ;
  - politique de jobs associée (intervalles, batch, retry).
- **IntegrationAdapter** : port backend fin, décomposé par capacités :
  - `DeploymentAdapter` : cycle de vie/déploiement (wrapping des providers PaaS) ;
  - `DirectoryAdapter` : applique un état désiré complet comptes + groupes effectifs +
    rôles, avec `Ensure/Update/Disable/Delete` idempotents et `Probe` ;
  - `CredentialAdapter` / `PolicyAdapter` : émission/révocation de credentials courts
    et réconciliation de politiques/ACL (SQL, S3, Messaging, VPN, etc.) ;
  - `ProbeAdapter` / `BackupAdapter` : santé et sauvegarde/restauration.
  - Un adaptateur n'implémente que les capacités déclarées par le descripteur.
- **ServiceController** : moteur générique qui :
  - résout l'état désiré depuis MiniCloud (annuaire, rôles applicatifs, specs de
    ressources, configuration de service) ;
  - observe l'état backend via les adaptateurs, détecte la dérive et planifie/applique
    les corrections ;
  - ne contient aucune logique spécifique à Forgejo/SQL/S3/etc. ;
  - sérialise l'exécution par instance/scope pour éviter les courses, applique les
    retries/backoff et produit rapports/audits expurgés.
- Le `controller.Engine` actuel reste l'orchestrateur de l'autonomie plateforme et
  délègue les traitements récurrents au scheduler/jobs du ServiceController.

### 6.2 Modèle annuaire et droits centralisés

- Source de vérité : utilisateurs/principaux, groupes effectifs (`EffectiveGroups`),
  rôles applicatifs (`minicloud_application_role` + mappings groupe → rôle), rôles RBAC
  pour l'administration des services.
- Chaque instance intégrée dispose d'une application OIDC gérée ou déclarée (client ID
  stable par instance/tenant, rôles par défaut, callback dérivé de l'endpoint) ; les
  secrets/callbacks sont remis au déploiement ou au sidecar via des références de
  secrets, jamais via la configuration partagée.
- Les projections d'annuaire calculent un état désiré complet par instance :
  - comptes actifs/désactivés/supprimés (tombstones) ;
  - nom, email, groupes effectifs ;
  - rôles applicatifs de l'instance.
- Les services sans OIDC (SQL, S3/Object Storage, Messaging, VPN PaaS, etc.) reçoivent
  les rôles via les mêmes mappings ; l'adaptateur les traduit en credentials courts
  (Broker existant) et/ou politiques/ACL réconciliées. Les comptes admin de secours
  restent réservés à l'exploitation.
- Les services natifs consomment directement le RBAC MiniCloud et exposent leurs
  permissions/actions dans le catalogue unifié des rôles de service.

### 6.3 Moteur de jobs persistants et asynchrones

- **Modèle persisté** :
  - `JobDefinition` : clé stable, catégorie, portée (plateforme/tenant/instance),
    intervalle, activation, taille de lot, timeout, politique de retry/backoff ;
  - `JobRun` : UID, clé de job, scope, statut (`queued`, `running`, `succeeded`,
    `failed`, `retrying`), curseur, compteurs, erreur expurgée, horodatages ;
  - les états persistants sont stockés dans le store (tables/sections dédiées) et
    protégés par le lease leader existant ou un lease par job.
- **Scheduling** : un scheduler unique calcule les jobs dus, les répartit au
  ServiceController et évite les exécutions concurrentes d'un même scope ; les lots
  utilisent des curseurs pour les grandes populations (comme le fait déjà le contrôleur
  pour les comptes partagés).
- **Exécution asynchrone/découplée** :
  - les handlers HTTP d'écriture (utilisateur, groupe, rôle, configuration) persistent
    l'état désiré, les tombstones/outbox et rendent la main immédiatement ;
  - un job `directory-sync` applique ensuite les changements ; les actions longues
    (resync, sync-directory, repair, cleanup) créent un `JobRun` et exposent son
    statut, au lieu de bloquer la requête ;
  - les endpoints existants qui déclenchent une resynchronisation sont adaptés pour
    créer un job ; leur réponse/contrat est documenté (statut + identifiant de job,
    compatibilité ou évolution explicite à trancher au plan) ;
  - les suppressions conservent un tombstone jusqu'à confirmation backend puis purge.
- **Retries/backoff et réparation** :
  - retries bornés avec backoff, isolation des échecs par scope/instance (un backend en
    panne ne bloque pas les autres), circuit breaker/budget d'échecs ;
  - détection de dérive via génération/hash d'état désiré vs observé ; réparation
    automatique si `autoHeal` est actif, sinon simple signalement ;
  - audit uniquement des transitions/actions/échecs significatifs (pas de spam à chaque
    tick), métriques par job et rapport de santé.
- **Catégories de jobs cibles** :
  - annuaire/identité : `directory-sync-shared`, `directory-sync-paas`,
    `directory-backfill`, `directory-tombstone-purge`, `oidc-app-reconcile` ;
  - services/ressources : `service-probe`, `service-reconcile`, `resource-autoheal`,
    `dbstudio-reconcile` ;
  - credentials/cleanup : `credentials-cleanup`, `credential-policy-reconcile`,
    `operation-purge`, `ephemeral-prune`, `job-history-cleanup` ;
  - sécurité/infrastructure : `msi-cert-sync`, `pki-renewal`, `dns-sync`,
    `ingress-sync`, `ddns-sync`, `cert-reload`, `auto-backup`.

### 6.4 Surfaces uniformes

- **API** : catalogue d'intégrations/instances et leurs capacités, statut/santé,
  droits effectifs agrégés, jobs (`GET /api/v1/jobs`, détail/run manuel) ; les routes
  existantes restent compatibles ou délèguent au socle.
- **CLI** : commandes `platform integrations`, `platform jobs list|show|run|enable|disable`
  (noms exacts à fixer au plan), en plus des commandes existantes.
- **Portail** : écran Plateforme avec capacités d'intégration, état de santé, jobs
  récents/erreurs, déclenchement manuel et droits effectifs.
- **OpenTofu/SDK** : data sources en lecture pour l'état d'intégration/jobs si utile,
  sans casser les ressources existantes ; `minicloud_shared_service*` continue de
  fonctionner.
- **Audit/métriques** : événements expurgés par job/instance, métriques Prometheus
  (durée, succès/échec, retries, backlog/due, âge du dernier succès).

### 6.5 Vagues d'implémentation

1. **Socle** : modèle ServiceIntegration/IntegrationAdapter/ServiceController,
   scheduler/jobs persistants, outbox/tombstones, surfaces de statut, migration des
   cycles du contrôleur existant vers ce socle sans régression.
2. **OIDC/annuaire** : Git SaaS/PaaS (design Git existant : service partagé `git`,
   annuaire centralisé, app OIDC gérée, sync PaaS), Drive PaaS/SaaS, puis alignement
   DB Studio sur le socle (sans perdre sa projection gouvernance).
3. **Credentials/politiques** : SQL PostgreSQL/MariaDB, S3/Object Storage, Messaging
   Artemis, VPN PaaS — rôles par instance dérivés des groupes/rôles MiniCloud,
   credentials éphémères et ACL/politiques réconciliés par jobs.
4. **Services natifs/applications** : Vault, DNS, Notify, Web static, Container App
   (binding OIDC/identité managée entrante générique), catalogue unique des rôles de
   service et droits effectifs agrégés ; rattachement des boucles restantes
   (MSI/PKI/DNS/TLS/DDNS/cert-reload) au scheduler commun.

## 7. Documentation et tests

- Docs actives : architecture, opérations shared/services, inventaire, guide produit,
  usage CLI/portail/OpenTofu, matrices de compatibilité ; ne pas modifier les specs
  historiques `docs/superpowers/`.
- Tests cibles :
  - tests de contrat `IntegrationAdapter` (capacités, idempotence, erreurs expurgées,
    absence de secrets) ;
  - tests du scheduler/jobs : lease, due/intervalle, batching/curseur, retries/backoff,
    tombstones, reprise après crash, isolation des pannes, audit anti-spam ;
  - tests de réconciliation ServiceController : état désiré vs dérivé, auto-repair,
    planification, limites de lot ;
  - tests de centralisation annuaire par vague (Git SaaS/PaaS, Drive, DB Studio, SQL,
    S3, Messaging, VPN) et de droits effectifs agrégés ;
  - tests API/CLI/portail/provider pour les nouvelles surfaces jobs/intégrations ;
  - suites complètes `go test ./...`, `go vet ./...`, tests provider et portail.

## 8. Limites et décisions laissées au plan

- Le stockage exact des définitions/runs de jobs (nouvelles tables ent vs sections
  versionnées) et le schéma d'API des jobs seront fixés au plan.
- La stratégie de compatibilité des endpoints de resync synchrones existants (réponse
  immédiate + jobId, polling ou maintien d'un mode synchrone borné) sera tranchée au
  plan avec tests de non-régression.
- Les adaptateurs PaaS peuvent encapsuler les providers existants ou exposer des
  méthodes additionnelles ; le choix est laissé au plan sans modifier les contrats
  publics SDK/provider sans décision documentée.
- Le mapping exact groupes/rôles vers les organisations/équipes/ACL de chaque backend
  reste porté par l'adaptateur, sous la responsabilité de l'état désiré MiniCloud.

## 9. Décisions actées

- Un **ServiceController** générique + des **IntegrationAdapter** par capacité sont
  retenus comme socle ; les contrôleurs/boucles spécifiques existants ne doivent pas
  se multiplier.
- MiniCloud reste la source de vérité des comptes, groupes et rôles ; les backends ne
  conservent qu'un admin de secours.
- Les actions de synchronisation/réparation/nettoyage sont découplées et asynchrones
  par défaut lorsqu'elles ne nécessitent pas de réponse immédiate ; les jobs sont
  récurrents, persistants, idempotents, retryables et observables.
- Le design Git SaaS/PaaS est la première vague concrète du socle, sans que le socle
  soit Git-spécifique : les contrats et jobs sont génériques pour SaaS, PaaS et natifs.
- Les entrées déclarées dans les specs (utilisateurs, clients, peers, ACL, comptes de
  secours) restent des principaux locaux possédés par la ressource et ne sont jamais
  supprimées par la synchro annuaire ; les principaux dérivés de MiniCloud vivent dans
  un espace distinct et une collision de nom est une erreur de validation.
- La détection de dérive est à deux niveaux : `Observe/List` comparé à l'état désiré
  lorsqu'ils sont exposés, sinon réapplication idempotente de l'état désiré complet +
  probe santé sans prétendre détecter une dérive non observable.
- Aucune suppression de contenu (dépôts, buckets, bases, données) lors de la synchro ;
  les comptes existants ne sont adoptés que via une clé stable ou une adoption
  explicite, les autres restent hors gestion. La synchro est activée par défaut sur les
  nouvelles instances et en mode conservateur/opt-in sur les instances existantes.
- Les révocations sensibles (désactivation/suppression utilisateur, retrait de rôle,
  révocation de credentials) révoquent immédiatement l'accès MiniCloud et passent par
  un job prioritaire avec SLA par défaut de 30 s, état `pendingRevocation` et échéance
  visibles ; les autres synchronisations restent asynchrones.
- Les credentials non-OIDC sont demandés via l'API/CLI/portail credentials existante
  par un utilisateur autorisé par son rôle de service, avec utilisateur/politique/ACL
  backend scopé, nom dérivé du tenant/principal/session, TTL et révocation ; les admins
  peuvent émettre pour un utilisateur.
- Pour les SaaS externes, MiniCloud ne pousse pas la configuration OIDC dans le
  backend : il expose l'application gérée et les surfaces génériques de rotation de
  secret ; le déploiement du pont/backend récupère le secret et le callback via son
  mécanisme de secrets et gère son reload/restart.
