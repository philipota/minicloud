# Matrice de conformité des ressources MiniCloud

Cette matrice est vérifiée par `internal/integration/conformance_test.go`. Chaque type
visible du catalogue doit avoir une ligne complète. Les tâches de migration mettent à
jour la colonne « Remplacement legacy » et retirent les types sortis du catalogue public.

| Type | TLS | MSI/SPN | Secrets | Actions/backup | Protocoles/endpoints | Moteur/OSS | Remplacement legacy | Tests |
|---|---|---|---|---|---|---|---|---|
| `cache/valkey` | TLS via sidecar interne | Env MSI/trust bundle injectée | Mot de passe généré en secretRef | `backup`, `restore`, `rotate-secret`, `restart` | Cache RESP TCP interne | Valkey | Remplace `db/redis` (alias caché, aucune marque Redis publique) | `TestProvidersCatalogSpecsSecretsAndPlan`, `TestServiceVerticalsCatalogAndDNS` |
| `cache/memcached` | TLS via sidecar interne | Env MSI/trust bundle injectée | Aucun secret durable | `restart` | Cache Memcached TCP interne | Memcached | Nouveau, éphémère sans port public | `TestServiceVerticalsCatalogAndDNS` |
| `storage/s3` | TLS via sidecar + CA interne | Env MSI/trust bundle injectée | Credentials MinIO générés | `rotate-secret` | S3 HTTP interne | MinIO | Alias caché de `storage/object` | `TestS3ProviderBucketsReconcileAndRemoval` |
| `storage/object` | TLS via sidecar + CA interne | Env MSI/trust bundle injectée | Credentials MinIO générés | `backup`, `restore`, `rotate-secret`, `restart` | S3 + Blob REST (même MinIO) | MinIO unique | Remplace `storage/s3` en public | `TestS3ProviderBucketsReconcileAndRemoval`, `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `sql/postgresql` | TLS natif PostgreSQL, reload CA | Env MSI/trust bundle + auth MSI cible | Mot de passe généré + secretRefs ; `credentialMode: lease` via broker court (≤ 24 h) | `backup`, `restore`, `rotate-secret`, `restart` | PostgreSQL wire TLS | PostgreSQL | `db/postgresql` caché | `TestSQLProviderUsersDatabasesAndRedis`, `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `sql/mariadb` | TLS natif MariaDB + CA interne | Env MSI/trust bundle injectée | Mot de passe généré + secretRefs ; `credentialMode: lease` via broker court (≤ 24 h) | `backup`, `restore`, `rotate-secret`, `restart` | Protocole MariaDB wire TLS | MariaDB 11.4 | Remplace `sql/mysql` (alias caché de migration, aucune image MySQL exposée) | `TestSQLProviderMySQLAndInvalidNames`, `TestManagedServiceSpecSchemasAreStrict` |
| `storage/drive` | TLS via sidecar interne | Env MSI/trust bundle + OIDC | Admin/OIDC en secretRefs | `backup`, `restore`, `rotate-secret`, `restart` | HTTP/WebDAV + OIDC | Sync-in | Complété par `shared/drive` (MiniCloud Drive, comptes auto) | `TestDriveAdminDeclarative`, `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `office/eurooffice` | TLS via sidecar interne | Env MSI/trust bundle + secret JWT en variable `JWT_SECRET` | Secret JWT Euro-Office depuis KeyVault (env `JWT_SECRET`) | `backup`, `restore`, `restart` | HTTP Office/WOPI interne | Euro-Office Document Server 9.3.1 | Suite bureautique collaborative Euro-Office pour l'édition Drive | `TestEuroOfficeDocumentServerProviderApply` |
| `dev/git` | TLS via sidecar interne | Env MSI/trust bundle + OIDC | Secret Forgejo généré | `backup`, `restore`, `rotate-secret`, `restart` | HTTP/Git TLS | Forgejo | — | `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `web/static` | TLS via sidecar interne | Env MSI/trust bundle injectée | Aucun secret applicatif, secrets via KeyVault/release | `backup`, `restore`, `restart`, `check-release` | HTTP interne | Caddy | `/usr/share/caddy` | `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `messaging/broker` | TLS natif/sidecar CA interne, aucune publication claire ; stream public MQTT TLS `8883` (Corvus + bridge L4 TLS CA interne ou passthrough TLS MiniCloud) ; MQTT over WebSocket TLS via ingress | Env MSI/trust bundle + MSI/SPN cible | Users/clients en secretRefs | `backup`, `restore`, `rotate-secret`, `restart` | AMQP 1.0, JMS, MQTT 5, MQTT WebSocket TLS, Core | ActiveMQ Artemis | `messaging/artemis` consolidé ; NATS/Mosquitto retirés | `TestMessagingBrokerDeclarativeArtemisMQTTTLSAndWebSocketOutputs`, `TestMessagingProviderUsersAddressesAndBackup`, `TestMessagingProviderUsersQueuesTopicsAndRemoval` |
| `network/vpn` | TLS via sidecar interne | Env MSI/trust bundle injectée | Clés peers en secretRefs | `backup`, `restore`, `rotate-secret`, `restart` | WireGuard + HTTP admin | wg-easy | — | `TestVPNProviderPeersAndBackup`, `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `network/dns-zone` | TLS ingress/interne | API RBAC/MSI/SPN | Aucun secret | `put-record`, `delete-record` | DNS autoritaire UDP/TCP | Go natif | — | `TestBackendConformanceVaultDNSNotify` |
| `compute/container-app` | TLS via sidecar interne | MSI côté pod + trust bundle | secretRefs/KeyVault, imagePullSecret | `backup`, `restore`, `rotate-secret`, `restart`, `check-release` | HTTP interne/public | OCI/Podman | — | `TestContainerAppProviderInternalTLSAndFiles` |
| `pipelines/agent` | TLS via sidecar interne | Env MSI/trust bundle + identité runner | UUID/jeton runner en secretRefs uniquement | `restart` | Forgejo Runner + Podman rootless imbriqué | Forgejo Runner 13 | Nouveau, agent PaaS dédié `dev/git` | `TestPipelinesAgentApplyReusesRunnerAndDeprovisionRegistersDelete`, `TestPipelinesSaaSUsesGitBridgeAndReusesRegistrations` |
| `security/keyvault` | TLS ingress interne | MSI/SPN + RBAC | AES-GCM natif versionné | `put-secret`, `rotate-secret` | HTTP API interne, data plane Cloud cible | Natif MiniCloud | Vaultwarden supprimé | `TestBackendConformanceVaultDNSNotify` |
| `dbstudio/studio` | TLS via sidecar interne | OIDC MiniCloud Identity + RBAC par `sub` | Rôles PostgreSQL, clé de scellement, secret OIDC et DSN en secretRefs | `restart`, `backup`, `restore` | HTTP Studio + PostgreSQL de gouvernance TLS | LibreDB Studio 2.5.0 + PostgreSQL 17 | Remplace le déploiement externe manuel ; `dbstudio_db` fournit la base de gouvernance | `TestDBStudioProviderDeploysStudioWithGovernancePostgres` |
| `notify/notify` | TLS ingress interne | MSI/SPN + RBAC | Aucun secret stocké en clair | `put-channel`, `delete-channel`, `publish`, `clear-messages`, `restart` | HTTP API interne | Natif MiniCloud | `notify/gotify` caché | `TestBackendConformanceVaultDNSNotify`, `TestNotifyProviderChannelsAndMessages` |

## Politique de credentials courts (`credentialMode`)

Le champ de spec optionnel `credentialMode` (`"lease" | "static"`) contrôle la
durée de vie des credentials applicatifs générés. `"static"` (défaut) préserve le
comportement historique : un mot de passe longue durée est généré et conservé dans
une référence de secret. `"lease"` privilégie un credential court (lease broker,
≤ 24 h) ou une passerelle de jetons MSI, sans nouveau mot de passe applicatif
longue durée :

- `sql/postgresql` et `sql/mariadb` réconcilient `credentialMode: "lease"` via le
  broker de credentials (lease court appliqué au moteur, révoqué et supprimé à la
  rotation/au retrait). `passwordSecret` et les mots de passe générés statiques
  restent acceptés pour la compatibilité.
- `cache/*`, `storage/*` et `messaging/*` utilisent la passerelle de jetons MSI/SPN
  (déjà câblée dans le plan de contrôle) comme chemin court ; le provider rejette
  `credentialMode: "lease"` (non réconciliable directement) au lieu de créer un
  mot de passe longue durée.
