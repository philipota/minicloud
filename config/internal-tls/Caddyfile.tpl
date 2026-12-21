{
	email ${ACME_EMAIL}
	log {
		output file /config/logs/internal-tls.log
		format json
	}
}

(tls_step_ca) {
	tls {
		ca https://step-ca.${INTERNAL_DOMAIN}:${STEP_CA_PORT}/acme/acme/directory
		ca_root /etc/arp-homelab/ca/step-ca-root.crt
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
	# Proxy SSO : reçoit Remote-User/Remote-Groups de forward_auth et ouvre
	# une session administrateur LLDAP côté serveur (aucun login local).
	reverse_proxy http://portal:${LLDAP_SSO_PROXY_PORT}
}
authelia.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://authelia:${AUTHELIA_PORT}
}
# Nom public de l'issuer OIDC résolu sur homelab-net vers internal-tls :
# les conteneurs clients valident le certificat step-ca (SSL_CERT_FILE).
auth.${PUBLIC_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://authelia:${AUTHELIA_PORT}
}
artemis.${INTERNAL_DOMAIN} {
	import tls_step_ca
	# Proxy SSO console Hawtio : login JAAS réel côté serveur avec le compte
	# admin Artemis après forward_auth Authelia (aucun login local navigateur).
	reverse_proxy http://portal:${ARTEMIS_SSO_PROXY_PORT}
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
portal.${INTERNAL_DOMAIN} {
	import tls_step_ca
	reverse_proxy http://portal:${PORTAL_PORT}
}
