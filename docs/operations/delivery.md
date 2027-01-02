# MiniCloud Delivery — Forgejo Actions, registry OCI et tâches standardisées

MiniCloud Delivery regroupe la livraison d'applications OCI sans créer de
moteur CI ni de stockage d'archives dédié :

1. code source dans Forgejo (`dev/git` PaaS ou service SaaS `git`) ;
2. workflow mince qui appelle une tâche standardisée approuvée de
   `minicloud/pipelines-tasks` ;
3. build et push vers **MiniCloud Container Registry** avec un jeton court
   scopé au namespace `registry.<host>/<tenant>/<project>/<app>` (nom d'hôte
   propre routé par l'edge, jamais d'IP:port dans les noms d'images) ;
4. `release.json` signé/attesté par MiniCloud ;
5. déploiement de `compute/container-app` ou `web/static` en mode
   `spec.release`, avec rollout healthchecké et rollback automatique.

## Services plateforme

| Service | Rôle | Réglages |
| --- | --- | --- |
| `registry` | Registre OCI natif (distribution épinglée, auth token ES256, GC) | `settings` section `registry` : `enabled`, `endpoint`, `publicExposure`, `retentionKeep`, `quotaMb` |
| `pipelines` | Agents CI partagés SaaS et politique de build | `settings` section `pipelines` : `enabled`, `labels`, `maxConcurrent`, `agents`, `actionMirror`, `defaultRef`, `approvedRefs` |

Ils apparaissent dans `GET /api/v1/platform/services` et leurs statuts sont
exposés sans secret par :

- `GET /api/v1/platform/services/registry/status` ;
- `GET /api/v1/platform/services/pipelines/status` ;
- `GET /api/v1/platform/services/{service}` pour les services partagés.

En CLI : `minicloudctl platform service list`,
`minicloudctl platform service status registry|pipelines`,
`minicloudctl settings get registry` et
`minicloudctl settings set pipelines --file pipelines.json`.

## Agents Pipelines : deux appariements stricts

- **PaaS** : ressource catalogue `pipelines/agent` (provider `pipelines`,
  type `agent`) liée à une ressource `dev/git` du projet. Elle enregistre son
  runner via l'API admin Forgejo (credentials KeyVault), stocke UUID/jeton
  uniquement en secrets `secret://<uid>/runnerUUID|runnerToken`, génère une
  configuration `0600` et exécute l'agent avec Podman rootless imbriqué
  (`/dev/fuse` en liste blanche, `NoNewPrivileges`, jamais `--privileged`).
  Le runner est désenregistré à la suppression.
- **SaaS** : service plateforme `pipelines`, agents partagés enregistrés sur
  le backend `git` SaaS via les capacités optionnelles du pont HTTP
  (`ActionsEnabled`, `RegisterRunner`, `DeleteRunner`, `LatestReleaseAsset`,
  `PutRepoSecret`). Les labels standardisés incluent `saas` ; un agent SaaS ne
  peut jamais cibler `dev/git`, et réciproquement. L'absence de capacité
  renvoie une erreur explicite `not_supported`.

La réconciliation des agents SaaS est portée par le job
`pipelines-saas-agents`. La concurrence globale est bornée par
`maxConcurrent` (répartie sur `agents` runners, somme des capacités égale au
plafond) ; un tenant qui a besoin d'une limite dédiée utilise un agent PaaS.

## Tâches standardisées `minicloud/pipelines-tasks`

Le dépôt public en lecture seule `minicloud/pipelines-tasks` (exemple complet
dans `examples/pipelines-tasks/`) publie des workflows réutilisables
`workflow_call` et actions composites :

| Workflow | Tâche | Contrat runtime |
| --- | --- | --- |
| `build-python.yml` | `PythonBuild@1` | Python slim non-root, `$PORT`, `/healthz` |
| `build-go.yml` | `GoBuild@1` | statique distroless/scratch + CA |
| `build-java.yml` | `JavaBuild@1` | `framework: spring-boot|quarkus`, JRE non-root |
| `build-kotlin.yml` | `KotlinBuild@1` | `framework: ktor|spring-boot|quarkus`, JRE non-root |
| `build-rust.yml` | `RustBuild@1` | distroless cc non-root |
| `build-dotnet.yml` | `DotNetBuild@1` | ASP.NET Core non-root |
| `build-node.yml` | `NodeBuild@1` | Node SSR non-root |
| `build-nextjs.yml` | `NextBuild@1` | Next standalone non-root |
| `build-bun.yml` | `BunBuild@1` | Bun/Elysia non-root |
| `build-static.yml` | `StaticBuild@1` | Caddy non-root, fallback SPA ; sites Hugo détectés via `hugo.toml` et construits avec l'image Hugo épinglée |
| `build-oci.yml` | `ContainerBuild@1` | Containerfile générique contrôlé |
| — | `ReleaseAttest@1` | attestation signée `release.json` |

Toutes les images d'outils et de runtime sont épinglées par digest, les
Containerfiles sont multi-stage et non-root, lisent `$PORT`, exposent
`/healthz` et font confiance au bundle CA
`/etc/minicloud/ca/trust-bundle.pem`. Les helpers `examples/pipelines-tasks/helpers/`
montrent la lecture de `MINICLOUD_SERVICE_CONNECTORS_FILE` et l'obtention d'un
jeton MSI via `IDENTITY_ENDPOINT`/`IDENTITY_HEADER` (ou
`MSI_ENDPOINT`/`MSI_SECRET`).

Des exemples réels et testables pour chaque stack (Python, Go, Java
Spring Boot/Quarkus, Kotlin Ktor/Spring Boot/Quarkus, Rust, .NET, Node, Bun,
Next.js, Hugo et OCI générique) sont fournis dans `examples/pipelines-apps/`,
chacun avec son workflow mince `.forgejo/workflows/build.yml`.

### Accès registre par nom d'hôte propre

Le registre est exposé sous `registry.<platformHost>` (par exemple
`registry.minicloud.ar-philipot.fr`) via l'edge Corvus et l'ingress interne,
avec le profil `registry` (upload jusqu'à 2 Go, pas d'inspection de corps WAF,
timeout 600 s) et TLS public. Toute opération OCI exige un jeton Bearer émis
par le realm `/api/v1/registry/token`. Le déploiement persiste l'endpoint
canonique dans `platform-registry.json` ; les providers workload normalisent
d'éventuelles anciennes références locales vers ce nom d'hôte et génèrent un
authfile pull `0600` scopé. Les builds CI utilisent le même nom avec
vérification TLS standard, sans `--tls-verify=false`.

## Politique CI, OIDC et attestation

Avant d'émettre un jeton push court ou de signer une release, MiniCloud vérifie
le jeton OIDC Forgejo (claims `repository`, `ref`, `sha`, `workflow_ref`,
`ref_protected`) puis lit le fichier workflow au SHA : seul un appel à une tâche
standard à un ref approuvé (`settings.pipelines.approvedRefs`, défaut `v1`)
avec des entrées bornées est acceptée. Comme Forgejo 15/16 émet
`ref_protected=false` même pour une référence protégée, MiniCloud confirme
côté serveur via l'API Forgejo qu'une règle de protection tag/branche couvre la
référence avant d'autoriser le build ou la release. Un workflow alternatif peuvent
s'exécuter dans Forgejo mais ne peut ni obtenir de jeton push standard ni
produire de release auto-déployable.

- `POST /api/v1/tenants/{tenant}/pipelines/ci/authorize` : échange OIDC →
  jeton registry court scopé `push,pull` sur le namespace du projet.
- `POST /api/v1/tenants/{tenant}/pipelines/ci/attest` : vérifie tag protégé
  `v*`, commit, namespace, digest et tâche standard, puis signe `release.json`.

Le déploiement manuel reste toujours possible et audité : image épinglée par
digest via portail, CLI (`resource create/update`), API ou OpenTofu, ou action
`check-release` pour déclencher immédiatement la réconciliation d'une release.

## Contrat workload et release

`compute/container-app` et `web/static` partagent :

- `image` épinglée **ou** `release` (mutuellement exclusifs) ;
- le dépôt public en lecture `minicloud/pipelines-tasks` est l'unique
  exception à la politique Forgejo privée par défaut ; ses workflows
  réutilisables récupèrent la bibliothèque via `actions/checkout`, reçoivent
  `minicloud_url` en entrée bornée et publient l'asset `release.json` attesté ;
- les images du registre interne reçoivent automatiquement un authfile pull
  Podman `0600` scopé (jeton échangé via le realm OCI) et l'unité systemd
  hérite du bundle CA interne pour le pull TLS ;
- `port`, `command`, `args`, `env`, `workingDir`, `user`, `files`, `vault` +
  `secrets`, `probes` (readiness/liveness/startup), `serviceConnectors`,
  `imagePullSecret` ;
- variables runtime injectées (`PORT`, `MINICLOUD_*`, MSI, bundle CA,
  `MINICLOUD_SERVICE_CONNECTORS_FILE`) et authfile registry `0600` ;
- rollout : pull au digest, apply, probe readiness/healthcheck, puis rollback
  automatique vers la dernière image saine en cas d'échec ;
- jobs `workload-release-sync`, `registry-gc` et `image-gc` ; actions
  `check-release` et `restart`.

## Purge automatique et rétention

- Les mises à jour/rollbacks de l'hôte conservent uniquement la release courante
  et la précédente (`releases/`), et `system provider install` ne garde que les
  versions de provider correspondantes ; les snapshots pré-update sont limités
  à 5.
- Le job `image-gc` (planifié automatiquement) supprime les images Podman
  locales non référencées par une ressource/rollback et non utilisées par un
  conteneur actif, en conservant les plus récentes ; les digests des specs,
  outputs, `lastHealthyImage` et `previousImage` sont toujours protégés. Les
  images plateforme et les toolchains OCI épinglées (`internal/images`,
  `scripts/oci-toolchains.env`) sont explicitement protégées par digest et par
  tag, même lorsqu'aucun conteneur ne les utilise à cet instant.
- `registry-gc` est enregistré dans le scheduler avec la rétention du registre.
- Les builds locaux et la CI exécutent systématiquement `scripts/purge-build.sh`
  (dist temporaire, `.svelte-kit`, sortie docs locale, uniquement les images
  Podman dangling) ; `make purge` est disponible manuellement. Les images
  locales utiles (toolchains épinglées, images actives, digests référencés ou
  de rollback, images plateforme) ne sont jamais supprimées par la purge
  automatique.

`release.json` contient version, image, tag, digest, commit, tâche/ref,
builder, dépôt et attestation. Seules les releases publiées stables `v*`
portant une attestation valide et une tâche standard sont déployées
automatiquement ; une image épinglée hors release reste disponible en
break-glass RBAC+audit.

## Exemple OpenTofu et CLI

Voir `examples/webapp-oci/main.tf` pour une application `web/static` en mode
release avec agent PaaS, MSI, serviceConnectors et probes. Équivalents CLI :

```bash
minicloudctl resource create --project delivery --group apps \
  --provider web --type static --name site \
  --spec @site-spec.json
minicloudctl resource action site-uid check-release
minicloudctl resource action agent-uid restart
```

Limites : l'isolation Podman imbriqué doit être validée par un smoke test sur
l'hôte cible ; aucune archive de site n'est stockée par MiniCloud. Le parcours
développeur pédagogique complet (développement web, déploiement, exposition
publique/privée, DB, DB Studio et secrets, avec schémas) est décrit dans
[Parcours développeur](../roles/developers.md).
