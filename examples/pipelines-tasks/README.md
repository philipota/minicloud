# MiniCloud Pipelines Tasks

Public read-only build task library published as `minicloud/pipelines-tasks`.
Projects call a thin workflow referencing an approved ref (default `v1`); no
build logic is duplicated in application repositories.

## Reusable workflows

`.forgejo/workflows/build-{python,go,java,kotlin,rust,dotnet,node,nextjs,bun,static,oci}.yml`
map to `PythonBuild@1`, `GoBuild@1`, `JavaBuild@1`, `KotlinBuild@1`,
`RustBuild@1`, `DotNetBuild@1` (.NET), `NodeBuild@1`, `NextBuild@1`, `BunBuild@1`,
`StaticBuild@1` (Hugo sites are detected from `hugo.toml` and built with the pinned Hugo image) and `ContainerBuild@1`. `ReleaseAttest@1` signs the attested
`release.json` for a protected `v*` tag.

## Contract

- Inputs are bounded: `image` must be `registry/tenant/project/app`; versions,
  `framework` (`spring-boot|quarkus`, Kotlin adds `ktor`), `native`, `spa`,
  `port`, paths and tags are validated by MiniCloud CI policy.
- Every Containerfile is multi-stage, runs as a non-root UID, reads `$PORT`,
  exposes `GET /healthz` and trusts the runtime CA bundle mounted at
  `/etc/minicloud/ca/trust-bundle.pem`.
- Pushed images are immutable digests. The CI task exchanges the Forgejo OIDC
  assertion with MiniCloud (`/api/v1/tenants/{tenant}/pipelines/ci/authorize`)
  for a short-lived, repository-scoped registry push credential, then asks
  `/pipelines/ci/attest` for a signed `release.json` bound to repository, tag,
  commit, digest and approved task/reference.
- No long-lived registry credentials are stored in repositories or workflows.
- Runtime helpers (`helpers/`) demonstrate `serviceConnectors` reading from
  `MINICLOUD_SERVICE_CONNECTORS_FILE` and MSI acquisition through the standard
  `IDENTITY_ENDPOINT`/`IDENTITY_HEADER` (or `MSI_ENDPOINT`/`MSI_SECRET`)
  variables for Python, Node/Bun and shell-based stacks.

## Example caller

```yaml
on:
  push:
    tags: ['v*']
permissions:
  contents: read
  id-token: write
jobs:
  build:
    uses: minicloud/pipelines-tasks/.forgejo/workflows/build-nextjs.yml@v1
    with:
      minicloud_url: https://minicloud.example.test
      image: registry.home.lab/acme/prod/web
      node_version: "22"
```
