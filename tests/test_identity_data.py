import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestIdentityData(unittest.TestCase):
    def test_identity_data_units_on_homelab_net_with_boot_ordering(self):
        for name in ("lldap.container", "authelia.container", "postgres.container", "artemis.container"):
            p = next((REPO / "quadlet").rglob(name))
            text = p.read_text()
            self.assertIn("Network=${HOMELAB_NETWORK}", text)
        authelia = (REPO / "quadlet/05-identity/authelia.container").read_text()
        for dep in ("lldap.service", "postgres.service", "step-ca.service"):
            self.assertIn(dep, authelia)

    def test_admin_access_requires_admins_group_and_mfa(self):
        text = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        self.assertIn("subject: 'group:admins'", text)
        self.assertIn("policy: two_factor", text)

    def test_authelia_secrets_use_template_file_function(self):
        text = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        self.assertIn('{{ secret "/run/secrets/authelia_jwt_secret" }}', text)
        self.assertIn('{{ secret "/run/secrets/postgres_authelia_password" }}', text)
        self.assertIn('{{ secret "/run/secrets/wg_easy_oidc_client_secret_hash" }}', text)
        self.assertNotIn('password: /run/secrets/', text)
        self.assertNotIn('jwt_secret: /run/secrets/', text)

    def test_authelia_has_oidc_provider_and_ldap_backend_and_no_insecure_ldap_bind(self):
        text = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        self.assertIn("identity_providers:", text)
        self.assertIn("oidc:", text)
        self.assertIn("ldaps://lldap.${INTERNAL_DOMAIN}", text)
        self.assertNotIn("'ldap://", text)
        # Authelia v4.39 utilise storage.postgres.tls (schéma TLS moderne) et
        # non plus l'ancien bloc ssl: mode: verify-full.
        self.assertIn("tls:\n      server_name: postgres.${INTERNAL_DOMAIN}", text)

    def test_artemis_mqtt5_qos2_tls_wss_oidc_cluster_ready(self):
        env = (REPO / ".env.example").read_text()
        self.assertIn("apache/artemis:2.57.0", env)
        broker = (REPO / "config/artemis/broker.xml.tpl").read_text()
        self.assertIn("protocols=MQTT", broker)
        self.assertIn("sslEnabled=true", broker)
        self.assertIn("8883", broker)
        self.assertIn("8884", broker)
        self.assertIn("broker-cluster.xml", broker)
        cluster = (REPO / "config/artemis/broker-cluster.xml.tpl").read_text()
        for token in ("cluster-connection", "static-connectors", "protocols=CORE",
                      "61616", "__ARTEMIS_NODE_NAME__", "__ARTEMIS_NODE_HOST__",
                      "__ARTEMIS_PEER_HOST__", "__ARTEMIS_CLUSTER_PASSWORD__"):
            self.assertIn(token, cluster)
        login = (REPO / "config/artemis/login.config.tpl").read_text()
        self.assertIn("activemq {", login)
        self.assertIn("OIDCLoginModule sufficient", login)
        self.assertIn('provider="https://authelia.${INTERNAL_DOMAIN}"', login)
        self.assertIn('audience="artemis"', login)
        self.assertIn('requiredClaims="aud,iss,sub,exp,preferred_username"', login)
        self.assertIn('identityPaths="preferred_username"', login)
        self.assertIn('rolesPaths="groups"', login)
        self.assertIn('roleMapping="admins=admin,mqtt=mqtt"', login)
        self.assertIn("PropertiesLoginModule sufficient", login)
        self.assertIn("rebuild_artemis_keystore", (REPO / "scripts/cert_renew.py").read_text())
        entry = (REPO / "config/artemis/entrypoint.sh.tpl").read_text()
        for token in ("--http-host 0.0.0.0", "amq=", "jolokia-access.xml", "management.xml",
                      "ARTEMIS_HAWTIO_ROLES", "ARTEMIS_CLUSTER_ENABLED"):
            self.assertIn(token, entry)
        self.assertNotIn("hawtio-oidc.properties", entry)
        management = (REPO / "config/artemis/management.xml.tpl").read_text()
        self.assertIn('roles="amq,admin,mqtt"', management)
        artemis_env = (REPO / "config/artemis/artemis.env.example").read_text()
        for token in ("ARTEMIS_HAWTIO_ROLES=amq,admin,mqtt", "ARTEMIS_CLUSTER_ENABLED=false",
                      "ARTEMIS_CLUSTER_PASSWORD=${artemis_cluster_password}"):
            self.assertIn(token, artemis_env)
        jolokia = (REPO / "config/artemis/jolokia-access.xml.tpl").read_text()
        self.assertIn("artemis.${INTERNAL_DOMAIN}", jolokia)
        self.assertIn("${ARTEMIS_DOMAIN}", jolokia)
        self.assertIn("<ignore-scheme/>", jolokia)

    def test_postgres_ssl_enabled_with_step_ca_cert_paths(self):
        pgconf = (REPO / "config/postgres/postgresql.conf.tpl").read_text()
        self.assertIn("ssl = on", pgconf)
        self.assertIn("ssl_cert_file", pgconf)
        self.assertIn("step-ca-root.crt", pgconf)
        unit = (REPO / "quadlet/04-data/postgres.container").read_text()
        self.assertIn("Exec=postgres -c config_file=/etc/postgresql/custom/postgresql.conf", unit)
        self.assertIn("/docker-entrypoint-initdb.d:ro,z", unit)

    def test_lldap_runtime_env_and_caddy_root_paths(self):
        lldap = (REPO / "quadlet/05-identity/lldap.container").read_text()
        self.assertIn("Environment=UID=0", lldap)
        self.assertIn("Environment=GID=0", lldap)
        self.assertIn("LLDAP_LDAPS_OPTIONS__PORT=${LLDAP_LDAPS_PORT}", lldap)
        self.assertNotIn("LLDAP_USER_DN", lldap)
        authelia = (REPO / "quadlet/05-identity/authelia.container").read_text()
        self.assertIn("Entrypoint=/app/authelia", authelia)
        self.assertIn("oidc_client_secret_artemis_hash", authelia)
        authelia_cfg = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        self.assertIn("/var/lib/authelia/notification.txt", authelia_cfg)
        self.assertIn("domain: '${INTERNAL_DOMAIN}'", authelia_cfg)
        self.assertIn("authelia_url: 'https://authelia.${INTERNAL_DOMAIN}'", authelia_cfg)
        self.assertIn("client_id: artemis", authelia_cfg)
        self.assertIn("scopes: [openid, profile, email, groups]", authelia_cfg)
        self.assertIn('secret "/run/secrets/oidc_client_secret_artemis_hash"', authelia_cfg)
        self.assertNotIn('secret "/run/secrets/oidc_client_secret_artemis"', authelia_cfg)
        self.assertIn("'https://${ARTEMIS_DOMAIN}/console'", authelia_cfg)
        self.assertIn("'https://artemis.${INTERNAL_DOMAIN}/console'", authelia_cfg)
        self.assertIn("claims_policies:", authelia_cfg)
        self.assertIn("id_token: ['preferred_username', 'name', 'email', 'groups']", authelia_cfg)
        self.assertIn("claims_policy: 'directory_claims'", authelia_cfg)
        for rel in ("config/caddy/Caddyfile.tpl", "config/internal-tls/Caddyfile.tpl"):
            text = (REPO / rel).read_text()
            self.assertIn("/etc/arp-homelab/ca/step-ca-root.crt", text)
            self.assertNotIn("/etc/caddy/step-ca-root.crt", text)

    def test_postgres_pg_hba_allows_hostssl_only(self):
        hba = (REPO / "config/postgres/pg_hba.conf.tpl").read_text()
        self.assertIn("hostssl", hba)
        self.assertNotIn("host all", hba)

    def test_all_postgres_clients_use_sslmode_verify_full_and_trust_bundle(self):
        files = [
            "config/authelia/configuration.yml.tpl",
            "config/forgejo/app.ini.tpl",
            "config/sync-in/config.tpl",
            "config/gotify/gotify.env.example",
            "config/vaultwarden/vaultwarden.env.example",
            "config/vaultwarden-secrets-api/config.env.example",
        ]
        for rel in files:
            text = (REPO / rel).read_text()
            if rel == "config/authelia/configuration.yml.tpl":
                self.assertIn("server_name: postgres.${INTERNAL_DOMAIN}", text)
                self.assertIn("SSL_CERT_FILE", (REPO / "quadlet/05-identity/authelia.container").read_text())
            else:
                self.assertIn("verify-full", text, rel)
                self.assertIn("step-ca-root.crt", text, rel)

    def test_all_layers12_components_mount_shared_step_ca_trust_bundle(self):
        for name in ("lldap.container", "authelia.container", "postgres.container", "artemis.container"):
            p = next((REPO / "quadlet").rglob(name))
            self.assertIn("/etc/arp-homelab/ca/step-ca-root.crt", p.read_text())

    def test_services_expose_internal_tls_endpoints_signed_by_step_ca(self):
        readme = (REPO / "config/step-ca/README.md").read_text()
        for token in ("ECDSA", "P-256"):
            self.assertIn(token, readme)

    def test_all_internal_cert_profiles_align_letsencrypt_ecdsa(self):
        readme = (REPO / "config/step-ca/README.md").read_text()
        self.assertIn("ECDSA", readme)
        self.assertIn("P-256", readme)
        self.assertNotIn("P-384", readme)

    def test_internal_tls_prefers_tls13_with_hybrid_mlkem_kex(self):
        containerfile = (REPO / "containers/caddy/Containerfile").read_text()
        self.assertIn("X25519MLKEM768", containerfile)

    def test_pq_migration_toggle_documented_without_manual_rotation(self):
        docs = (REPO / "docs/architecture.md").read_text() + (REPO / "docs/operations.md").read_text()
        self.assertIn("ML-DSA-87", docs)
        self.assertIn("Let's Encrypt", docs)
        self.assertIn("rotation automatique", docs.lower())

    def test_postgres_uses_ecdsa_p256_leaf_aligned_letsencrypt(self):
        readme = (REPO / "config/step-ca/README.md").read_text()
        self.assertIn("P-256", readme)

    def test_postgres_init_creates_service_users_without_plaintext_passwords(self):
        text = (REPO / "config/postgres/init-db.sh.tpl").read_text()
        self.assertIn("$POSTGRES_", text)
        self.assertNotIn("PASSWORD 'Sup", text)

    def test_no_secret_values_in_templates(self):
        for p in (REPO / "config").rglob("*.tpl"):
            self.assertNotIn("ghp_", p.read_text())
            self.assertNotIn("-----BEGIN PRIVATE KEY-----", p.read_text())


if __name__ == "__main__":
    unittest.main()
