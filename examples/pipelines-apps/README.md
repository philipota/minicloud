# Pipelines application examples

Minimal, real applications for every stack supported by
`minicloud/pipelines-tasks`. Each example contains a thin
`.forgejo/workflows/build.yml` calling the approved reusable workflow at `@v1`
with `image: registry.home.lab/acme/prod/<app>` (replace with your tenant,
project and registry hostname).

| Directory | Stack | Task / workflow | Runtime |
| --- | --- | --- | --- |
| `python/` | Python FastAPI | `PythonBuild@1` / `build-python.yml` | python:3.12-slim, uvicorn |
| `go/` | Go net/http | `GoBuild@1` / `build-go.yml` | distroless static |
| `java-spring-boot/` | Java Spring Boot | `JavaBuild@1` / `build-java.yml` (`framework: spring-boot`) | Temurin JRE non-root |
| `java-quarkus/` | Java Quarkus | `JavaBuild@1` / `build-java.yml` (`framework: quarkus`) | Temurin JRE, fast-jar |
| `kotlin-ktor/` | Kotlin Ktor | `KotlinBuild@1` / `build-kotlin.yml` (`framework: ktor`) | Temurin JRE, installDist |
| `kotlin-spring-boot/` | Kotlin Spring Boot | `KotlinBuild@1` / `build-kotlin.yml` (`framework: spring-boot`) | Temurin JRE, bootJar |
| `kotlin-quarkus/` | Kotlin Quarkus | `KotlinBuild@1` / `build-kotlin.yml` (`framework: quarkus`) | Temurin JRE, fast-jar |
| `rust/` | Rust std TCP | `RustBuild@1` / `build-rust.yml` | distroless cc |
| `dotnet/` | ASP.NET Core 9 | `DotNetBuild@1` / `build-dotnet.yml` | aspnet runtime non-root |
| `node/` | Node.js SSR | `NodeBuild@1` / `build-node.yml` | node:22-alpine non-root |
| `bun/` | Bun | `BunBuild@1` / `build-bun.yml` | oven/bun non-root |
| `nextjs/` | Next.js SSR standalone | `NextBuild@1` / `build-nextjs.yml` | node:22-alpine non-root |
| `static-hugo/` | Static site / Hugo | `StaticBuild@1` / `build-static.yml` | Hugo pinned builder + Caddy |
| `generic-oci/` | Controlled Containerfile | `ContainerBuild@1` / `build-oci.yml` | repository-owned multi-stage non-root |

Every app listens on `0.0.0.0:$PORT`, exposes `GET /healthz`, and runs as a
non-root UID. The tasks read `MINICLOUD_SERVICE_CONNECTORS_FILE` and obtain an
MSI token through `IDENTITY_ENDPOINT`/`IDENTITY_HEADER` (or
`MSI_ENDPOINT`/`MSI_SECRET`) with `helpers/`.

## Contract checks

- Never commit secrets, registry credentials, `.env`, `*.tfvars`, Terraform
  state/locks or provider credentials.
- Images are pushed by digest and attested by `ReleaseAttest@1` only for
  protected `v*` tags.
- Every image uses the standardized `registry/tenant/project/app` namespace;
  the registry hostname is never an IP address or implementation port.
