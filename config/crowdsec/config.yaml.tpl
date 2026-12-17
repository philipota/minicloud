# CrowdSec — lecture des logs Caddy + API TLS interne step-ca
general:
  listen_uri: 0.0.0.0:${CROWDSEC_PORT}
  tls:
    cert_file: /certs/tls.crt
    key_file: /certs/tls.key
  log_media: file
  log_level: info
  log_dir: /var/log/crowdsec
  data_dir: /var/lib/crowdsec/data
db_config:
  use_postgres: false
  type: sqlite
  db_path: /var/lib/crowdsec/data/crowdsec.db
api:
  server:
    listen_uri: 0.0.0.0:${CROWDSEC_PORT}
    tls:
      cert_file: /certs/tls.crt
      key_file: /certs/tls.key
  client:
    insecure_skip_verify: false
    ca_cert_path: /etc/arp-homelab/ca/step-ca-root.crt
bouncer_api_key_file: /run/secrets/crowdsec_bouncer_key
