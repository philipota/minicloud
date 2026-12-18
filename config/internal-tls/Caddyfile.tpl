{
	email ${ACME_EMAIL}
	acme_ca https://step-ca.${INTERNAL_DOMAIN}:${STEP_CA_PORT}/acme/acme/directory
	acme_ca_root /etc/caddy/step-ca-root.crt
	log {
		output file /config/logs/internal-tls.log
		format json
	}
}

(tls_step_ca) {
	tls {
		issuer acme https://step-ca.${INTERNAL_DOMAIN}:${STEP_CA_PORT}/acme/acme/directory
		trust_pool file /etc/caddy/step-ca-root.crt
	}
}

# Terminateur TLS interne : Caddy principal -> HTTPS (cert step-ca) -> ce proxy
# -> HTTP applicatif sur homelab-net. Les flux PostgreSQL/LDAP restent TLS directs.
vault.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://vaultwarden:${VAULTWARDEN_PORT}
}
forgejo.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://forgejo:${FORGEJO_PORT}
}
gotify.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://gotify:${GOTIFY_PORT}
}
sync.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://sync-in:${SYNC_IN_PORT}
}
technitium.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://technitium:${TECHNITIUM_UI_PORT}
}
lldap-ui.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://lldap:${LLDAP_UI_PORT}
}
authelia.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://authelia:${AUTHELIA_PORT}
}
lavinmq.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://lavinmq:${LAVINMQ_UI_PORT}
}
wg-easy.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://wg-easy:${WG_EASY_UI_PORT}
}
static-site.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://static-site:${STATIC_PORT}
}
vaultwarden-secrets-api.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://vaultwarden-secrets-api:${VAULTWARDEN_SECRETS_API_PORT}
}
crowdsec.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://crowdsec:${CROWDSEC_PORT}
}
quadletman.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://host.containers.internal:${QUADLETMAN_PORT}
}
