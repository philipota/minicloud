# Politique de renouvellement automatique des certificats internes
renew_before_ratio: 0.33
renew_before_days: 30
internal_ca: https://step-ca.${INTERNAL_DOMAIN}:${STEP_CA_PORT}
schedule: "*-*-* 03,15:00:00"
randomized_delay_sec: 1h
notify_on_failure: gotify
reload:
  postgres: "podman exec postgres psql -U postgres -c 'SELECT pg_reload_conf();'"
  default: "systemctl --user try-reload-or-restart <service>.service"
