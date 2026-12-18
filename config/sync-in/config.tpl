# Sync-in — OIDC Authelia + PostgreSQL TLS verify-full
server:
  port: ${SYNC_IN_PORT}
  # TLS terminé par Caddy/internal-tls (cert step-ca)
oidc:
  issuerUrl: https://${AUTHELIA_DOMAIN}
  clientId: sync-in
  clientSecretFile: /run/secrets/oidc_client_secret_syncin
database:
  url: postgresql://syncin@postgres.${INTERNAL_DOMAIN}:${POSTGRES_PORT}/syncin?sslmode=verify-full&sslrootcert=/etc/arp-homelab/ca/step-ca-root.crt
  passwordFile: /run/secrets/postgres_syncin_password
