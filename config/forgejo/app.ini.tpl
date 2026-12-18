APP_NAME = Forgejo
RUN_MODE = prod
WORK_PATH = /data/gitea

[server]
PROTOCOL = http
DOMAIN = ${FORGEJO_DOMAIN}
ROOT_URL = https://${FORGEJO_DOMAIN}/
HTTP_PORT = ${FORGEJO_PORT}
# TLS terminé en amont par Caddy/internal-tls (cert step-ca)

[database]
DB_TYPE = postgres
HOST = postgres.${INTERNAL_DOMAIN}:${POSTGRES_PORT}
NAME = forgejo
USER = forgejo
SSL_MODE = verify-full
SSL_ROOT_CERT = /etc/arp-homelab/ca/step-ca-root.crt
PASSWD_FILE = /run/secrets/postgres_forgejo_password

[oauth2]
ENABLED = true
[openid]
ENABLE_OPENID_SIGNIN = true
ENABLE_OPENID_SIGNUP = false

[service]
DISABLE_REGISTRATION = true
