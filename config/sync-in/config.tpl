# Sync-in — OIDC Authelia + PostgreSQL TLS verify-full
server:
  port: 443
  tls:
    cert: /certs/tls.crt
    key: /certs/tls.key
    ca: /etc/arp-homelab/ca/step-ca-root.crt
oidc:
  issuerUrl: https://${AUTHELIA_DOMAIN}
  clientId: sync-in
  clientSecretFile: /run/secrets/oidc_client_secret_syncin
database:
  url: postgresql://syncin@postgres.${INTERNAL_DOMAIN}:${POSTGRES_PORT}/syncin?sslmode=verify-full&sslrootcert=/etc/arp-homelab/ca/step-ca-root.crt
  passwordFile: /run/secrets/postgres_syncin_password
