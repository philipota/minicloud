{
  "services": [
    {
      "id": "auth",
      "name": "Identité",
      "description": "Authentification unique, passkeys/WebAuthn, MFA et fournisseur OIDC Authelia.",
      "category": "Plateforme",
      "url_public": "https://${AUTHELIA_DOMAIN}",
      "url_internal": "https://authelia.${INTERNAL_DOMAIN}",
      "health_url": "https://authelia.${INTERNAL_DOMAIN}/api/health",
      "unit": "authelia.service",
      "tags": ["iam", "sso", "mfa"]
    },
    {
      "id": "passwords",
      "name": "Mots de passe",
      "description": "Coffre-fort de mots de passe et secrets personnels.",
      "category": "Collaboration",
      "url_public": "https://${VAULTWARDEN_DOMAIN}",
      "url_internal": "https://vault.${INTERNAL_DOMAIN}",
      "health_url": "https://vault.${INTERNAL_DOMAIN}/alive",
      "unit": "vaultwarden.service",
      "tags": ["secrets", "coffre"]
    },
    {
      "id": "git",
      "name": "Git & CI",
      "description": "Dépôts Git, revues et intégration continue.",
      "category": "Collaboration",
      "url_public": "https://${FORGEJO_DOMAIN}",
      "url_internal": "https://forgejo.${INTERNAL_DOMAIN}",
      "unit": "forgejo.service",
      "tags": ["code", "ci"]
    },
    {
      "id": "files",
      "name": "Fichiers",
      "description": "Synchronisation et partage de fichiers.",
      "category": "Collaboration",
      "url_public": "https://${SYNC_DOMAIN}",
      "url_internal": "https://sync.${INTERNAL_DOMAIN}",
      "unit": "sync-in.service",
      "tags": ["fichiers", "sync"]
    },
    {
      "id": "notify",
      "name": "Notifications",
      "description": "Notifications push et alertes des services.",
      "category": "Plateforme",
      "url_public": "https://${GOTIFY_DOMAIN}",
      "url_internal": "https://gotify.${INTERNAL_DOMAIN}",
      "health_url": "https://gotify.${INTERNAL_DOMAIN}/health",
      "unit": "gotify.service",
      "tags": ["alertes", "push"]
    },
    {
      "id": "vpn",
      "name": "VPN",
      "description": "Accès distant WireGuard et gestion des clients.",
      "category": "Réseau",
      "url_public": "https://${WG_EASY_DOMAIN}",
      "url_internal": "https://wg-easy.${INTERNAL_DOMAIN}",
      "unit": "wg-easy.service",
      "tags": ["wireguard", "distant"]
    },
    {
      "id": "dns",
      "name": "DNS",
      "description": "Résolution DNS interne et zones du homelab.",
      "category": "Réseau",
      "url_public": "https://${TECHNITIUM_DOMAIN}",
      "url_internal": "https://technitium.${INTERNAL_DOMAIN}",
      "unit": "technitium.service",
      "tags": ["dns", "reseau"]
    },
    {
      "id": "broker",
      "name": "Messagerie",
      "description": "Broker MQTT/WebSocket ActiveMQ Artemis.",
      "category": "Données",
      "url_public": "https://${ARTEMIS_DOMAIN}",
      "url_internal": "https://artemis.${INTERNAL_DOMAIN}",
      "unit": "artemis.service",
      "tags": ["mqtt", "messagerie"]
    },
    {
      "id": "storage",
      "name": "Stockage objet",
      "description": "Console de gestion du stockage S3 Silo : buckets, clés et politiques.",
      "category": "Données",
      "url_public": "https://${SILO_DOMAIN}",
      "url_internal": "https://silo.${INTERNAL_DOMAIN}",
      "health_url": "https://silo.${INTERNAL_DOMAIN}/api/v1/login",
      "unit": "silo.service",
      "tags": ["s3", "stockage"]
    },
    {
      "id": "s3",
      "name": "API S3",
      "description": "Endpoint S3 public/interne pour applications et sauvegardes.",
      "category": "Données",
      "url_public": "https://${S3_DOMAIN}",
      "url_internal": "https://s3.${INTERNAL_DOMAIN}",
      "health_url": "https://s3.${INTERNAL_DOMAIN}/minio/health/live",
      "unit": "silo.service",
      "tags": ["s3", "api"]
    },
    {
      "id": "directory",
      "name": "Annuaire",
      "description": "Annuaire LDAP et console d'administration des comptes (SSO Authelia).",
      "category": "Plateforme",
      "url_public": "https://lldap-ui.${PUBLIC_DOMAIN}",
      "url_internal": "https://lldap-ui.${INTERNAL_DOMAIN}",
      "unit": "lldap.service",
      "tags": ["ldap", "annuaire"]
    },
    {
      "id": "secrets",
      "name": "Secrets machines",
      "description": "API de secrets à scope pour les applications.",
      "category": "Plateforme",
      "url_public": "https://vaultwarden-secrets-api.${PUBLIC_DOMAIN}",
      "url_internal": "https://vaultwarden-secrets-api.${INTERNAL_DOMAIN}",
      "unit": "vaultwarden-secrets-api.service",
      "tags": ["secrets", "api"]
    },
    {
      "id": "security",
      "name": "Sécurité",
      "description": "Détection d'intrusion et décisions CrowdSec.",
      "category": "Sécurité",
      "url_public": "https://crowdsec.${PUBLIC_DOMAIN}",
      "url_internal": "https://crowdsec.${INTERNAL_DOMAIN}",
      "unit": "crowdsec.service",
      "tags": ["securite", "crowdsec"]
    },
    {
      "id": "containers",
      "name": "Conteneurs",
      "description": "Gestion des applications quadletman et de leurs compartiments.",
      "category": "Plateforme",
      "url_public": "https://quadletman.${PUBLIC_DOMAIN}",
      "url_internal": "https://quadletman.${INTERNAL_DOMAIN}",
      "tags": ["quadlet", "conteneurs"]
    }
  ]
}
