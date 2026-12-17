# PostgreSQL — TLS step-ca obligatoire
listen_addresses = '*'
port = ${POSTGRES_PORT}
ssl = on
ssl_cert_file = '/var/lib/postgresql/certs/server.crt'
ssl_key_file = '/var/lib/postgresql/certs/server.key'
ssl_ca_file = '/etc/arp-homelab/ca/step-ca-root.crt'
password_encryption = scram-sha-256
hba_file = '/etc/postgresql/custom/pg_hba.conf'
