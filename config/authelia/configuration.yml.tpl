# Authelia — OIDC provider + LDAP/LDAPS + PostgreSQL TLS (placeholders/secret files only)
theme: auto
server:
  address: 'tcp://0.0.0.0:${AUTHELIA_PORT}'
  # TLS terminé par le proxy interne Caddy (internal-tls) avec cert step-ca

log:
  level: info

# Passkeys / WebAuthn : login sans mot de passe et gestion des passkeys dans
# l'espace utilisateur Authelia (/settings/two-factor-authentication). Une
# passkey avec vérification utilisateur (PIN/biométrie) satisfait la politique
# two_factor via l'option expérimentale supportée par Authelia 4.39.
webauthn:
  disable: false
  enable_passkey_login: true
  experimental_enable_passkey_uv_two_factors: true
  display_name: 'ARP Cloud'
  attestation_conveyance_preference: 'indirect'
  timeout: '60 seconds'
  filtering:
    prohibit_backup_eligibility: false
  selection_criteria:
    attachment: ''
    discoverability: 'preferred'
    user_verification: 'required'
  metadata:
    enabled: false

identity_validation:
  reset_password:
    jwt_secret: {{ secret "/run/secrets/authelia_jwt_secret" }}

session:
  secret: {{ secret "/run/secrets/authelia_session_secret" }}
  name: authelia_session
  # Session SSO partagée sur tout le domaine public : le portail ouvre les
  # applications sans redemander mot de passe ni MFA pendant la fenêtre active.
  expiration: 12h
  inactivity: 1h
  cookies:
    - domain: '${PUBLIC_DOMAIN}'
      authelia_url: 'https://${AUTHELIA_DOMAIN}'
    - domain: '${INTERNAL_DOMAIN}'
      authelia_url: 'https://authelia.${INTERNAL_DOMAIN}'

storage:
  encryption_key: {{ secret "/run/secrets/authelia_storage_encryption_key" }}
  postgres:
    address: 'tcp://postgres.${INTERNAL_DOMAIN}:${POSTGRES_PORT}'
    database: authelia
    username: authelia
    password: {{ secret "/run/secrets/postgres_authelia_password" }}
    tls:
      server_name: postgres.${INTERNAL_DOMAIN}

authentication_backend:
  ldap:
    implementation: lldap
    address: 'ldaps://lldap.${INTERNAL_DOMAIN}:${LLDAP_LDAPS_PORT}'
    base_dn: 'dc=home,dc=lab'
    user: 'uid=admin,ou=people,dc=home,dc=lab'
    password: {{ secret "/run/secrets/authelia_ldap_password" }}

access_control:
  default_policy: deny
  rules:
    # Interfaces d'administration : MFA + groupe admins (créé dans LLDAP).
    # Cette règle doit précéder la règle publique générale (première règle
    # correspondante appliquée par Authelia).
    - domain:
        - '${TECHNITIUM_DOMAIN}'
        - 'technitium.${INTERNAL_DOMAIN}'
        - '${WG_EASY_DOMAIN}'
        - 'wg-easy.${INTERNAL_DOMAIN}'
        - 'lldap-ui.${PUBLIC_DOMAIN}'
        - 'lldap-ui.${INTERNAL_DOMAIN}'
        - 'quadletman.${PUBLIC_DOMAIN}'
        - 'quadletman.${INTERNAL_DOMAIN}'
        - 'artemis.${INTERNAL_DOMAIN}'
        - '${ARTEMIS_DOMAIN}'
        - 'silo.${INTERNAL_DOMAIN}'
        - '${SILO_DOMAIN}'
        - 'crowdsec.${PUBLIC_DOMAIN}'
        - 'crowdsec.${INTERNAL_DOMAIN}'
        - 'vaultwarden-secrets-api.${PUBLIC_DOMAIN}'
        - 'vaultwarden-secrets-api.${INTERNAL_DOMAIN}'
      policy: two_factor
      subject: 'group:admins'
    # Tout le domaine public (et ses sous-domaines) impose le MFA. La session
    # MFA du portail est ensuite réutilisée par OIDC et forward_auth.
    - domain:
        - '${PUBLIC_DOMAIN}'
        - '*.${PUBLIC_DOMAIN}'
      policy: two_factor

identity_providers:
  oidc:
    authorization_policies:
      admins:
        default_policy: 'deny'
        rules:
          - policy: 'two_factor'
            subject: 'group:admins'
    claims_policies:
      directory_claims:
        id_token: ['preferred_username', 'name', 'email', 'groups']
    hmac_secret: {{ secret "/run/secrets/authelia_oidc_hmac_secret" }}
    jwks:
      - key: {{ secret "/run/secrets/authelia_oidc_jwks_key" | mindent 10 "|" | msquote }}
    clients:
      - client_id: forgejo
        client_name: Forgejo
        client_secret: {{ secret "/run/secrets/oidc_client_secret_forgejo_hash" }}
        claims_policy: 'directory_claims'
        public: false
        authorization_policy: two_factor
        consent_mode: implicit
        redirect_uris:
          - 'https://${FORGEJO_DOMAIN}/user/oauth2/authelia/callback'
        scopes: [openid, profile, email, groups]
      - client_id: vaultwarden
        client_name: Vaultwarden
        client_secret: {{ secret "/run/secrets/oidc_client_secret_vaultwarden_hash" }}
        claims_policy: 'directory_claims'
        public: false
        authorization_policy: two_factor
        consent_mode: implicit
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
        client_secret: {{ secret "/run/secrets/oidc_client_secret_gotify_hash" }}
        claims_policy: 'directory_claims'
        public: false
        authorization_policy: two_factor
        consent_mode: implicit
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
        client_secret: {{ secret "/run/secrets/oidc_client_secret_syncin_hash" }}
        claims_policy: 'directory_claims'
        public: false
        authorization_policy: two_factor
        consent_mode: implicit
        redirect_uris:
          - 'https://${SYNC_DOMAIN}/auth/oidc/callback'
          - 'https://sync.${INTERNAL_DOMAIN}/auth/oidc/callback'
        scopes: [openid, profile, email]
      - client_id: artemis
        client_name: ActiveMQ Artemis
        authorization_policy: 'admins'
        claims_policy: 'directory_claims'
        client_secret: {{ secret "/run/secrets/oidc_client_secret_artemis_hash" }}
        public: false
        consent_mode: implicit
        require_pkce: true
        pkce_challenge_method: 'S256'
        redirect_uris:
          - 'https://${ARTEMIS_DOMAIN}/console'
          - 'https://${ARTEMIS_DOMAIN}/console/'
          - 'https://artemis.${INTERNAL_DOMAIN}/console'
          - 'https://artemis.${INTERNAL_DOMAIN}/console/'
          - 'http://127.0.0.1:8765/callback'
        scopes: [openid, profile, email, groups]
        response_types: [code]
        grant_types: [authorization_code, refresh_token]
        token_endpoint_auth_method: 'client_secret_post'
      - client_id: technitium
        client_name: Technitium DNS Server
        authorization_policy: 'admins'
        client_secret: {{ secret "/run/secrets/technitium_oidc_client_secret_hash" }}
        claims_policy: 'directory_claims'
        public: false
        consent_mode: implicit
        require_pkce: false
        redirect_uris:
          - 'https://${TECHNITIUM_DOMAIN}/sso/callback'
          - 'https://technitium.${INTERNAL_DOMAIN}/sso/callback'
        scopes: [openid, profile, email, groups]
        response_types: [code]
        grant_types: [authorization_code]
        token_endpoint_auth_method: 'client_secret_post' 
      - client_id: portal
        client_name: ARP Cloud Portal
        authorization_policy: two_factor
        claims_policy: 'directory_claims'
        client_secret: {{ secret "/run/secrets/oidc_client_secret_portal_hash" }}
        public: false
        consent_mode: implicit
        require_pkce: true
        pkce_challenge_method: 'S256'
        redirect_uris:
          - 'https://${PORTAL_DOMAIN}/auth/callback'
          - 'https://portal.${INTERNAL_DOMAIN}/auth/callback'
        scopes: [openid, profile, email, groups]
        response_types: [code]
        grant_types: [authorization_code]
        token_endpoint_auth_method: 'client_secret_basic'
      - client_id: silo
        client_name: Silo S3
        authorization_policy: 'admins'
        claims_policy: 'directory_claims'
        client_secret: {{ secret "/run/secrets/oidc_client_secret_silo_hash" }}
        public: false
        consent_mode: implicit
        require_pkce: false
        redirect_uris:
          - 'https://${SILO_DOMAIN}/oauth_callback'
          - 'https://silo.${INTERNAL_DOMAIN}/oauth_callback'
        scopes: [openid, profile, email, groups]
        response_types: [code]
        grant_types: [authorization_code]
        token_endpoint_auth_method: 'client_secret_basic'
      - client_id: wg-easy
        client_name: wg-easy VPN
        client_secret: {{ secret "/run/secrets/wg_easy_oidc_client_secret_hash" }}
        claims_policy: 'directory_claims'
        public: false
        authorization_policy: two_factor
        consent_mode: implicit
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
    filename: /var/lib/authelia/notification.txt
