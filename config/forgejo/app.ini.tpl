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
# SSO silencieux via forward_auth Caddy/Authelia : les en-têtes d'identité
# Remote-* sont émis par Authelia après la session MFA partagée du portail.
ENABLE_REVERSE_PROXY_AUTHENTICATION = true
ENABLE_REVERSE_PROXY_AUTO_REGISTRATION = true
ENABLE_REVERSE_PROXY_EMAIL = true
ENABLE_REVERSE_PROXY_FULL_NAME = true
ENABLE_INTERNAL_SIGNIN = false
DISABLE_REGISTRATION = false
ALLOW_ONLY_EXTERNAL_REGISTRATION = true
SHOW_REGISTRATION_BUTTON = false

[security]
INSTALL_LOCK = true
REVERSE_PROXY_AUTHENTICATION_USER = Remote-User
REVERSE_PROXY_AUTHENTICATION_EMAIL = Remote-Email
REVERSE_PROXY_AUTHENTICATION_FULL_NAME = Remote-Name
# Le port Forgejo n'est joignable que depuis homelab-net (Caddy/internal-tls).
REVERSE_PROXY_TRUSTED_PROXIES = 10.0.0.0/8,172.16.0.0/12,192.168.0.0/16
REVERSE_PROXY_LIMIT = 1
