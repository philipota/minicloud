# Exemples MiniCloud

## Déploiement OpenTofu

- [`homelab/`](homelab/README.md) : exemple OpenTofu complet en deux couches
  (`bootstrap/` pour l'hôte, `platform/` pour tout le tenant : identité, rôles,
  applications OIDC, secrets KeyVault, SQL, S3, DNS, Git/Forgejo, Drive,
  Notify, Messaging, VPN, Web/Container App, sauvegardes et réglages). Guide
  détaillé : [`docs/examples/homelab.md`](../docs/examples/homelab.md).

## Clients API (service principal)

- [`clients/`](clients/README.md) : clients exécutables en **Python**, **Java**,
  **C#**, **Go** et **TypeScript** pour appeler l'API MiniCloud avec les
  variables neutres `MINICLOUD_*`. Documentation :
  [`docs/examples/api-clients.md`](../docs/examples/api-clients.md).

## Managed Identity dans un pod

- [`python/msi_mariadb/`](python/msi_mariadb/README.md) : acquisition de jeton
  MSI avec le SDK MSAL Python et le sidecar local ;
- [`node/msi-client/`](node/msi-client/README.md) : appel HTTP direct du sidecar
  MSI compatible IMDS/App Service depuis Node.js.

## Delivery — applications par stack

- [`pipelines-tasks/`](pipelines-tasks/README.md) : bibliothèque de tâches
  standardisées (`minicloud/pipelines-tasks`) — workflows réutilisables et
  actions composites pour toutes les stacks ;
- [`pipelines-apps/`](pipelines-apps/README.md) : exemples réels prêts à
  livrer (Python, Go, Java Spring Boot/Quarkus, Kotlin Ktor/Spring
  Boot/Quarkus, Rust, .NET, Node, Bun, Next.js, Hugo, OCI générique) avec
  workflow mince `.forgejo/workflows/build.yml`.

## MiniCloud Database Studio

- [`libredb-studio/`](libredb-studio/README.md) : exemple de configuration et
  de gouvernance SQL pour LibreDB Studio.
