# LavinMQ 2.9+ — OIDC, TLS step-ca, PostgreSQL TLS, load_definitions
[main]
data_dir = /var/lib/lavinmq
definitions_file = /config/definitions.json
tls_cert = /certs/tls.crt
tls_key = /certs/tls.key
tls_ca = /etc/arp-homelab/ca/step-ca-root.crt

[listeners]
mqtt = 0.0.0.0:${LAVINMQ_MQTT_PORT}
http = 0.0.0.0:${LAVINMQ_UI_PORT}
https = 0.0.0.0:443

[postgres]
host = postgres.${INTERNAL_DOMAIN}
port = ${POSTGRES_PORT}
database = lavinmq
user = lavinmq
sslmode = verify-full
sslrootcert = /etc/arp-homelab/ca/step-ca-root.crt

[oidc]
issuer = https://${AUTHELIA_DOMAIN}
redirect_uri = https://lavinmq.${INTERNAL_DOMAIN}/auth/oidc/callback
client_id = lavinmq
client_secret_file = /run/secrets/oidc_client_secret_lavinmq
