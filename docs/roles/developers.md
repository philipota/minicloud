# Parcours développeur

Cette page est le guide pédagogique du développeur qui crée une application web
sur MiniCloud, la livre avec **MiniCloud Delivery** (Forgejo Actions + registre
OCI + release attestée), l'expose en privé ou en public, l'interagit avec une
base SQL et consomme des secrets sans jamais les manipuler en clair.

Pour la boucle de contribution au code MiniCloud lui-même, voir
[Développer et contribuer](../tutorials/developers.md).

## 1. Vue d'ensemble : du code au workload

```mermaid
flowchart LR
  DEV[Poste développeur<br/>toolchains OCI épinglées] -->|git push tag v*| FORGE[Forgejo dev/git ou git SaaS<br/>privé par défaut]
  FORGE -->|workflow mince OIDC| TASKS[MiniCloud Pipelines Tasks<br/>workflow réutilisable @ref approuvé]
  TASKS -->|jeton push court scopé| REG[MiniCloud Container Registry<br/>registry.host/tenant/project/app]
  TASKS -->|release.json signé| REL[Release Forgejo stable]
  REL -->|workload-release-sync| WL[web/static ou compute/container-app<br/>spec.release]
  REG -->|pull par digest + authfile 0600| WL
  WL -->|healthcheck /healthz| EDGE[Corvus edge + ingress]
  WL -->|serviceConnectors + MSI| DB[(SQL / KeyVault / autres ressources)]
  EDGE --> USERS[Utilisateurs publics ou privés]
```

Les cinq étapes sont toujours les mêmes :

1. **Développer** l'application localement avec les images d'outils épinglées
   (`scripts/oci-toolchains.env`) et le contrat runtime commun.
2. **Publier** le code dans un dépôt Forgejo (privé par défaut) avec un
   workflow mince qui appelle une tâche standardisée approuvée.
3. **Construire et pousser** une image OCI par digest vers le registre
   MiniCloud, sous le namespace `registry.<host>/<tenant>/<project>/<app>`.
4. **Attester** la release (`release.json` signé par MiniCloud) sur un tag
   protégé `v*`.
5. **Déployer** une ressource `web/static` ou `compute/container-app` en mode
   `spec.release` (rollout healthchecké, rollback automatique) ou une image
   épinglée par digest en mode manuel.

## 2. Carte du code

```text
cmd/                       binaires : minicloudd, minicloudctl, minicloud-sidecar
internal/
  server/                  API REST, handlers, auth middleware, portail, OpenAPI
  auth/ identity/          OIDC, jetons, sessions, MFA, applications, gestion identité
  rbac/ audit/             autorisation hiérarchique et journal d'audit
  store/                   ORM Ent, schémas, migrations, requêtes
  catalog/ providers/      catalogue de ressources et backends de services
  controller/              boucle de réconciliation, opérations, auto-heal
  runtime/                 contrats et backend local-systemd-podman
  msi/ tlssidecar/ pki/    sidecars et PKI interne
  dnsserver/ ddns/ ingress/ réseau, DNS, ACME et reverse proxy
  workload/ releases/      socle workload OCI commun, releases et rollout
  pipelines/ registry/     agents CI, politique OIDC, registre OCI et tokens
  secrets/ keyvault/ vault/ transit/ pq/ configcrypt/  chiffrement
  backup/ lifecycle/ host/ sauvegardes et cycle de vie de l'hôte
  dbstudio/ cloudcompat/   Database Studio et surfaces de compatibilité
portal/                    SPA SvelteKit + TypeScript + Tailwind embarquée
provider-opentofu/         provider Terraform/OpenTofu (module Go séparé)
sdk/go/minicloudauth/      client OIDC Go
examples/                  homelab OpenTofu, clients API, exemples par stack
docs/                      documentation publiée sur GitHub Pages
```

Le graphe de code Graphify est maintenu dans `graphify-out/` ; voir
`AGENTS.md` pour ses commandes.

## 3. Développement web

### 3.1 Choisir une stack et le contrat runtime

Chaque exemple réel de `examples/pipelines-apps/` est un projet minimal complet
avec son workflow `.forgejo/workflows/build.yml` :

| Stack | Exemple | Tâche standard | Image runtime |
| --- | --- | --- | --- |
| Python / FastAPI | `examples/pipelines-apps/python` | `PythonBuild@1` | Python slim non-root, uvicorn |
| Go | `examples/pipelines-apps/go` | `GoBuild@1` | binaire statique distroless |
| Java Spring Boot | `examples/pipelines-apps/java-spring-boot` | `JavaBuild@1` (`framework: spring-boot`) | Temurin JRE non-root |
| Java Quarkus | `examples/pipelines-apps/java-quarkus` | `JavaBuild@1` (`framework: quarkus`) | Temurin JRE fast-jar |
| Kotlin Ktor | `examples/pipelines-apps/kotlin-ktor` | `KotlinBuild@1` (`framework: ktor`) | Temurin JRE installDist |
| Kotlin Spring Boot | `examples/pipelines-apps/kotlin-spring-boot` | `KotlinBuild@1` (`framework: spring-boot`) | Temurin JRE bootJar |
| Kotlin Quarkus | `examples/pipelines-apps/kotlin-quarkus` | `KotlinBuild@1` (`framework: quarkus`) | Temurin JRE fast-jar |
| Rust | `examples/pipelines-apps/rust` | `RustBuild@1` | distroless cc |
| .NET ASP.NET Core | `examples/pipelines-apps/dotnet` | `DotNetBuild@1` | aspnet runtime non-root |
| Node.js SSR | `examples/pipelines-apps/node` | `NodeBuild@1` | Node 22 Alpine non-root |
| Bun | `examples/pipelines-apps/bun` | `BunBuild@1` | Bun épinglé non-root |
| Next.js SSR | `examples/pipelines-apps/nextjs` | `NextBuild@1` | Node 22 standalone non-root |
| Site statique / Hugo | `examples/pipelines-apps/static-hugo` | `StaticBuild@1` | Hugo épinglé → Caddy non-root |
| OCI générique | `examples/pipelines-apps/generic-oci` | `ContainerBuild@1` | Containerfile contrôlé multi-stage non-root |

Le contrat commun à toutes les applications est volontairement petit :

- écouter sur **`0.0.0.0:$PORT`** (la variable `PORT` est injectée au runtime) ;
- exposer **`GET /healthz`** qui répond `200` quand l'application est prête ;
- tourner en **utilisateur non-root** (UID 10001 ou 65532 selon l'image) ;
- lire le bundle CA interne via `SSL_CERT_FILE` / `NODE_EXTRA_CA_CERTS` /
  `REQUESTS_CA_BUNDLE` / `CURL_CA_BUNDLE` (déjà défini dans les images
  standardisées, monté à `/etc/minicloud/ca/trust-bundle.pem`) ;
- ne jamais embarquer de secret dans l'image, le dépôt ou les logs.

### 3.2 Workflow mince et borné

Un projet ne duplique jamais la logique de build. Il déclare un workflow mince
qui appelle une tâche standardisée à un ref approuvé (`@v1` par défaut) :

```yaml
name: build
enable-openid-connect: true
on:
  push:
    tags: ['v*']
permissions:
  contents: write
  id-token: write
env:
  MINICLOUD_URL: https://minicloud.ar-philipot.fr
jobs:
  build:
    enable-openid-connect: true
    uses: minicloud/pipelines-tasks/.forgejo/workflows/build-nextjs.yml@v1
    with:
      minicloud_url: https://minicloud.ar-philipot.fr
      image: registry.minicloud.ar-philipot.fr/acme/prod/web
      node_version: "22"
      port: "8080"
```

Pour un site Hugo, utiliser `build-static.yml` : la tâche `StaticBuild@1`
détecte `hugo.toml`, construit `public/` avec l'image Hugo épinglée, puis
packe le résultat dans l'image Caddy non-root (fallback `.html`, page 404
personnalisée, `/healthz`).

Ce qui est garanti par la frontière MiniCloud :

- l'image doit être dans le namespace `registry.<host>/<tenant>/<project>/<app>`
  (le nom d'hôte du registre est un vrai nom, jamais une IP ni un port) ;
- seules les tâches standardisées à un ref approuvé reçoivent un jeton push
  court et une attestation ; un workflow maison s'exécute dans Forgejo mais ne
  peut pas produire de release auto-déployable ;
- `ref_protected` est revérifié côté serveur via l'API Forgejo (Forgejo 15
  émet parfois `false` pour une protection réelle) ;
- les inputs sont validés par schéma (versions, `framework`, booléens, port,
  chemins, tags) et aucun `run` arbitraire n'est accepté dans le workflow
  appelant.

### 3.3 Boucle locale

Utiliser les mêmes images OCI que la CI, sans installer de toolchain sur
l'hôte. Exemple Hugo (site ar-philipot.fr) :

```bash
cd site
podman run --rm -v "$PWD:/src:Z" -w /src \
  ghcr.io/gohugoio/hugo:v0.174.0@sha256:1fc4ed8bcea9bded61894cfa1438c7b726bdcf03fa9202596b2e677a28d7df75 \
  hugo --minify --panicOnWarning
python3 scripts/check_site.py
```

Pour contribuer à MiniCloud lui-même :

```bash
make portal-install portal-check portal-build
make build
make test
make vet
make provider-test
make ci
```

Toutes les toolchains sont exécutées depuis les images OCI épinglées de
`scripts/oci-toolchains.env`. La purge des artefacts de build est automatique
(`scripts/purge-build.sh`) et `image-gc` protège les toolchains épinglées, les
images plateforme et les images actives/rollback.

## 4. Déploiement avec release attestée

### 4.1 Chaîne de publication

```mermaid
sequenceDiagram
  participant F as Forgejo (Actions + OIDC)
  participant T as Pipelines Tasks
  participant M as MiniCloud API
  participant R as Container Registry
  participant W as Workloads (web/static, container-app)

  F->>T: workflow_call @ref approuvé (OIDC)
  T->>M: POST /pipelines/ci/authorize + assertion OIDC
  M->>F: vérifie protection tag/branche + workflow au SHA
  M-->>T: jeton push court (scope repository:tenant/project/app)
  T->>R: build + push par digest (authfile 0600)
  T->>M: POST /pipelines/ci/attest (tag, digest, version)
  M-->>T: release.json signé (HMAC attestation)
  T->>F: publie release stable v* + asset release.json
  W->>F: workload-release-sync lit release.json
  W->>R: pull par digest (authfile pull automatique scopé)
  W->>W: apply, probe /healthz, rollback si échec
```

`release.json` contient `version`, `image`, `tag`, `digest`, `sourceCommit`,
`commit`, `task`, `taskRef`, `builder`, `repository` et `attestation`. Seules
les releases publiées, non-draft, non-prerelease, de tag `v*`, avec tâche
standard et attestation valide sont déployées automatiquement.

Exemple de ressource `web/static` en mode release :

```hcl
resource "minicloud_resource" "site" {
  project        = "homelab"
  resource_group = "apps"
  provider_type  = "web"
  type           = "static"
  name           = "site"
  plan           = "small"
  spec = jsonencode({
    host = "ar-philipot.fr"
    exposure = "public"
    release = {
      forge      = "forgejo"
      repository = "homelab-user/arp-static-website"
      asset      = "release.json"
      track      = "stable"
    }
    probes = { path = "/healthz" }
  })
}
```

Le déclenchement immédiat se fait par l'action standard
`minicloudctl resource action <uid> check-release` (ou portail/OpenTofu). Le
rollout :

1. pull de l'image au digest avec authfile `0600` (jamais de tag mutable) ;
2. application de l'unité systemd/Podman (court redémarrage) ;
3. probe readiness/healthcheck sur `/healthz` ;
4. en cas d'échec, restauration de `lastHealthyImage`, redémarrage et
   vérification ; le digest fautif est mémorisé avec backoff ;
5. audit et outputs expurgés (`imageDigest`, `releaseTag`, `releaseVersion`,
   `lastHealthyImage`).

Un opérateur autorisé peut toujours déployer une image épinglée par digest
(`spec.image = "registry.<host>/<tenant>/<project>/<app>@sha256:..."`) en
break-glass RBAC + audit, sans CI. `spec.image` et `spec.release` sont
mutuellement exclusifs.

## 5. Exposition publique ou privée

**Privé par défaut** : un workload sans `exposure: "public"` n'est pas routé
depuis Internet. Il reste joignable par son endpoint interne
(`https://<nom>.<tenant>.<projet>.<internalDomain>:<port>`) via l'ingress
interne et la PKI MiniCloud, sans certificat public.

```mermaid
flowchart TB
  subgraph Public[Internet]
    U[Utilisateur]
  end
  subgraph Edge[Corvus edge + MiniCloud ingress]
    C[TLS ACME public<br/>WAF, rate limit, profils browser/static/service/registry]
    I[Ingress interne<br/>routes par Host, CA interne]
  end
  subgraph Private[Pods rootless]
    A[web/static public<br/>exposure: public + host]
    P[container-app privé<br/>exposure: private]
    R[Container Registry<br/>registry.host]
  end
  U -->|HTTPS 443| C --> I --> A
  U -.->|https://nom.tenant.projet.home.lab| I
  I --> P
  U -->|HTTPS + jeton OCI obligatoire| C
  C -->|profil registry, blobs 2 Go| R
```

- **public** : `spec.exposure: "public"` + `spec.host` (DNS pointant vers
  l'edge). Le profil edge est choisi selon le type/les overrides (`browser`,
  `static`, `service`, `upload`, `streaming`, `registry`). Le certificat public
  est obtenu par ACME (DNS-01 OVH) ; aucun secret n'est exposé aux clients.
- **privé** : pas de `host` public ni de route Internet. Les applications
  joignent les autres services par leurs noms internes, avec vérification TLS
  via `/etc/minicloud/ca/trust-bundle.pem`.
- **registre OCI** : nom canonique `registry.<platformHost>` (ex.
  `registry.minicloud.ar-philipot.fr`), routé via l'edge et l'ingress avec le
  profil `registry` (gros layers, pas d'inspection WAF), TLS public et **auth
  OCI par jeton obligatoire** pour tout pull/push. Les noms d'images ne
  contiennent jamais d'adresse IP ni de port d'implémentation ; les images
  locales/poussées sont toujours référencées par digest.
- **politique des dépôts** : les dépôts Forgejo sont privés par défaut.
  `minicloud/pipelines-tasks` est l'unique dépôt public en lecture (requis
  pour les workflows réutilisables inter-dépôts) et ne contient aucun secret.

## 6. Secrets, identité et Service Connectors

Principe : **aucun secret en clair dans les specs, variables d'environnement,
images, logs, audits ou réponses**. Les secrets vivent dans **KeyVault** et sont
projetés uniquement là où une ressource les déclare.

```mermaid
flowchart LR
  KV[KeyVault<br/>versions + enveloppe Tink] -->|secretRef / projection 0600| POD[Pod workload]
  MSI[Sidecar MSI<br/>certificat court par pod] -->|jeton court| POD
  POD -->|API locale IDENTITY_ENDPOINT| MSI
  POD -->|appel API authentifié jeton MSI| MC[minicloudd<br/>RBAC + audit]
  MC -->|réponse/lease court| POD
  CONN[serviceConnectors.json<br/>outputs non sensibles] --> POD
```

- **KeyVault** : déclarer un coffre (`security/keyvault`), y stocker les
  secrets, puis référencer `vault` + `secrets` dans la spec du workload. La
  projection monte les fichiers/secrets avec des permissions restrictives
  (`0600`) et n'expose jamais la valeur dans les outputs ou l'audit.
- **MSI (Managed Identity)** : attacher `minicloud_resource_identity` au
  workload ; le sidecar fournit `IDENTITY_ENDPOINT`/`IDENTITY_HEADER` (ou
  `MSI_ENDPOINT`/`MSI_SECRET`). Le code obtient un jeton court et appelle
  l'API MiniCloud (KeyVault, SQL, credentials DB, etc.) avec les permissions
  RBAC de l'identité. Exemples : `examples/python/msi_mariadb`,
  `examples/node/msi-client`, `examples/clients/`.
- **Service Connectors** : `serviceConnectors = [{ name = "db", resource = "orders" }]`
  écrit uniquement les **outputs non sensibles** (hôte/port interne, nom de
  base, bucket, URL KeyVault…) dans
  `MINICLOUD_SERVICE_CONNECTORS_FILE=/run/minicloud/service-connectors.json`.
  Aucun droit n'est accordé implicitement : l'identité et les rôles RBAC
  restent explicites. Helpers d'exemple : `examples/pipelines-tasks/helpers/`.
- **Credentials DB courts** : pour un accès SQL applicatif, préférer un lease
  court (`credentials:issue`, TTL borné 30 s à 24 h, rotation/révocation) ou
  `credentialMode: "lease"` dans la spec SQL. Le mot de passe n'est renvoyé
  qu'une fois à l'émission/rotation et jamais relu.
- **Bonne pratique CI** : le workflow n'écrit aucun secret ; il reçoit un jeton
  OIDC Forgejo et l'échange contre un jeton push registry court scopé.

## 7. Interaction avec une base de données et DB Studio

### 7.1 Déclarer la base et la consommer

```hcl
resource "minicloud_resource" "orders_db" {
  project        = "homelab"
  resource_group = "apps"
  provider_type  = "sql"
  type           = "postgresql"
  name           = "orders"
  plan           = "small"
  spec = jsonencode({
    database = "orders"
    users = [
      { name = "app", credentialMode = "lease" }
    ]
  })
}

resource "minicloud_resource" "api" {
  project        = "homelab"
  resource_group = "apps"
  provider_type  = "compute"
  type           = "container-app"
  name           = "orders-api"
  plan           = "small"
  spec = jsonencode({
    image = "registry.minicloud.ar-philipot.fr/homelab/homelab/orders@sha256:<digest>"
    exposure = "private"
    serviceConnectors = [
      { name = "db", resource = "orders" }
    ]
    probes = { path = "/healthz" }
  })
}
```

Au runtime, l'application lit `MINICLOUD_SERVICE_CONNECTORS_FILE` pour obtenir
l'hôte/port/base internes, puis ouvre une connexion TLS vérifiée avec le bundle
CA (`sslmode=verify-full` pour PostgreSQL, `tls=true` pour MariaDB) et un
credential court via MSI (`credentials:issue`) ou le mode `lease`. Ne jamais
écrire l'utilisateur/mot de passe admin dans la spec, le dépôt ou les logs.

### 7.2 Voir le schéma de base dans MiniCloud Database Studio

**MiniCloud Database Studio** (LibreDB) permet à un utilisateur autorisé de
consulter les bases SQL auxquelles il a droit **sans configurer de connexion
ni voir de mot de passe dans le navigateur** :

```mermaid
flowchart LR
  U[Utilisateur autorisé] -->|OIDC + SSO| S[LibreDB Studio<br/>db.tenant.domaine]
  S -->|lit la gouvernance bridge| G[(PostgreSQL gouvernance<br/>dbstudio-db)]
  M[minicloudd] -->|publie connexions + grants<br/>scelle les mots de passe lsb1| G
  M -->|provisionne utilisateur SQL read-only| DB[(Base applicative<br/>orders)]
  S -->|connexion serveur read-only| DB
  S -->|schéma, tables, colonnes, requêtes| U
```

Mise en place :

1. déclarer la base SQL applicative (ressource `sql/postgresql` ou
   `sql/mariadb`) avec ses tables/schéma créés par les migrations ou un script
   d'init (par défaut les tables sont visibles dans le schéma `public` de la
   base applicative) ;
2. déployer le service `dbstudio/studio` (`governanceDatabase = "dbstudio-db"`),
   sa base de gouvernance `sql/postgresql` `dbstudio-db` et le DNS/ingress
   `db.<tenant>.<domaine>` (voir `examples/homelab/platform/main.tf`) ;
3. accorder `shared/dbstudio/use` (tenant) et `databases/read` (ressource ou
   projet) aux utilisateurs/groupes concernés ;
4. l'utilisateur ouvre **Portail → Services plateforme → MiniCloud Database
   Studio → Ouvrir DB Studio** (ou `https://db.<tenant>.<domaine>`), s'y
   authentifie par OIDC, sélectionne la connexion correspondant à la base et
   consulte le schéma, les tables et les données en lecture seule.

Détails d'exploitation, rotation de la clé de scellement, révocation et
dépannage : [MiniCloud Database Studio](../operations/libredb-studio.md).
La base de gouvernance `dbstudio-db` est automatiquement exclue des connexions
affichées ; les mots de passe read-only sont scellés `lsb1` et ne transitent
jamais en clair vers le navigateur.

## 8. Sécurité, RBAC et audit

- **Moindre privilège** : les permissions RBAC sont portées par les rôles et
  groupes (`owner`/`contributor`/`operator`/`reader` ou rôles personnalisés) ;
  une identité managée ne reçoit que les actions nécessaires (ex.
  `databases/read`, `credentials/issue`, `shared/dbstudio/use`).
- **Audit** : chaque mutation, émission de jeton registry, autorisation CI,
  attestation, projection de secret ou rollout est journalisée sans secret
  (`registry.token.issue`, `pipelines.ci.authorize`, `pipelines.ci.attest`,
  `credentials.issue`, `jobs.run`, etc.).
- **Hygiène des secrets** : ne jamais committer `.env`, `*.tfvars`, clés,
  locks/états Terraform, credentials provider ou authfiles. Utiliser
  `scripts/scan-secrets.sh .` et les secrets Forgejo/KeyVault.
- **Dépôts privés** : Forgejo force les dépôts privés par défaut ; ne jamais
  rendre public un dépôt contenant du code métier ou des secrets. Seul
  `minicloud/pipelines-tasks` (bibliothèque de tâches sans secret) est public
  en lecture.
- **CI non fiable** : les agents utilisent un Podman rootless imbriqué isolé
  (stockage/socket internes, pas de socket hôte, jamais `--privileged`), des
  workspaces éphémères, des jetons courts et une politique serveur qui refuse
  les workflows non standard.
- **Purge/GC** : `scripts/purge-build.sh` ne supprime que les artefacts
  temporaires et images dangling ; `image-gc` protège les images actives, les
  digests référencés/rollback, les images plateforme et toutes les toolchains
  OCI épinglées ; `registry-gc` conserve les digests référencés.

## 9. Qualité, tests et conventions

- Go : `make test`, `make vet`, `make provider-test` via images OCI Go.
- Portail : `make portal-check portal-build portal-test`.
- Exemples par stack : chaque dossier de `examples/pipelines-apps/` se construit
  avec son Containerfile standard et expose `/healthz` ; vérifier localement
  ou par le pipeline avant de taguer.
- Site Hugo : `hugo --minify --panicOnWarning` + `python3 scripts/check_site.py`.
- Avant PR : `./scripts/ci_local.sh`, `./scripts/scan-secrets.sh .`, aucun
  secret/état/lock dans le diff, documentation et exemples mis à jour.

Conventions : code Go idiomatique, erreurs explicites, timeouts/contextes
respectés, contrats `/api/v1` stables, aucune régression sur les surfaces
API/CLI/portail/OpenTofu, mise à jour de la documentation quand un contrat
change. Voir [CONTRIBUTING.md](https://github.com/philipota/minicloud/blob/main/CONTRIBUTING.md)
et [SECURITY.md](https://github.com/philipota/minicloud/blob/main/SECURITY.md).

## 10. Documents liés

- [Développer et contribuer — tutoriel](../tutorials/developers.md)
- [MiniCloud Delivery — ops et référence](../operations/delivery.md)
- [MiniCloud Database Studio](../operations/libredb-studio.md)
- [Credentials de bases de données](../operations/database-credentials.md)
- [KeyVault, projection de secrets et rotation](../operations/secret-projection.md)
- [Clients API multilingues](../examples/api-clients.md)
- [Utilisation CLI/API/OpenTofu](../usage.md)
- [Architecture — vue d'ensemble](../architecture-overview.md)
- [Référence technique](../architecture.md)
- [Patrons d'intégration et schémas ops/dev](../architecture-patterns.md)
- [Compatibilité SDK](../compatibility/cloud-sdk-matrix.md)
- [MSAL / identité](../compatibility/msal-cloud-identity.md)
