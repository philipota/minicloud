{
	email ${ACME_EMAIL}
	log {
		output file /config/logs/caddy.log
		format json
	}
}

(internal_tls) {
	tls {
		ca https://step-ca.${INTERNAL_DOMAIN}:${STEP_CA_PORT}/acme/acme/directory
		ca_root /etc/arp-homelab/ca/step-ca-root.crt
	}
}

(upstream) {
	header_up Host {args[0]}
	transport http {
		tls_server_name {args[0]}
		tls_trust_pool file /etc/arp-homelab/ca/step-ca-root.crt
	}
}

(silo_upstream) {
	transport http {
		tls_server_name {args[0]}
		tls_trust_pool file /etc/arp-homelab/ca/step-ca-root.crt
	}
}

(forward_auth) {
	# Chemin interne via internal-tls (HTTPS step-ca) : le nom public
	# auth.<domaine> résout vers internal-tls sur homelab-net, ce qui permet
	# aux applications de joindre l'issuer public avec le bundle step-ca.
	forward_auth https://auth.${PUBLIC_DOMAIN} {
		uri /api/authz/forward-auth
		copy_headers Remote-User Remote-Groups Remote-Email Remote-Name
		header_up Host auth.${PUBLIC_DOMAIN}
		transport http {
			tls_server_name auth.${PUBLIC_DOMAIN}
			tls_trust_pool file /etc/arp-homelab/ca/step-ca-root.crt
		}
	}
}

# --- Sites publics (Let's Encrypt ECDSA P-256) ---
${SITE_DOMAIN} {
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "static-site.${INTERNAL_DOMAIN}"
	}
}

auth.${PUBLIC_DOMAIN} {
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "authelia.${INTERNAL_DOMAIN}"
	}
}

vault.${PUBLIC_DOMAIN} {
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "vault.${INTERNAL_DOMAIN}"
	}
}

forgejo.${PUBLIC_DOMAIN} {
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "forgejo.${INTERNAL_DOMAIN}"
	}
}

gotify.${PUBLIC_DOMAIN} {
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "gotify.${INTERNAL_DOMAIN}"
	}
}

sync.${PUBLIC_DOMAIN} {
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "sync-in.${INTERNAL_DOMAIN}"
	}
}

vpn.${PUBLIC_DOMAIN} {
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "wg-easy.${INTERNAL_DOMAIN}"
	}
}

${ARTEMIS_DOMAIN} {
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "artemis.${INTERNAL_DOMAIN}"
	}
}

${TECHNITIUM_DOMAIN} {
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "technitium.${INTERNAL_DOMAIN}"
	}
}

${SILO_DOMAIN} {
	reverse_proxy https://silo:${SILO_CONSOLE_PORT} {
		import silo_upstream "silo.${INTERNAL_DOMAIN}"
	}
}

${S3_DOMAIN} {
	reverse_proxy https://silo:${SILO_API_PORT} {
		import silo_upstream "s3.${INTERNAL_DOMAIN}"
	}
}

${PORTAL_DOMAIN} {
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "portal.${INTERNAL_DOMAIN}"
	}
}

# Interfaces d'administration exposées elles aussi sur le domaine public
# (même cookie de session Authelia .${PUBLIC_DOMAIN}) et toujours protégées
# par forward_auth + groupe admins + MFA côté Authelia.
lldap-ui.${PUBLIC_DOMAIN} {
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "lldap-ui.${INTERNAL_DOMAIN}"
	}
}

crowdsec.${PUBLIC_DOMAIN} {
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "crowdsec.${INTERNAL_DOMAIN}"
	}
}

quadletman.${PUBLIC_DOMAIN} {
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "quadletman.${INTERNAL_DOMAIN}"
	}
}

vaultwarden-secrets-api.${PUBLIC_DOMAIN} {
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "vaultwarden-secrets-api.${INTERNAL_DOMAIN}"
	}
}

# --- Sites internes / LAN / VPN (certificats step-ca ECDSA) ---
technitium.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "technitium.${INTERNAL_DOMAIN}"
	}
}

wg-easy.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "wg-easy.${INTERNAL_DOMAIN}"
	}
}

lldap-ui.${INTERNAL_DOMAIN} {
	import internal_tls
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "lldap-ui.${INTERNAL_DOMAIN}"
	}
}

authelia.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "authelia.${INTERNAL_DOMAIN}"
	}
}

artemis.${INTERNAL_DOMAIN} {
	import internal_tls
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "artemis.${INTERNAL_DOMAIN}"
	}
}

silo.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://silo:${SILO_CONSOLE_PORT} {
		import silo_upstream "silo.${INTERNAL_DOMAIN}"
	}
}

s3.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://silo:${SILO_API_PORT} {
		import silo_upstream "s3.${INTERNAL_DOMAIN}"
	}
}

portal.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "portal.${INTERNAL_DOMAIN}"
	}
}

quadletman.${INTERNAL_DOMAIN} {
	import internal_tls
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "quadletman.${INTERNAL_DOMAIN}"
	}
}

vaultwarden-secrets-api.${INTERNAL_DOMAIN} {
	import internal_tls
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "vaultwarden-secrets-api.${INTERNAL_DOMAIN}"
	}
}

crowdsec.${INTERNAL_DOMAIN} {
	import internal_tls
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "crowdsec.${INTERNAL_DOMAIN}"
	}
}

step-ca.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://step-ca.${INTERNAL_DOMAIN}:${STEP_CA_PORT} {
		import upstream "step-ca.${INTERNAL_DOMAIN}"
	}
}

vault.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "vault.${INTERNAL_DOMAIN}"
	}
}

forgejo.${INTERNAL_DOMAIN} {
	import internal_tls
	import forward_auth
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "forgejo.${INTERNAL_DOMAIN}"
	}
}

gotify.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "gotify.${INTERNAL_DOMAIN}"
	}
}

sync.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "sync-in.${INTERNAL_DOMAIN}"
	}
}

static-site.${INTERNAL_DOMAIN} {
	import internal_tls
	reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443 {
		import upstream "static-site.${INTERNAL_DOMAIN}"
	}
}
