# MiniCloud — CI, registry OCI et workloads OCI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Livrer MiniCloud Delivery par mutualisation des socles existants : registre OCI natif, socle workload OCI commun, Forgejo Actions/agents PaaS+SaaS, tâches Pipelines standardisées avec attestation et déploiement automatique, sans nouveau moteur CI ni nouveau type d'application.

**Architecture:** Le registre OCI et le pool d'agents SaaS sont des services plateforme `platformServices()` + `settings` ; les agents PaaS sont une ressource catalogue standard `pipelines/agent` ; `compute/container-app` et `web/static` partagent un socle `internal/workload` ; release sync/GC sont des handlers `internal/jobs` ; Forgejo Actions/Runner upstream et le pont Git SaaS étendu par capacités sont réutilisés.

**Tech Stack:** Go 1.27, Ent/store, settings+JSON Schema, RBAC, `internal/jobs`, runtime local systemd/Podman, sidecar MSI, KeyVault, Forgejo ≥15 Actions/OIDC, OCI distribution registry, Forgejo reusable workflows.

**Spec:** `docs/superpowers/specs/2027-01-01-forgejo-ci-oci-registry-design.md`

## Global Constraints

- Aucun nouveau moteur CI, nouveau type d'application, nouveau modèle d'identité/secrets, nouveau contrôleur de release ni stockage d'archives de sites.
- Toutes les images déployées sont épinglées par digest (`@sha256:<64 hex>`).
- Aucun secret dans spec/log/audit/output/dépôt ; secrets KeyVault ou secrets Forgejo ; authfile Podman `0600` par ressource.
- Runners isolés par Podman rootless imbriqué, sans socket/state-dir Podman du control plane, sans `--privileged` ni montage hôte arbitraire.
- Appariement strict : `dev/git` ↔ `pipelines/agent` ; service `git` SaaS ↔ service plateforme `pipelines` ; aucun mélange.
- Compatibilité ascendante des specs existantes (`dev/git`, `git`, `compute/container-app`, `web/static`).
- Toute capacité est disponible API/CLI/portail/OpenTofu.
- Après modifications code : tests ciblés puis `go test ./...`/`go vet ./...` et `graphify update .`.

## Review Focus

- Un agent SaaS ne s'enregistre jamais sur `dev/git` et un `pipelines/agent` ne s'attache jamais au service `git` SaaS (validation + tests).
- Un workflow projet non standard ne peut obtenir ni jeton push registry ni release attestée déployable par `spec.release`.
- Une image/release d'un namespace tenant/projet différent de la ressource cible est refusée.
- Un échec de healthcheck après court redémarrage restaure réellement l'image/unité saine précédente et n'entre pas en boucle sur le digest fautif.
- Un digest référencé par une ressource active ou une image de rollback conservée n'est jamais supprimé par `registry-gc`/`image-gc`.
- Les formulaires portail/CLI/OpenTofu exposent les mêmes champs/actions que l'API ; aucun réglage secret n'apparaît en clair.

---

### Task 1: Settings, services plateforme et RBAC

**Files:**
- Modify: `internal/settings/service.go`, `internal/settings/service_test.go`
- Modify: `internal/rbac/rbac.go`, `internal/rbac/rbac_test.go`
- Modify: `internal/server/platform_services.go`, `internal/server/platform_services_urls_test.go` (ou test dédié)
- Create: `internal/server/registry_handlers.go` (squelette routes token/status tant que service pas branché)

**Interfaces:**
- Produces: `settings.SectionRegistry`, `settings.SectionPipelines` ; services `platformServices()` IDs `registry`, `pipelines` ; actions `rbac.ActionRegistryPull`, `rbac.ActionRegistryPush`, `rbac.ActionSharedPipelinesUse`.
- Settings `registry`: `{enabled, endpoint, publicExposure, retentionKeep, quotaMb}` ; `pipelines`: `{enabled, labels, maxConcurrent, actionMirror, defaultRef}`.
- RBAC : `owner` a toutes actions ; `contributor`/`operator` ont `shared/pipelines/use` ; `registry/pull|push` attribuables via rôles personnalisés (pas dans rôles intégrés par défaut sauf owner).

- [ ] **Step 1: Tests rouges settings/services/RBAC**
  Ajouter tests vérifiant schémas/defaults des deux sections, présence des services plateforme avec catégorie/capacités/endpoints, et `PermissionForAction`/BuiltInRoles pour les 3 actions.
- [ ] **Step 2: Exécuter tests pour échec**
  `go test ./internal/settings ./internal/rbac ./internal/server -run 'Registry|Pipelines|PlatformService' -count=1`
  Expected: FAIL (symboles inconnus/services absents).
- [ ] **Step 3: Implémenter sections/services/actions**
  Ajouter les définitions `settings`, entrées `platformServices()` avec IDs/capacités/endpoints (`registry.<internalDomain>`, `pipelines`), actions et tests.
- [ ] **Step 4: Vérifier**
  `go test ./internal/settings ./internal/rbac ./internal/server -run 'Registry|Pipelines|PlatformService' -count=1`
  Expected: PASS.
- [ ] **Step 5: Commit**
  `git commit -m "feat(delivery): add registry and pipelines platform settings and rbac"`

---

### Task 2: Runtime — variables workload communes, authfile registry, devices allowlist

**Files:**
- Modify: `internal/runtime/runtime.go`, `internal/runtime/validate.go`, `internal/runtime/local/driver.go`, `internal/runtime/local/unit.go`
- Tests: `internal/runtime/validate_test.go`, `internal/runtime/local/unit_test.go`, `internal/runtime/local/driver_test.go`

**Interfaces:**
- `ServiceSpec` ajoute `Env` de base injecté par driver (`PORT`, `MINICLOUD_URL`, `MINICLOUD_TENANT_UID`, `MINICLOUD_PROJECT_UID`, `MINICLOUD_RESOURCE_UID`, `MINICLOUD_REGION`, `MINICLOUD_CA_BUNDLE`, `MINICLOUD_SERVICE_CONNECTORS_FILE`) ; `ImagePullAuthFile string` ; `Devices []string` (allowlist stricte `/dev/fuse`).
- Runtime écrit/valide authfile `0600` sous `<state-dir>/pods/.../auth.json` et passe `REGISTRY_AUTH_FILE`/option Podman aux commandes du pod ; supprime à `Delete`.
- Validation refuse device hors allowlist, chemin authfile hors state-dir, etc.

- [ ] **Step 1: Tests rouges** vérifier injection env, `PORT` par défaut/port spec, authfile `0600` non loggué, device `/dev/fuse` accepté/refusé, unit systemd contient `--device`/authfile.
- [ ] **Step 2: Exécuter et voir FAIL**
  `go test ./internal/runtime/... -run 'WorkloadEnv|ImagePull|DeviceAllowlist' -count=1`
- [ ] **Step 3: Implémenter** driver/unit/validation + tests.
- [ ] **Step 4: Vérifier** `go test ./internal/runtime/... -count=1`.
- [ ] **Step 5: Commit** `feat(runtime): inject workload contract, registry authfile and device allowlist`

---

### Task 3: Socle workload commun pour `container-app` et `web/static`

**Files:**
- Create: `internal/providers/workload.go`, `internal/providers/workload_test.go`
- Modify: `internal/providers/containerapp.go`, `internal/providers/web.go`, `internal/providers/common.go`, `internal/providers/catalog.go`
- Tests: `internal/providers/*_test.go`, `internal/providers/conformance_test.go`

**Interfaces:**
- `workloadSpec` commun : `image` XOR `release`, `port`, `command`, `args`, `env`, `workingDir`, `user`, `files`, `vault`, `secrets`, `probes` étendu (readiness/liveness/startup), `serviceConnectors`, `imagePullSecret`.
- `serviceConnectors` résolus en JSON non sensible écrit via `runtime.FileMount` vers `/run/minicloud/service-connectors.json` ; env `MINICLOUD_SERVICE_CONNECTORS_FILE` ; refus cross-tenant/projet sans permission.
- Schémas catalogue ajoutent les champs aux providers workload ; `web/static` garde `files` legacy et Caddy ; `container-app` garde sidecars existants.
- `imagePullSecret` résout secret KeyVault au format auth JSON et alimente `ServiceSpec.ImagePullAuthFile`.

- [ ] **Step 1: Tests rouges** parsing/validation image XOR release, connecteurs (outputs filtrés non secrets, namespace refusé), probes étendues, compat `files` / sidecars, pull secret.
- [ ] **Step 2: Exécuter FAIL** `go test ./internal/providers -run 'Workload|ServiceConnector|ReleaseSpec|PullSecret' -count=1`
- [ ] **Step 3: Implémenter** socle commun + branchement des deux providers + schémas.
- [ ] **Step 4: Vérifier** `go test ./internal/providers -count=1`.
- [ ] **Step 5: Commit** `feat(workload): share OCI workload contract across container-app and web-static`

---

### Task 4: Résolveur de releases, attestation, job de sync et rollout/rollback

**Files:**
- Create: `internal/releases/resolver.go`, `internal/releases/resolver_test.go`, `internal/releases/attestation.go`
- Create: `internal/workload/rollout.go`, `internal/workload/rollout_test.go`
- Create: `internal/controller/workload_release.go`, `internal/controller/workload_release_test.go`
- Modify: `internal/providers/containerapp.go`, `internal/providers/common.go` (action `check-release`, helper rollout)
- Modify: `internal/bootstrap/bootstrap.go` (enregistrer job)
- Tests: `internal/releases/*`, `internal/workload/*`, `internal/controller/*`, provider tests.

**Interfaces:**
- `releases.Resolver` résout `forge` (`dev/git` ou service `git`), release officielle stable `v*`, asset `release.json` ; vérifie signature/attestation MiniCloud, namespace, digest, manifest registry.
- Job `workload-release-sync` implémente `jobs.Handler` ; action ressource `check-release` appelle le même résolveur ; opération `Reconcile` idempotente par digest.
- `workload.Rollout` : pull avant apply, probe readiness, sauvegarde image/unité saine, rollback sur échec, mémorisation digest fautif/backoff.
- Outputs standard : `image`, `imageDigest`, `releaseTag`, `previousImage`, `lastHealthyImage`, `lastReleaseCheck`, `lastReleaseError` (expurgée).

- [ ] **Step 1: Tests rouges** release stable/prerelease ignorée, signature/attestation invalide refusée, namespace croisé refusé, digest absent registry refusé, job enfile une seule opération, rollback restaure unité précédente, pas de boucle digest fautif.
- [ ] **Step 2: Exécuter FAIL** `go test ./internal/releases ./internal/workload ./internal/controller ./internal/providers -run 'Release|Rollout|CheckRelease' -count=1`
- [ ] **Step 3: Implémenter** résolveur, signature via PKI/clés existantes, job, action, rollout helper.
- [ ] **Step 4: Vérifier** `go test ./internal/releases ./internal/workload ./internal/controller ./internal/providers -count=1`.
- [ ] **Step 5: Commit** `feat(workload): add attested release sync and healthchecked rollout`

---

### Task 5: MiniCloud Container Registry (service natif + auth OCI + GC + pull runtime)

**Files:**
- Create: `internal/registry/service.go`, `internal/registry/token.go`, `internal/registry/registry_test.go`
- Create: `internal/server/registry_handlers.go`, `internal/server/registry_handlers_test.go`
- Create: `internal/jobs/registry_gc.go`, `internal/jobs/image_gc.go`, tests
- Modify: `internal/server/server.go` (routes `/v2/` token/health ou endpoints token), `internal/bootstrap/bootstrap.go` (déploiement pod natif/config + jobs)
- Modify: `internal/providers`/`internal/resources` pour credential pull interne automatique ; `internal/settings` déjà fait.

**Interfaces:**
- Service plateforme `registry` : configuration settings `registry`, pod/unit distribution épinglé + volume `<state-dir>/registry`, endpoint `registry.<internalDomain>`, santé.
- Token endpoint OCI standard `/api/v1/tenants/{tenant}/registry/token` (ou route compatible) : valide service principal/OIDC Basic, émet JWT scopé `repository:<tenant>/<project>/<app>:pull|push` selon RBAC `registry/pull|push` ; namespace à 3 segments strict.
- `registry-gc` : rétention + protection des digests référencés par `resources.outputs`/specs et images de rollback ; dry-run/rapport.
- `image-gc` : images Podman locales non référencées/non rollback ; audit sans secret.

- [ ] **Step 1: Tests rouges** token pull/push scopé, mauvais namespace refusé, lecture/écriture Basic invalide 401, `registry-gc` conserve digest référencé/supprime orphelin, `image-gc` dry-run, authfile pull auto.
- [ ] **Step 2: Exécuter FAIL** `go test ./internal/registry ./internal/server ./internal/jobs -run 'Registry|ImageGC' -count=1`
- [ ] **Step 3: Implémenter** service/token/routes/pod/volume/jobs.
- [ ] **Step 4: Vérifier** tests ciblés puis `go test ./internal/registry ./internal/server ./internal/jobs -count=1`.
- [ ] **Step 5: Commit** `feat(registry): add native MiniCloud container registry with scoped tokens and gc`

---

### Task 6: Forgejo Actions et MiniCloud Pipelines Agent PaaS

**Files:**
- Create: `internal/pipelines/agent.go`, `internal/pipelines/agent_test.go`
- Create: `internal/providers/pipelines.go`, `internal/providers/pipelines_test.go`
- Modify: `internal/providers/git.go` (activer Actions app.ini, exposer helper API admin/releases/secrets), `internal/providers/catalog.go`, `internal/providers/service_metadata.go`
- Tests: provider conformance/providers/service metadata/catalog.

**Interfaces:**
- `dev/git` : `[actions] ENABLED=true` + URL/miroir via settings `pipelines` ; provider expose client admin interne pour tokens d'enregistrement, releases, secrets.
- Ressource `pipelines/agent` (provider `pipelines`, type `agent`) : spec `{git, labels, concurrency}` ; lifecycle register/deregister via `dev/git` ; conteneur agent épinglé avec Podman rootless imbriqué via runtime standard ; refus si `git` n'est pas `dev/git`.
- Outputs `runnerId`, `labels`, `status`, `gitResourceUid` ; actions `restart` ; capabilities catalogue.

- [ ] **Step 1: Tests rouges** enregistrement/désenregistrement idempotent, refus service `git` SaaS, labels/concurrence, config agent générée, unit pod avec isolation imbriquée, Actions activé dans dev/git.
- [ ] **Step 2: Exécuter FAIL** `go test ./internal/pipelines ./internal/providers -run 'Pipelines|ForgejoActions|Agent' -count=1`
- [ ] **Step 3: Implémenter** package partagé, provider, activation Actions, metadata/catalog.
- [ ] **Step 4: Vérifier** `go test ./internal/pipelines ./internal/providers -count=1`.
- [ ] **Step 5: Commit** `feat(pipelines): add Forgejo Actions and dedicated pipelines agent`

---

### Task 7: Forgejo SaaS + MiniCloud Pipelines SaaS

**Files:**
- Modify: `internal/sharedservices/git.go` + capability interfaces (`internal/integration` / `internal/sharedservices`), tests
- Create: `internal/pipelines/saas.go`, `internal/pipelines/saas_test.go`
- Modify: `internal/server/platform_services.go`, `internal/server/shared_services_*`, `internal/bootstrap/bootstrap.go`
- Tests: `internal/sharedservices/git_test.go`, `internal/server/*`, `internal/integration/*`

**Interfaces:**
- Capacités optionnelles Git SaaS : `ActionsCapability`, `RunnerRegistrationCapability`, `ReleaseReaderCapability`, `RepoSecretWriterCapability` ; exposition dans le contrat HTTP du pont ; absence => erreur explicite `not_supported`.
- Service plateforme `pipelines` : settings `pipelines`, agents partagés enregistrés via capacité `RunnerRegistration` sur le backend `git` SaaS, labels `linux/podman/saas`, RBAC `shared/pipelines/use`, jamais sur `dev/git`.
- Enregistrement du job/handler de réconciliation agents SaaS et surfaces statut.

- [ ] **Step 1: Tests rouges** capacités détectées/absent explicite, agent SaaS enregistré sur Git SaaS et refusé sur dev/git, RBAC `shared/pipelines/use`, concurrence globale.
- [ ] **Step 2: Exécuter FAIL** `go test ./internal/sharedservices ./internal/pipelines ./internal/server -run 'PipelinesSaaS|GitCapabilities|RunnerRegistration' -count=1`
- [ ] **Step 3: Implémenter** capacités pont, service SaaS, réconciliation, surfaces.
- [ ] **Step 4: Vérifier** tests ciblés.
- [ ] **Step 5: Commit** `feat(pipelines): add SaaS pipelines agents over Git bridge capabilities`

---

### Task 8: Tâches Pipelines standardisées, OIDC et attestation de release

**Files:**
- Create: `internal/server/ci_policy_handlers.go`, `internal/server/ci_policy_handlers_test.go`
- Create: `internal/pipelines/policy.go`, `internal/pipelines/policy_test.go`
- Modify: `internal/server/identity_provider_handlers.go` / identités fédérées OIDC (si branchement Forgejo OIDC requis)
- Create: `examples/pipelines-tasks/` (workflows réutilisables + actions composites + README, dépôt public read-only seedé via admin)
- Tests: politique workflow (appel tâche approuvée, ref, entrées, workflow alternatif refusé), échange OIDC/jeton court, signature/attestation release.

**Interfaces:**
- Endpoint CI MiniCloud : autorisation build (OIDC Forgejo -> jeton push court) et attestation release signée ; vérifie `repository`, `ref`, `sha`, `workflow_ref`, `ref_protected` + fichiers workflow au SHA via Forgejo API.
- Bibliothèque `minicloud/pipelines-tasks` : workflows `build-{python,go,java,kotlin,rust,dotnet,node,bun,nextjs,static,oci}.yml` ; tâches `PythonBuild@1`, `GoBuild@1`, `JavaBuild@1` (spring-boot|quarkus), `KotlinBuild@1`, `RustBuild@1`, `DotNetBuild@1`, `NodeBuild@1`, `BunBuild@1` (Elysia), `NextBuild@1`, `StaticBuild@1`, `ContainerBuild@1`, `ReleaseAttest@1` ; images épinglées non-root, `$PORT`, `/healthz`, CA, helpers MSI/serviceConnectors.
- `release.json` signé contient version, image, tag, digest, commit, tâche/ref, builder.

- [ ] **Step 1: Tests rouges** OIDC claims invalides/expirés/repo inconnu refusés, workflow non standard refusé, jeton push scopé correct, attestation vérifiée par `releases.Resolver`, release non attestée refusée.
- [ ] **Step 2: Exécuter FAIL** `go test ./internal/pipelines ./internal/server ./internal/releases -run 'CIPolicy|Attest|OIDC' -count=1`
- [ ] **Step 3: Implémenter** politique/endpoints/signature + bibliothèque de tâches/templates.
- [ ] **Step 4: Vérifier** tests ciblés + build YAML/Containerfiles.
- [ ] **Step 5: Commit** `feat(pipelines): enforce standardized build tasks with OIDC attestation`

---

### Task 9: Surfaces portail, CLI, OpenTofu et documentation

**Files:**
- Modify: `portal/src/lib/screens/ResourceCreateScreen.svelte`, `ResourceDetailScreen.svelte`, `PlatformServicesScreen.svelte` (formulaires `pipelines/agent`, container-app, registry/pipelines settings, actions check-release)
- Modify: `internal/cli/commands_core.go`, `commands_platform*.go` (+ tests)
- Modify: `provider-opentofu/resources.go`/data sources/docs/examples (+ tests) pour nouveaux champs via generic resource/settings ; module exemple `examples/homelab` ou `examples/webapp-oci`
- Modify: docs (`docs/usage.md`, `docs/architecture*.md`, `docs/operations/*`, `docs/reference/*`, mkdocs)
- Tests: CLI tests, portal tests (.mjs), provider tests, docs strict.

**Interfaces:**
- Parité complète : `pipelines/agent`, `spec.release`, `serviceConnectors`, `probes`, `imagePullSecret`, actions `check-release`, platform services `registry`/`pipelines`, settings sections.
- Documente l'usage manuel et OpenTofu, les tâches Pipelines, la sécurité runners et les limites.

- [ ] **Step 1: Tests rouges** CLI flags/actions check-release, schémas provider OpenTofu/settings, tests portail formulaires.
- [ ] **Step 2: Exécuter FAIL** commandes ciblées.
- [ ] **Step 3: Implémenter** UI/CLI/provider/docs/examples.
- [ ] **Step 4: Vérifier** `go test ./...`, `cd provider-opentofu && go test ./...`, tests portail, `mkdocs build --strict`.
- [ ] **Step 5: Commit** `feat(surfaces): expose delivery resources across portal cli opentofu and docs`

---

### Task 10: Migration ar-philipot.fr et validation bout en bout

**Files:**
- Dans `/home/app/github/homelab` : remplacer `website/`/`scripts/build-website.sh` par ressource `web/static` image registry/release ; ajouter dépôt/workflow Forgejo si applicable ; mettre à jour `scripts/deploy.sh`, `platform/main.tf`, docs.
- Tests: build image via tâche Pipelines (ou image attestée), release Forgejo, déploiement auto `spec.release`, healthcheck/rollback, URLs publiques ; vérifier portail/chat/autres services.

**Interfaces:**
- Consomme tout ce qui précède ; produit le site `ar-philipot.fr` servi par `web/static` depuis le registry interne.

- [ ] **Step 1: Préparer dépôt Forgejo + workflow mince tâche `build-static.yml`**
- [ ] **Step 2: Mettre à jour ressource/`deploy.sh` et déployer**
- [ ] **Step 3: Vérifier release attestée, déploiement auto, healthcheck/rollback, URLs/anciennes pages/feeds**
- [ ] **Step 4: Commit/push homelab (sans tfvars/secrets)**
