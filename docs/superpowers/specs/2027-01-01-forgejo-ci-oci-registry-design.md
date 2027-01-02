# MiniCloud — CI, registry OCI et exécution de workloads OCI par mutualisation des socles existants

Date : 2027-01-02  
Statut : proposé — à approuver

## 1. Intention

MiniCloud dispose déjà de Forgejo (`dev/git` et service partagé `git`),
d'un modèle générique de ressources/providers/catalogue, du runtime local
systemd/Podman, du sidecar MSI, de KeyVault, du RBAC, des opérations, de
l'audit, des jobs récurrents, de l'ingress/Corvus et des surfaces
API/CLI/portail/OpenTofu.

Objectif : permettre à un projet local d'être versionné dans Forgejo, construit
et attesté par une CI standardisée, publié comme image OCI dans un registre
interne, puis déployé automatiquement ou manuellement comme application web
(Python, Go, Java, Kotlin, Rust, .NET, TypeScript/Next.js, statique, etc.)
avec MSI et accès aux composants cloud MiniCloud.

**Règle directrice : construire sur l'existant, mutualiser les mécanismes et
standardiser les contrats. On ne crée pas de nouveau composant si un socle
existant peut être étendu ou réutilisé.**

## 2. Principes de mutualisation et de standardisation

1. **Pas de nouveau moteur CI** : on utilise Forgejo Actions et Forgejo Runner
   (upstream), avec une bibliothèque de tâches/workflows standardisés gérée
   par MiniCloud. Aucun moteur de build maison.
2. **Pas de nouveau type d'application** : les applications restent des images
   OCI exécutées par les providers existants `compute/container-app`
   (MiniCloud Container Apps) et `web/static` (MiniCloud Static Web Apps) via
   un socle workload commun.
3. **Pas de nouveau modèle d'identité ou de secrets** : MSI, service
   principals, identités fédérées OIDC, RBAC, KeyVault, projection de secrets
   et credentials courts existants sont réutilisés tels quels.
4. **Pas de nouveau système d'auth registry** : OCI token auth s'appuie sur les
   service principals/OIDC et le RBAC MiniCloud existants.
5. **Pas de nouveau contrôleur de release** : un handler `internal/jobs`, une
   action de ressource standard (`check-release`) et un helper de rollout
   commun utilisent les opérations/audit/runtime existants.
6. **Pas de nouveau stockage de fichiers applicatifs** : le registre stocke les
   images OCI ; aucun extrait d'archive de site n'est géré par MiniCloud.
7. **Pas de composant orphelin** : tout nouveau réglage est une section
   `settings`, tout nouveau composant d'infrastructure est un service
   plateforme `platformServices()` (même patron que `vault-pool`, `dns-pool`,
   `notify-pool`, `edge`, `ingress`), tout nouvel objet utilisateur est une
   ressource de catalogue standard.
8. **Une seule chaîne de livraison** : `MiniCloud Delivery` = source Git →
   Pipelines/Tasks → Container Registry → release attestée → Container Apps /
   Static Web Apps. Chaque brique délègue aux socles existants.
9. **Parité des surfaces** : toute capacité est disponible par API, CLI,
   portail et OpenTofu ; aucune fonctionnalité réservée à la CI.
10. **Standardisation vérifiable** : les builds utilisent des tâches Pipelines
    standardisées épinglées ; l'auto-deploy n'accepte que des releases
    attestées par ces tâches.

## 3. Décisions déjà prises

- **MiniCloud Container Registry** : registre OCI natif dédié (service
  plateforme natif), pas de registre externe ni packages OCI Forgejo.
- **Runners/agents** : deux appariements stricts, jamais mélangés :
  - Forgejo PaaS `dev/git` ↔ **MiniCloud Pipelines Agent** PaaS
    (`pipelines/agent`) ;
  - Forgejo SaaS `git` ↔ **MiniCloud Pipelines** SaaS (service plateforme
    `pipelines`, agents partagés).
- **Isolation des agents** : Podman rootless imbriqué dans le conteneur agent,
  stockage/socket internes, sans socket/state-dir du control plane et sans
  compte système dédié.
- **Rollout** : court redémarrage accepté, probe readiness/healthcheck,
  rollback automatique vers l'image saine précédente, backoff sur digest
  fautif ; pas de blue-green au MVP.
- **Forgejo SaaS** : extension du pont HTTP partagé via les capacités du socle
  d'intégration existant, pas d'accès admin Forgejo direct.
- **Build standardisé et enforcement** : bibliothèque
  `minicloud/pipelines-tasks` (workflows réutilisables + actions composites)
  épinglée ; politique CI/OIDC + attestation signée par MiniCloud ; seules les
  releases attestées alimentent `spec.release`.
- **Nomenclature Azure** : MiniCloud Container Registry, MiniCloud Pipelines,
  MiniCloud Pipelines Agent, MiniCloud Pipelines Tasks, MiniCloud Container
  Apps, MiniCloud Static Web Apps, MiniCloud Service Connectors, révisions.

## 4. Objectifs

- Versionner les projets locaux dans Forgejo (privés par défaut), sans
  dépendance GitHub obligatoire.
- Activer Forgejo Actions sur `dev/git` et sur le service partagé `git` (via
  capacités du pont) et fournir les agents appariés.
- Fournir le registre OCI natif MiniCloud avec TLS, auth OCI basée sur
  l'identité/RBAC MiniCloud, namespaces, rétention/GC, quotas/usage.
- Mutualiser un **contrat workload OCI commun** entre `container-app`,
  `web/static` et futurs providers workload : image/digest, release,
  variables runtime, MSI, secrets, service connectors, probes, pull auth,
  rollout/healthcheck/rollback.
- Fournir des **tâches Pipelines standardisées** par stack (Python, Go, Java,
  Kotlin, Rust, .NET, TypeScript/Next.js, statique, OCI générique) et
  n'ajouter au produit que le strict nécessaire (bibliothèque CI, politique,
  attestation).
- Garantir que toute application reste déployable manuellement (portail, CLI,
  API) ou via OpenTofu/Terraform, avec ou sans CI/release policy.

## 5. Non-objectifs

- Pas de stockage/extraction d'archives de sites par MiniCloud.
- Pas de blue-green zéro coupure ni rolling multi-instances au MVP.
- Pas de compatibilité 100 % GitHub Actions : sous-ensemble Forgejo documenté
  et tâches testées.
- Pas de gestion complète des dépôts/branches/reviews comme ressources
  MiniCloud (Forgejo UI/API/Git).
- Pas de signature d'image obligatoire au MVP ; le manifeste de release est
  attesté/signé par MiniCloud et le digest est vérifié.
- Pas de SDK complet maintenu pour tous les langages : tâches/helpers/templates
  + clients existants étendus.

## 6. Contraintes et sécurité

- Aucun secret dans les specs, logs, audits, outputs ou dépôts ; secrets dans
  KeyVault ou secrets Forgejo ; credentials pull/push write-only ou révélation
  contrôlée.
- Toute image déployée est épinglée par digest
  (`registry/name@sha256:<64 hex>`) ; les tags ne servent qu'au build et à la
  résolution de release.
- Runtime `local-systemd-podman` uniquement ; services plateforme et agents
  déployés via les mécanismes de pod/systemd existants.
- Agents : code arbitraire ⇒ conteneur agent avec Podman rootless imbriqué,
  stockage/socket internes, aucun socket/state-dir Podman MiniCloud, pas de
  `--privileged`, pas de montage hôte arbitraire (`valid_volumes` vide/liste
  blanche), limites CPU/RAM/timeout, workspaces éphémères, egress HTTPS
  public autorisé par défaut avec mode restreint/miroirs internes.
- Forgejo ≥ v15 requis pour l'expansion des workflows réutilisables et l'OIDC
  Actions (`workflow_call`, `enable-openid-connect`, claims OIDC) ; `dev/git`
  et le backend Git SaaS doivent être validés/mis à niveau.
- Compatibilité ascendante : `dev/git`, `git` SaaS, `compute/container-app`,
  `web/static` et leurs specs/surfaces existants continuent de fonctionner ;
  nouveaux champs additifs.
- Aucune dépendance obligatoire à GitHub pour les dépôts ou images privés.
- Appariement strict : aucun agent SaaS enregistré sur `dev/git`, aucun
  `pipelines/agent` rattaché au service `git` SaaS.

## 7. Approches considérées

1. **Archive de fichiers extraite par MiniCloud** : rejetée (stockage de
   fichiers applicatifs, extraction non fiable, couplage GitHub privé).
2. **Images OCI construites hors plateforme (GitHub Actions/GHCR)** : rejetée
   par défaut (dépendance GitHub/registry externe) ; reste possible en mode
   image épinglée externe.
3. **Mutualisation des socles MiniCloud** (retenue) : Forgejo Actions/Runner,
   registre OCI natif basé sur l'identité MiniCloud, contrat workload commun
   aux providers existants, jobs/actions/opérations existants, tâches
   Pipelines standardisées et attestation.

## 8. Conception détaillée

### 8.1 Ce qui est réutilisé et ce qui n'est pas créé

| Besoin | Socle réutilisé | Ce qui est ajouté |
| --- | --- | --- |
| Source Git / Actions | `dev/git` Forgejo existant, service `git` SaaS, Forgejo Actions/Runner upstream | Configuration Actions + capacités pont SaaS |
| Runner PaaS | Runtime local systemd/Podman + modèle ressource catalogue | Type ressource `pipelines/agent` |
| Runner SaaS | `platformServices()` + `settings` + pods plateforme | Entrée service plateforme `pipelines` + agent partagé |
| Registre OCI | `platformServices()` + `settings` + pod/volume natif + RBAC/identité existants | Service plateforme `registry` + token endpoint OCI standard + job GC |
| Auth registry | Service principals/OIDC, identités fédérées, RBAC, audit | Permissions `registry/pull`, `registry/push` |
| Exécution applications | `compute/container-app`, `web/static`, runtime local, MSI sidecar, KeyVault, ingress/Corvus | Socle workload commun (`internal/workload`) + champs additifs |
| Release/déploiement auto | `internal/jobs`, opérations, actions ressources, audit, rollback runtime | Handler `workload-release-sync`, résolveur de releases, attestation |
| Build standardisé | Forgejo Actions + runner + dépôt de workflows | Bibliothèque `minicloud/pipelines-tasks` + politique OIDC/attestation |
| Langages | Images OCI + runtime commun | Tâches/helpers/templates par stack uniquement |

**Nous ne créons pas** : moteur CI, service de build séparé, nouveau type
d'application, système de secrets ou de tokens parallèle, contrôleur de
release, stockage d'archives, orchestrateur de déploiement.

### 8.2 Alignement Azure des noms

| Concept Azure | Nom MiniCloud | ID / emplacement |
| --- | --- | --- |
| Azure Container Registry | **MiniCloud Container Registry** | service plateforme `registry` |
| Azure Pipelines | **MiniCloud Pipelines** | service plateforme `pipelines` |
| Self-hosted agent | **MiniCloud Pipelines Agent** | ressource `pipelines/agent` |
| Azure Pipelines tasks | **MiniCloud Pipelines Tasks** | dépôt `minicloud/pipelines-tasks` (`ContainerBuild@1`, `PythonBuild@1`, …) |
| Azure Container Apps | **MiniCloud Container Apps** | ressource `compute/container-app` |
| Container Apps revisions | Révisions MiniCloud | rollout/rollback image courante/précédente |
| Service Connectors | **MiniCloud Service Connectors** | champ `serviceConnectors` |
| Azure Static Web Apps | **MiniCloud Static Web Apps** | ressource `web/static` |
| Azure Key Vault | **MiniCloud Key Vault** | ressource `security/keyvault` |
| Managed identity / OIDC federation | MSI + identité fédérée MiniCloud | existant |

Catégorie/umbrella : **MiniCloud Delivery**. IDs historiques
(`compute/container-app`, `web/static`, `dev/git`, service `git`) compatibles.

### 8.3 Forgejo et Forgejo Actions

- `dev/git` active Actions dans `app.ini` via sa configuration provider
  existante (`[actions] ENABLED = true`, URL d'actions/miroir dans settings
  `pipelines`). Credentials admin existantes (KeyVault) pour tokens
  d'enregistrement, releases/assets et secrets de dépôt ; aucun token admin
  dans les jobs/specs.
- Service `git` SaaS : capacités optionnelles ajoutées au socle
  `internal/integration`/`sharedservices` (même patron que
  `DirectoryApplier`/`DirectoryObserver`) :
  `ActionsCapability`, `RunnerRegistrationCapability`,
  `ReleaseReaderCapability`, `RepoSecretWriterCapability`. Absence de capacité
  ⇒ fonctionnalité indisponible explicitement, sans casser Git.
- Workflows dans `.forgejo/workflows/` ; actions nécessaires épinglées et
  mirorées localement.

### 8.4 Agents Pipelines : un socle, deux appariements

Code partagé dans `internal/pipelines` : image agent épinglée, configuration
Forgejo Runner, enregistrement/désenregistrement, santé, politique d'égress.

- **MiniCloud Pipelines Agent PaaS** (`pipelines/agent`, provider
  `pipelines`, type `agent`) :
  - ressource standard du catalogue : spec (`git` → ressource `dev/git`,
    labels, concurrence, plan CPU/RAM/stockage), outputs/actions/opérations/
    audit/RBAC projets comme toute ressource ;
  - enregistrement via token court de l'API admin `dev/git`, identité du
    runner en volume `0600`, désenregistrement à la suppression ;
  - enregistré uniquement auprès de son `dev/git` ; concurrence portée par le
    plan.
- **MiniCloud Pipelines SaaS** (service plateforme `pipelines`) :
  - entrée `platformServices()` + settings `pipelines` (activation, labels,
    concurrence globale, quotas/alertes, miroir d'actions, agents partagés) ;
  - agents plateforme enregistrés sur le backend du service `git` SaaS via les
    capacités du pont ; labels standardisés (`linux`, `podman`, `saas`) ;
  - RBAC `shared/pipelines/use` ; concurrence globale bornée et supervision
    par tenant ; limite stricte par tenant = agent dédié ;
  - jamais enregistré sur `dev/git`.
- **Isolation** : conteneur agent avec Podman rootless imbriqué
  (`podman`, `conmon`, `crun`, `fuse-overlayfs`/`pasta`), stockage/socket
  internes au volume du conteneur, sans socket/state-dir hôte. Le runtime
  autorise explicitement le minimum requis (ex. `/dev/fuse` liste blanche,
  seccomp/userns nécessaire, jamais `--privileged`) ; smoke test obligatoire,
  repli stockage overlay→fuse-overlayfs→vfs ; échec explicite si l'hôte ne
  supporte pas le Podman imbriqué.

### 8.5 MiniCloud Container Registry

- **Service plateforme natif `registry`**, comme `vault-pool`, `dns-pool`,
  `notify-pool`, `edge`, `ingress` :
  - entrée `platformServices()` + santé `/api/v1/health` + settings
    `registry` (activation, endpoint, exposition, rétention, quotas) ;
  - pod/unité systemd natif (image distribution épinglée) et volume
    persistant via le runtime existant ;
  - aucun compte `sharedservices`, aucun backfill
    `DefaultSharedServiceIDs`, aucun nouveau type de ressource utilisateur.
- **Auth OCI standard** adossée à l'identité MiniCloud : service
  principals/OIDC clients + identités fédérées ; endpoint token OCI standard
  côté MiniCloud (routes/auth/RBAC/audit existants) émettant un JWT scopé
  `repository:<namespace>:pull|push` selon `registry/pull` et
  `registry/push`.
- **Namespace** canonique à trois segments
  `registry.<host>/<tenant>/<project>/<app>` ; émission de token et validation
  de release imposent le namespace tenant/projet de la ressource cible.
- **Secrets** : push token en secret Forgejo (écrit automatiquement via
  `dev/git` admin ou capacité `RepoSecretWriter` SaaS ; manuel unique pour
  backend externe sans capacité) ; pull runtime via KeyVault → authfile Podman
  par ressource (`0600`) ; image du registre interne = authfile pull scopé
  automatique.
- **GC/rétention/quotas** : handler `internal/jobs` `registry-gc` (rétention
  configurable, jamais de suppression d'un digest référencé par une ressource
  active ou une image de rollback conservée), suivi d'usage/quotas par
  tenant/projet, audit/métriques sans secret.

### 8.6 Socle workload OCI commun

`internal/workload` mutualise le contrat et l'exécution des providers workload
existants (`compute/container-app`, `web/static`, futurs providers déclarant
la capacité catalogue `workload-image`). Pas de nouveau provider d'application.

#### Spec commune (champs additifs, compatibles)

- `image` épinglée par digest **ou** `release` (mode release, mutuellement
  exclusif) ;
- `port` (défaut 8080), `command`, `args`, `env`, `workingDir`, `user`,
  `files`, `vault` + `secrets`, `probes`, `serviceConnectors`,
  `imagePullSecret` ;
- champs existants (`exposure`, `host`, `edge`, `storageGb`, `version`, `plan`,
  tags) inchangés ;
- `probes` : extension rétrocompatible du champ `path`/`port` existant avec
  readiness/liveness/startup (délais, période, timeout, seuil) ;
- `imagePullSecret` : secret KeyVault pour registry externe privé ; le
  registre interne utilise automatiquement un credential pull scopé ;
- `web/static` conserve `files` inline et Caddy par défaut ; `container-app`
  conserve ses champs/sidecars existants.

#### Variables runtime injectées (runtime local existant)

- `PORT`, `MINICLOUD_URL`, `MINICLOUD_TENANT_UID`,
  `MINICLOUD_PROJECT_UID`, `MINICLOUD_RESOURCE_UID`, `MINICLOUD_REGION` ;
- variables MSI existantes (`IDENTITY_ENDPOINT`, `IDENTITY_HEADER`,
  `MSI_ENDPOINT`, `MSI_SECRET`, `AZURE_POD_IDENTITY_AUTHORITY_HOST`) et bundle
  CA (`/etc/minicloud/ca/trust-bundle.pem`, `SSL_CERT_FILE`,
  `REQUESTS_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS`, `PGSSLROOTCERT`,
  `CURL_CA_BUNDLE`, `MINICLOUD_CA_BUNDLE`) ;
- `MINICLOUD_SERVICE_CONNECTORS_FILE=/run/minicloud/service-connectors.json`.

#### Service Connectors mutualisés

- `serviceConnectors = [{ "name": "db", "resource": "<uid ou chemin>" }, …]` :
  références à des ressources MiniCloud du tenant/projet (chemin qualifié si
  RBAC l'autorise) ; les outputs non sensibles (endpoints, hôtes/ports
  internes, base, bucket, URL KeyVault, etc.) sont écrits dans le fichier
  lecture seule, indexés par nom ; aucun secret ni `secretRefs`.
- Les secrets restent via projection KeyVault existante ou émission de
  credentials courts avec MSI (`credentials/issue` SQL, API KeyVault/Transit,
  etc.) ; aucun droit implicite accordé par un connector : identité et
  `minicloud_role_assignment` restent explicites, avec helpers
  portail/CLI/OpenTofu et helpers par langage.
- Langages : MSAL/Azure Identity via variables existantes pour Python,
  Node/TypeScript, Java/Kotlin, .NET, Go ; helper HTTP minimal pour Rust/autres
  via `IDENTITY_ENDPOINT`/`IDENTITY_HEADER` (ou `MSI_ENDPOINT`/`MSI_SECRET`).

#### Releases, révisions et rollout commun

- `release = { "forge": "<dev/git ou git SaaS>", "repository": "...",
  "asset": "release.json", "track": "stable" }` ; `release.json` contient
  version, image repository, tag, digest, commit, tâche/widget et attestation
  MiniCloud. Releases officielles = publiées, non-draft, non-prerelease, tag
  `v*`.
- Résolution centralisée dans `internal/releases` (interface `Resolver` par
  source, Forgejo release au MVP) : validation format/digest/namespace/
  attestation, vérification du manifeste dans le registry.
- Handler `internal/jobs` `workload-release-sync` (intervalle configurable,
  cache/ETag par dépôt) scanne les ressources workload en mode `release` et
  enfile une opération `Reconcile` idempotente si le digest change ; action
  ressource standard `check-release` pour déclenchement immédiat (même chemin).
- Rollout mutualisé (mêmes opérations/audit/runtime pour tous les providers) :
  1. pull de l'image au digest (authfile) avant toute modification ;
  2. apply de l'unité (court redémarrage, « révision » MiniCloud) ;
  3. probe readiness/healthcheck ;
  4. succès : outputs/audit (image/digest, révision précédente conservée) ;
  5. échec : restauration de l'image/unité saine précédente, redémarrage,
     vérification, opération en échec expurgée, digest fautif mémorisé avec
     backoff ;
  6. rétention des images Podman locales par le handler `image-gc`, qui
     protège les images actives, les digests référencés/rollback, les images
     plateforme et toutes les toolchains OCI épinglées.
- Le même rollout s'applique au déploiement manuel épinglé et à l'auto-deploy.

### 8.7 Tâches Pipelines standardisées et enforcement

#### Bibliothèque centrale

MiniCloud publie et versionne `minicloud/pipelines-tasks`, dépôt **public en
lecture seule** sur les instances Forgejo (exigence Forgejo pour les workflows
réutilisables inter-dépôts ; aucun secret), avec :

- workflows réutilisables (`on: workflow_call`) par stack :
  `build-python.yml`, `build-go.yml`, `build-java.yml`, `build-kotlin.yml`,
  `build-rust.yml`, `build-dotnet.yml`, `build-node.yml`,
  `build-nextjs.yml`, `build-static.yml`, `build-oci.yml` ;
- actions composites/tâches (`ContainerBuild@1`, `PythonBuild@1`,
  `GoBuild@1`, `JavaBuild@1`, `KotlinBuild@1`, `RustBuild@1`, `DotNetBuild@1`,
  `NodeBuild@1`, `NextBuild@1`, `StaticBuild@1`, `ReleaseAttest@1`) :
  images d'outils/base épinglées, build multi-stage non-root avec
  `ca-certificates`, `$PORT`, `/healthz`, arrêt gracieux, helpers
  serviceConnectors/MSI, packaging OCI, push registry, génération/attestation
  `release.json` ;
- refs approuvés par MiniCloud (settings `pipelines`), mis à jour
  centralement avec changelog.

Un projet ne duplique rien : workflow mince et borné appelant la tâche
approuvée à un ref épinglé :

```yaml
on:
  push:
    tags: ['v*']
jobs:
  build:
    uses: minicloud/pipelines-tasks/.forgejo/workflows/build-nextjs.yml@<ref-approuve>
    with:
      image: registry.home.lab/<tenant>/<project>/<app>
      node_version: "22"
```

Entrées bornées par le schéma de la tâche ; pas d'étape `run` arbitraire dans
le caller. Besoin hors standard = tâche générique `build-oci` avec Containerfile
contrôlé.

#### Enforcement (la frontière est côté MiniCloud)

1. **Gouvernance Forgejo** : `dev/git` configure/guide protection branches/tags
   (`.forgejo/workflows/**` protégé, check requis du build standard) pour que
   seuls mainteneurs/plateforme modifient les workflows.
2. **Politique CI serveur** : avant d'émettre un push token ou une attestation,
   MiniCloud vérifie via OIDC Forgejo (`enable-openid-connect: true`, claims
   `repository`, `ref`, `sha`, `workflow_ref`, `ref_protected`) puis lecture du
   dépôt au SHA : appel à une tâche approuvée à un ref approuvé avec entrées
   autorisées, absence de workflow alternatif de build/push non approuvé,
   namespace d'image = tenant/projet/commit cible.
3. **Jetons push courts + attestation** : échange OIDC Forgejo → identité
   fédérée MiniCloud existante → jeton push registry court/scopé ; push OCI ;
   MiniCloud signe `release.json` (version, image, digest, commit, tâche/ref,
   identité de build) avec le mécanisme de clés/attestation existant.
   `spec.release` ne déploie que les releases dont l'attestation est valide,
   correspond au dépôt/tag/commit/digest et provient d'une tâche standard
   approuvée. Un workflow maison peut s'exécuter mais ne peut ni obtenir le
   jeton push standard ni produire de release auto-déployable.
4. **Déploiement manuel conservé** : un opérateur autorisé peut toujours
   déployer une image épinglée par digest via portail/CLI/API/OpenTofu
   (break-glass RBAC + audit), indépendamment de `spec.release`. Les tokens
   push longue durée disparaissent des dépôts (fallback documenté uniquement
   pour un backend sans OIDC).

| Stack | Workflow/Tâche | Image runtime |
| --- | --- | --- |
| Python (FastAPI/Flask/Django) | `build-python.yml` / `PythonBuild@1` | Python slim non-root, uvicorn/gunicorn |
| Go | `build-go.yml` / `GoBuild@1` | statique, distroless/scratch + CA |
| Java — Spring Boot, Quarkus (`framework: spring-boot|quarkus`, JVM par défaut, natif Quarkus optionnel) | `build-java.yml` / `JavaBuild@1` | JRE distroless/Temurin non-root (ou binaire natif Quarkus) |
| Kotlin (Ktor, Spring Boot, Quarkus) | `build-kotlin.yml` / `KotlinBuild@1` | JRE non-root (ou natif Quarkus) |
| Rust (axum/actix…) | `build-rust.yml` / `RustBuild@1` | distroless/cc ou scratch + CA |
| .NET (ASP.NET Core) | `build-dotnet.yml` / `DotNetBuild@1` | aspnet runtime/chiseled non-root |
| TypeScript/Next.js SSR | `build-nextjs.yml` / `NextBuild@1` | Node standalone non-root |
| TypeScript/Bun — backend Elysia (ou autre framework Bun) | `build-bun.yml` / `BunBuild@1` | Bun épinglé non-root, binaire compilé ou `bun run` |
| TypeScript/Vue/React/Svelte statique | `build-static.yml` / `StaticBuild@1` | Caddy/Nginx, fallback SPA (`web/static` ou `container-app`) |
| TypeScript/Node SSR (Nuxt/Vite SSR) | `build-node.yml` / `NodeBuild@1` | Node runtime non-root |

Pour TypeScript/Bun (Elysia, etc.), la tâche `build-bun.yml`/`BunBuild@1`
utilise le lockfile Bun (`bun install --frozen-lockfile`), exécute les tests
(`bun test` si présents), construit via `bun build` (ou `bun build --compile`
pour un binaire autonome) et produit une image `oven/bun` épinglée non-root ou
distroless avec le binaire. Le serveur Elysia écoute `0.0.0.0:$PORT`, expose
`/healthz`, lit les variables MSI/CA standard (`NODE_EXTRA_CA_CERTS`,
`SSL_CERT_FILE`) et utilise le helper `serviceConnectors`/MSI fourni par la
tâche. Le même contrat workload OCI et le même rollout s'appliquent.

Pour Java/Kotlin, la tâche Pipelines gère le profil de framework sans
dupliquer le pipeline : `framework: spring-boot` (jar exécutable, port
`SERVER_PORT` (ou `server.port`) et health `/actuator/health`) ou
`framework: quarkus` (fast-jar Quarkus, port `QUARKUS_HTTP_PORT` et health
`/q/health`), avec normalisation vers `$PORT` et `/healthz` dans l'image
runtime. Le mode JVM est le défaut ; le natif Quarkus (GraalVM) peut être
activé par input explicite avec image d'outil épinglée et limites de build.

### 8.8 Surfaces : parité API, CLI, portail, OpenTofu

Tout réutilise les mécanismes existants :

- **Ressources** (`pipelines/agent`, `compute/container-app`, `web/static`,
  futurs providers workload) : API PUT/GET/DELETE/actions standard, CLI
  `resource create/update/show/action`, OpenTofu `minicloud_resource`,
  portail `ResourceCreateScreen`/`ResourceDetailScreen` avec formulaires
  dédiés (agent, container-app) et JSON avancé conservé.
- **Services plateforme `registry` et `pipelines`** : entrées
  `platformServices()`, section `settings` (`minicloud_setting` OpenTofu),
  endpoints/statuts `/api/v1/platform/services`, CLI `platform ...`, écran
  Platform Services.
- **Jobs** : `workload-release-sync`, `registry-gc`, `image-gc` via les
  surfaces jobs génériques et l'audit `jobs.run`.
- **Identité/secrets** : `minicloud_resource_identity`,
  `minicloud_role_assignment`, KeyVault, actions `check-release`/`restart`,
  credentials courts SQL, projection de secrets — tous inchangés.
- **OpenTofu/Terraform** : resources/settings/identity existants + module
  d'exemple « webapp OCI + MSI + serviceConnectors + release » ; aucune
  capacité réservée portail/CLI.
- Tests de parité catalogue/API/CLI/portail/OpenTofu pour les nouveaux champs
  et actions.

## 9. Migration de ar-philipot.fr

- Déplacer le source Hugo dans un dépôt Forgejo privé (`dev/git`), avec le
  workflow mince appelant la tâche Pipelines `build-static.yml`/`StaticBuild@1`
  (image Caddy) et publiant `release.json` attesté.
- Remplacer le build Podman local de `homelab/scripts/deploy.sh` par la
  ressource `web/static` existante (image Caddy du registry) en mode `release`
  (`forge = dev/git`) ou image épinglée au choix.
- Le rollout automatique remplace l'image locale `localhost/arp-static-website`
  par l'image du registry avec healthcheck/rollback ; `web/static` conserve
  Caddy/route actuels.
- Les futurs projets suivent le même chemin via les tâches par stack, sans
  gestion de fichiers ni lien GitHub.

## 10. Phases d'implémentation

0. **Gate technique** : smoke test Podman rootless imbriqué (userns/seccomp/
   device/stockage) ; valider Forgejo ≥ v15 (workflows réutilisables étendus,
   OIDC Actions/claims, protections de fichiers) ; valider services
   plateforme/settings/jobs.
1. **MiniCloud Container Registry** : service plateforme `registry`, settings,
   pod/volume natif, token auth basé identités/RBAC existants, authfile pull
   runtime, GC/quotas, surfaces.
2. **Socle workload mutualisé** : `internal/workload` pour
   `container-app`/`web/static` (image/release, serviceConnectors, probes,
   variables runtime, pull auth, rollout healthcheck/rollback,
   `workload-release-sync`, `check-release`).
3. **Forgejo Actions + agent PaaS** : activation Actions dans `dev/git`,
   package `internal/pipelines` partagé, ressource `pipelines/agent`, isolation
   imbriquée, surfaces.
4. **Forgejo SaaS + agents SaaS** : capacités du pont (`Actions`,
   `RunnerRegistration`, `ReleaseReader`, `RepoSecretWriter`), service
   plateforme `pipelines`, agents partagés, RBAC `shared/pipelines/use`.
5. **Tâches Pipelines standardisées et enforcement** : dépôt
   `minicloud/pipelines-tasks` (workflows réutilisables + tâches/actions),
   politique OIDC CI, jetons push courts, attestation `release.json`, tâches
   Python/Go/Java/Kotlin/Rust/.NET/TypeScript/Next.js/statique/OCI, tests
   d'enforcement (workflow non standard refusé) et tests de build.
6. **Migration ar-philipot.fr** : dépôt Forgejo, pipeline tâche standard,
   release attestée, déploiement `web/static` avec rollout/rollback et
   validation bout en bout.

## 11. Risques et points de vigilance

- **Podman imbriqué** : dépend noyau/user namespaces/seccomp/`/dev/fuse` ;
  gate phase 0 obligatoire, échec explicite sans partage du Podman hôte.
- **Sécurité CI** : code arbitraire ; isolation agent, volumes/réseau
  restreints, secrets Forgejo limités au registry, aucun secret control plane.
- **Pont Git SaaS** : capacités optionnelles ; absence ⇒ fonctionnalité
  indisponible explicitement, jamais de fallback admin direct.
- **Enforcement CI/OIDC** : claims OIDC (`workflow_ref`) et expansion des
  workflows réutilisables à tester sur la version Forgejo retenue ;
  l'attestation et la vérification de politique côté MiniCloud sont la
  frontière de sécurité. Dépôt de tâches publique en lecture seule (sans
  secret) requis par Forgejo.
- **Repli Git externe** : backend sans OIDC/workflows réutilisables ⇒ build
  manuel/épinglé, auto-deploy attesté indisponible avec erreur explicite.
- **Rollout/rollback** : tester pull raté, healthcheck échoué, Podman occupé,
  restauration effective de l'unité précédente, absence de boucle sur digest
  fautif.
- **GC registry/images** : ne jamais supprimer un digest référencé par une
  ressource active ou une image de rollback conservée ; dry-run/rapport.
