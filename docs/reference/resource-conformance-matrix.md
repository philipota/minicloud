# Matrice de conformité des ressources MiniCloud

Cette matrice est vérifiée par `internal/integration/conformance_test.go`. Chaque type
visible du catalogue doit avoir une ligne complète. Les tâches de migration mettent à
jour la colonne « Remplacement legacy » et retirent les types sortis du catalogue public.

| Type | TLS | MSI/SPN | Secrets | Actions/backup | Protocoles/endpoints | Moteur/OSS | Remplacement legacy | Tests |
|---|---|---|---|---|---|---|---|---|
| `db/redis` | TLS via sidecar interne | Env MSI/trust bundle injectée | Mot de passe généré en secretRef | `flush`, `rotate-secret`, `restart` | Cache TCP interne | Valkey | Remplacé par `cache/valkey` (Redis retiré du public) | `TestProvidersCatalogSpecsSecretsAndPlan`, `TestBackendConformanceVaultDNSNotify` |
| `storage/s3` | TLS via sidecar + CA interne | Env MSI/trust bundle injectée | Credentials MinIO générés | `rotate-secret` | S3 HTTP interne | MinIO | Devient alias compatible de `storage/object` (S3 + Blob) | `TestS3ProviderBucketsReconcileAndRemoval`, `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `sql/postgresql` | TLS natif PostgreSQL, reload CA | Env MSI/trust bundle + auth MSI cible | Mot de passe généré + secretRefs | `backup`, `restore`, `rotate-secret`, `restart` | PostgreSQL wire TLS | PostgreSQL | `db/postgresql` caché | `TestSQLProviderUsersDatabasesAndRedis`, `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `sql/mariadb` | TLS natif MariaDB + CA interne | Env MSI/trust bundle injectée | Mot de passe généré + secretRefs | `backup`, `restore`, `rotate-secret`, `restart` | Protocole MariaDB wire TLS | MariaDB 11.4 | Remplace `sql/mysql` (alias caché de migration, aucune image MySQL exposée) | `TestSQLProviderMySQLAndInvalidNames`, `TestManagedServiceSpecSchemasAreStrict` |
| `storage/drive` | TLS via sidecar interne | Env MSI/trust bundle + OIDC | Admin/OIDC en secretRefs | `backup`, `restore`, `rotate-secret`, `restart` | HTTP/WebDAV + OIDC | Sync-in | Complété par `shared/drive` (MiniCloud Drive, comptes auto) | `TestDriveAdminDeclarative`, `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `dev/git` | TLS via sidecar interne | Env MSI/trust bundle + OIDC | Secret Forgejo généré | `backup`, `restore`, `rotate-secret`, `restart` | HTTP/Git TLS | Forgejo | — | `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `web/static` | TLS via sidecar interne | Env MSI/trust bundle injectée | Aucun secret applicatif | `backup`, `restore`, `restart` | HTTP interne | nginx | — | `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `messaging/broker` | TLS via sidecar interne | Env MSI/trust bundle + MSI/SPN cible | Users/clients en secretRefs | `backup`, `restore`, `rotate-secret`, `restart` | AMQP 1.0, JMS, MQTT 5, Core | ActiveMQ Artemis | `messaging/artemis` consolidé ; NATS/Mosquitto retirés | `TestMessagingProviderUsersAddressesAndBackup`, `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `network/vpn` | TLS via sidecar interne | Env MSI/trust bundle injectée | Clés peers en secretRefs | `backup`, `restore`, `rotate-secret`, `restart` | WireGuard + HTTP admin | wg-easy | — | `TestVPNProviderPeersAndBackup`, `TestDeclarativeServiceContractsAndDefaultSpecs` |
| `network/dns-zone` | TLS ingress/interne | API RBAC/MSI/SPN | Aucun secret | `put-record`, `delete-record` | DNS autoritaire UDP/TCP | Go natif | — | `TestBackendConformanceVaultDNSNotify` |
| `compute/container-app` | TLS via sidecar interne | MSI côté pod + trust bundle | secretRefs/KeyVault | `backup`, `restore`, `rotate-secret`, `restart` | HTTP interne/public | OCI/Podman/k3s | — | `TestContainerAppProviderInternalTLSAndFiles` |
| `security/keyvault` | TLS ingress interne | MSI/SPN + RBAC | AES-GCM natif versionné | `put-secret`, `rotate-secret` | HTTP API interne, data plane Azure cible | Natif MiniCloud | Vaultwarden supprimé | `TestBackendConformanceVaultDNSNotify` |
| `notify/notify` | TLS ingress interne | MSI/SPN + RBAC | Aucun secret stocké en clair | `put-channel`, `delete-channel`, `publish`, `clear-messages`, `restart` | HTTP API interne | Natif MiniCloud | `notify/gotify` caché | `TestBackendConformanceVaultDNSNotify`, `TestNotifyProviderChannelsAndMessages` |
