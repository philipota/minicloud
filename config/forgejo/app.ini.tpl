APP_NAME = Forgejo
RUN_MODE = prod
WORK_PATH = /data/gitea

[server]
PROTOCOL = https
DOMAIN = ${FORGEJO_DOMAIN}
ROOT_URL = https://${FORGEJO_DOMAIN}/
HTTP_PORT = 443
CERT_FILE = /certs/tls.crt
KEY_FILE = /certs/tls.key
SSL_MIN_VERSION = TLS1.3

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
