# Authelia — OIDC provider + LDAP/LDAPS + PostgreSQL TLS (placeholders/secret files only)
theme: auto
server:
  address: 'tcp://0.0.0.0:${AUTHELIA_PORT}'
  # TLS terminé par le proxy interne Caddy (internal-tls) avec cert step-ca

log:
  level: info

identity_validation:
  reset_password:
    jwt_secret: {{ secret "/run/secrets/authelia_jwt_secret" }}

session:
  name: authelia_session
  expiration: 1h
  inactivity: 5m
  cookies:
    - domain: '${PUBLIC_DOMAIN}'
      authelia_url: 'https://${AUTHELIA_DOMAIN}'
  redis:
    host: postgres.${INTERNAL_DOMAIN}
    port: ${POSTGRES_PORT}
    tls:
      certificate_authority: /etc/arp-homelab/ca/step-ca-root.crt
      server_name: postgres.${INTERNAL_DOMAIN}

storage:
  encryption_key: {{ secret "/run/secrets/authelia_storage_encryption_key" }}
  postgres:
    address: 'tcp://postgres.${INTERNAL_DOMAIN}:${POSTGRES_PORT}'
    database: authelia
    username: authelia
    password: {{ secret "/run/secrets/postgres_authelia_password" }}
    ssl:
      mode: verify-full
      root_certificate: /etc/arp-homelab/ca/step-ca-root.crt
      server_name: postgres.${INTERNAL_DOMAIN}

authentication_backend:
  ldap:
    implementation: lldap
    address: 'ldaps://lldap.${INTERNAL_DOMAIN}:${LLDAP_LDAPS_PORT}'
    base_dn: 'dc=home,dc=lab'
    user: 'uid=admin,ou=people,dc=home,dc=lab'
    password: {{ secret "/run/secrets/authelia_ldap_password" }}
    tls:
      certificate_authority: /etc/arp-homelab/ca/step-ca-root.crt
      server_name: lldap.${INTERNAL_DOMAIN}

access_control:
  default_policy: deny
  rules:
    - domain: '${PUBLIC_DOMAIN}'
      policy: one_factor
    # Interfaces d'administration : MFA + groupe admins (à créer dans LLDAP)
    - domain:
        - '${TECHNITIUM_DOMAIN}'
        - 'technitium.${INTERNAL_DOMAIN}'
        - '${WG_EASY_DOMAIN}'
        - 'wg-easy.${INTERNAL_DOMAIN}'
        - 'lldap-ui.${INTERNAL_DOMAIN}'
        - 'quadletman.${INTERNAL_DOMAIN}'
        - 'artemis.${INTERNAL_DOMAIN}'
        - '${ARTEMIS_DOMAIN}'
        - 'crowdsec.${INTERNAL_DOMAIN}'
        - 'vaultwarden-secrets-api.${INTERNAL_DOMAIN}'
      policy: two_factor
      subject: 'group:admins'

identity_providers:
  oidc:
    authorization_policies:
      admins:
        default_policy: 'deny'
        rules:
          - policy: 'two_factor'
            subject: 'group:admins'
    hmac_secret: {{ secret "/run/secrets/authelia_oidc_hmac_secret" }}
    clients:
      - client_id: forgejo
        client_name: Forgejo
        client_secret: {{ secret "/run/secrets/oidc_client_secret_forgejo" }}
        redirect_uris:
          - 'https://${FORGEJO_DOMAIN}/user/oauth2/authelia/callback'
        scopes: [openid, profile, email, groups]
      - client_id: vaultwarden
        client_name: Vaultwarden
        client_secret: {{ secret "/run/secrets/oidc_client_secret_vaultwarden" }}
        public: false
        authorization_policy: two_factor
        require_pkce: true
        pkce_challenge_method: 'S256'
        redirect_uris:
          - 'https://${VAULTWARDEN_DOMAIN}/identity/connect/oidc-signin'
          - 'https://vault.${INTERNAL_DOMAIN}/identity/connect/oidc-signin'
        scopes: [openid, profile, email]
        response_types: [code]
        grant_types: [authorization_code]
        token_endpoint_auth_method: 'client_secret_post' 
      - client_id: gotify
        client_name: Gotify
        client_secret: {{ secret "/run/secrets/oidc_client_secret_gotify" }}
        public: false
        authorization_policy: two_factor
        require_pkce: true
        pkce_challenge_method: 'S256'
        redirect_uris:
          - 'https://${GOTIFY_DOMAIN}/auth/oidc/callback'
          - 'https://gotify.${INTERNAL_DOMAIN}/auth/oidc/callback'
        scopes: [openid, profile, email]
        response_types: [code]
        grant_types: [authorization_code]
        token_endpoint_auth_method: 'client_secret_basic' 
      - client_id: sync-in
        client_name: Sync-in
        client_secret: {{ secret "/run/secrets/oidc_client_secret_syncin" }}
        redirect_uris:
          - 'https://${SYNC_DOMAIN}/auth/oidc/callback'
          - 'https://sync.${INTERNAL_DOMAIN}/auth/oidc/callback'
        scopes: [openid, profile, email]
      - client_id: artemis
        client_name: ActiveMQ Artemis
        authorization_policy: 'admins'
        client_secret: {{ secret "/run/secrets/oidc_client_secret_artemis" }}
        public: false
        require_pkce: true
        pkce_challenge_method: 'S256'
        redirect_uris:
          - 'https://${ARTEMIS_DOMAIN}/hawtio/oidc/callback'
          - 'https://artemis.${INTERNAL_DOMAIN}/hawtio/oidc/callback'
        scopes: [openid, profile, email, groups]
        response_types: [code]
        grant_types: [authorization_code]
        token_endpoint_auth_method: 'client_secret_post' 
      - client_id: technitium
        client_name: Technitium DNS Server
        authorization_policy: 'admins'
        client_secret: {{ secret "/run/secrets/technitium_oidc_client_secret" }}
        public: false
        require_pkce: false
        redirect_uris:
          - 'https://${TECHNITIUM_DOMAIN}/sso/callback'
          - 'https://technitium.${INTERNAL_DOMAIN}/sso/callback'
        scopes: [openid, profile, email, groups]
        response_types: [code]
        grant_types: [authorization_code]
        token_endpoint_auth_method: 'client_secret_post' 
      - client_id: wg-easy
        client_name: wg-easy VPN
        client_secret: {{ secret "/run/secrets/wg_easy_oidc_client_secret" }}
        public: false
        authorization_policy: two_factor
        require_pkce: true
        pkce_challenge_method: 'S256'
        redirect_uris:
          - 'https://${WG_EASY_DOMAIN}/api/auth/oidc/callback'
          - 'https://${WG_EASY_DOMAIN}/api/auth/oidc/link'
          - 'https://wg-easy.${INTERNAL_DOMAIN}/api/auth/oidc/callback'
          - 'https://wg-easy.${INTERNAL_DOMAIN}/api/auth/oidc/link'
        scopes: [openid, profile, email]
        response_types: [code]
        grant_types: [authorization_code]
        token_endpoint_auth_method: 'client_secret_post'

notifier:
  filesystem:
    filename: /config/notification.txt
