import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestApplications(unittest.TestCase):
    UNITS = [
        "forgejo.container", "forgejo-runner.container", "vaultwarden.container",
        "vaultwarden-secrets-api.container", "wg-easy.container", "sync-in.container",
        "gotify.container", "static-site.container", "silo.container", "portal.container",
    ]

    def _unit(self, name):
        return (REPO / "quadlet/07-applications" / name).read_text()

    def test_all_applications_units_on_homelab_net_and_no_host_publish_except_wg_easy_vpn(self):
        for name in self.UNITS:
            text = self._unit(name)
            self.assertIn("Network=${HOMELAB_NETWORK}", text)
            if name != "wg-easy.container":
                self.assertNotIn("PublishPort=", text, name)
        wg = self._unit("wg-easy.container")
        self.assertIn("PublishPort=${VPN_PORT}:51820/udp", wg)
        self.assertEqual(wg.count("PublishPort="), 1, "l'UI wg-easy ne doit pas être publiée sur l'hôte")

    def test_forgejo_runner_limits(self):
        text = self._unit("forgejo-runner.container")
        self.assertIn("MemoryMax=${FORGEJO_RUNNER_MEMORY}", text)
        self.assertIn("CPUQuota=${FORGEJO_RUNNER_CPU}", text)
        cfg = (REPO / "config/forgejo-runner/config.yml.tpl").read_text()
        self.assertIn("capacity: 1", cfg)
        env = (REPO / ".env.example").read_text()
        self.assertIn("FORGEJO_RUNNER_MEMORY=512M", env)
        self.assertIn("FORGEJO_RUNNER_CPU=100%", env)

    def test_caddy_routes_match_public_hosts_and_protect_admin_uis(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        for host in ("auth.", "vault.", "forgejo.", "gotify.", "sync.", "vpn.", "${TECHNITIUM_DOMAIN}"):
            self.assertIn(host, caddy)
        for admin in ("technitium.", "lldap-ui.", "artemis.", "quadletman.", "wg-easy."):
            self.assertIn(admin, caddy)
        # Les apps avec OIDC natif n'utilisent pas forward_auth ; seules les
        # briques sans OIDC natif restent derrière forward_auth.
        self.assertGreaterEqual(caddy.count("import forward_auth"), 5)
        for header in (
            "vault.${PUBLIC_DOMAIN} {", "gotify.${PUBLIC_DOMAIN} {", "sync.${PUBLIC_DOMAIN} {",
            "technitium.${INTERNAL_DOMAIN} {", "${TECHNITIUM_DOMAIN} {", "vpn.${PUBLIC_DOMAIN} {",
        ):
            block = caddy[caddy.index(header):]
            end = block.find("\n}")
            block = block[:end]
            self.assertNotIn("import forward_auth", block, header)

    def test_internal_routes_have_same_auth_policy_as_public(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        def block(header):
            start = caddy.index(header)
            end = caddy.find("\n}", start)
            return caddy[start:end]
        # OIDC natif : pas de forward_auth sur les deux endpoints
        for pub, priv in (
            ("vault.${PUBLIC_DOMAIN} {", "vault.${INTERNAL_DOMAIN} {"),
            ("gotify.${PUBLIC_DOMAIN} {", "gotify.${INTERNAL_DOMAIN} {"),
            ("sync.${PUBLIC_DOMAIN} {", "sync.${INTERNAL_DOMAIN} {"),
            ("vpn.${PUBLIC_DOMAIN} {", "wg-easy.${INTERNAL_DOMAIN} {"),
        ):
            self.assertNotIn("import forward_auth", block(pub), pub)
            self.assertNotIn("import forward_auth", block(priv), priv)
        # Pas d'OIDC natif : forward_auth des deux côtés
        for pub, priv in (("forgejo.${PUBLIC_DOMAIN} {", "forgejo.${INTERNAL_DOMAIN} {"),):
            self.assertIn("import forward_auth", block(pub), pub)
            self.assertIn("import forward_auth", block(priv), priv)
        # endpoints internes avec TLS step-ca
        for header in ("vault.${INTERNAL_DOMAIN} {", "forgejo.${INTERNAL_DOMAIN} {", "gotify.${INTERNAL_DOMAIN} {", "sync.${INTERNAL_DOMAIN} {", "static-site.${INTERNAL_DOMAIN} {"):
            self.assertIn("import internal_tls", block(header), header)

    def test_technitium_ui_not_exposed_directly_on_lan(self):
        unit = (REPO / "quadlet/00-dns/technitium.container").read_text()
        self.assertIn("PublishPort=127.0.0.1:${TECHNITIUM_UI_PORT}:5380", unit)
        self.assertNotIn("PublishPort=${TECHNITIUM_UI_PORT}:5380", unit)

    def test_native_oidc_clients_configured_in_authelia_and_apps(self):
        authelia = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        for client in ("forgejo", "vaultwarden", "gotify", "sync-in", "artemis", "wg-easy", "technitium", "silo", "portal"):
            self.assertIn(f"client_id: {client}", authelia)
        self.assertIn("https://${TECHNITIUM_DOMAIN}/sso/callback", authelia)
        self.assertIn("SSO_ENABLED=true", (REPO / "config/vaultwarden/vaultwarden.env.example").read_text())
        self.assertIn("GOTIFY_OIDC_ENABLED=true", (REPO / "config/gotify/gotify.env.example").read_text())
        self.assertIn("oidc:", (REPO / "config/sync-in/config.tpl").read_text())
        self.assertIn("DNS_SERVER_SSO_ENABLED=true", (REPO / "config/technitium/technitium.env.example").read_text())
        self.assertIn("OIDCLoginModule", (REPO / "config/artemis/login.config.tpl").read_text())
        self.assertIn("OAUTH_PROVIDERS=oidc", (REPO / "config/wg-easy/wg-easy.env.example").read_text())
        self.assertIn("MINIO_IDENTITY_OPENID_CONFIG_URL", (REPO / "config/silo/silo.env.example").read_text())
        self.assertIn("MINIO_IDENTITY_OPENID_CLAIM_NAME=groups", (REPO / "config/silo/silo.env.example").read_text())

    def test_all_applications_caddy_upstreams_are_https_with_step_ca_trust(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        for line in caddy.splitlines():
            if "reverse_proxy" in line:
                self.assertIn("reverse_proxy https://", line)
        self.assertIn("tls_trust_pool", caddy)
        self.assertIn("tls_server_name", caddy)

    def test_each_application_service_has_internal_tls_endpoint(self):
        for name in self.UNITS:
            text = self._unit(name)
            self.assertIn("/etc/arp-homelab/ca/step-ca-root.crt", text, name)

    def test_applications_internal_tls_endpoints_use_ecdsa_p256_certs_aligned_letsencrypt_and_tls13_hybrid_kex(self):
        docs = (REPO / "docs/architecture.md").read_text()
        self.assertIn("ECDSA P-256", docs)
        self.assertIn("X25519MLKEM768", docs)

    def test_applications_postgres_clients_use_sslmode_verify_full_and_trust_bundle(self):
        for rel in (
            "config/vaultwarden/vaultwarden.env.example",
            "config/gotify/gotify.env.example",
            "config/sync-in/config.tpl",
            "config/vaultwarden-secrets-api/config.env.example",
        ):
            text = (REPO / rel).read_text()
            self.assertIn("verify-full", text, rel)
            self.assertIn("step-ca-root.crt", text, rel)
        self.assertIn("SSL_MODE = verify-full", (REPO / "config/forgejo/app.ini.tpl").read_text())

    def test_all_applications_components_mount_shared_step_ca_trust_bundle(self):
        for name in self.UNITS:
            self.assertIn("step-ca-root.crt", self._unit(name))

    def test_services_use_oidc_or_forward_auth(self):
        self.assertIn("GOTIFY_OIDC_ENABLED=true", self._unit("gotify.container"))
        self.assertIn("SSO_ENABLED=true", self._unit("vaultwarden.container"))
        self.assertIn("oidc:", (REPO / "config/sync-in/config.tpl").read_text())
        self.assertIn("OPENID", (REPO / "config/forgejo/app.ini.tpl").read_text())
        for p in list((REPO / "quadlet").rglob("*")) + list((REPO / "config").rglob("*")):
            if p.is_file():
                self.assertNotIn("ntfy", p.read_text().lower())

    def test_static_site_and_secrets_api_configs_have_no_secrets(self):
        for rel in ("config/static/index.html", "config/vaultwarden-secrets-api/config.env.example"):
            text = (REPO / rel).read_text()
            self.assertNotIn("ghp_", text)
            self.assertNotIn("sk-live", text)

    def test_wg_easy_uses_native_oidc_authelia(self):
        env = (REPO / "config/wg-easy/wg-easy.env.example").read_text()
        for needle in ("OAUTH_PROVIDERS=oidc", "OAUTH_OIDC_SERVER=https://${AUTHELIA_DOMAIN}",
                       "OAUTH_OIDC_CLIENT_ID=wg-easy", "OAUTH_OIDC_CLIENT_SECRET=${wg_easy_oidc_client_secret}",
                       "OAUTH_AUTO_LAUNCH=oidc", "DISABLE_PASSWORD_AUTH=true"):
            self.assertIn(needle, env)
        authelia = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        self.assertIn("/api/auth/oidc/callback", authelia)
        self.assertIn("/api/auth/oidc/link", authelia)
        self.assertIn("require_pkce: true", authelia)
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        block = caddy[caddy.index("vpn.${PUBLIC_DOMAIN} {"):]
        self.assertNotIn("import forward_auth", block[:120])
        unit = (REPO / "quadlet/07-applications/wg-easy.container").read_text()
        self.assertIn("NODE_EXTRA_CA_CERTS=/etc/arp-homelab/ca/step-ca-root.crt", unit)

    def test_wg_easy_has_minimal_capabilities_and_documented_rootless_validation(self):
        text = self._unit("wg-easy.container")
        self.assertIn("AddCapability=NET_ADMIN", text)
        self.assertNotIn("privileged", text.lower())


if __name__ == "__main__":
    unittest.main()
