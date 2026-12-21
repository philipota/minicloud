import json
import re
import unittest
from pathlib import Path

from scripts.lib.render import build_env, render_template

REPO = Path(__file__).resolve().parent.parent

OIDC_CLIENTS = (
    "forgejo", "vaultwarden", "gotify", "sync-in", "artemis",
    "technitium", "portal", "silo", "wg-easy",
)
PUBLIC_ADMIN_HOSTS = (
    "technitium.ar-philipot.fr",
    "vpn.ar-philipot.fr",
    "lldap-ui.ar-philipot.fr",
    "quadletman.ar-philipot.fr",
    "artemis.ar-philipot.fr",
    "silo.ar-philipot.fr",
    "crowdsec.ar-philipot.fr",
    "vaultwarden-secrets-api.ar-philipot.fr",
)


def _client_block(cfg: str, client_id: str) -> str:
    start = cfg.index(f"      - client_id: {client_id}\n")
    nxt = cfg.find("\n      - client_id:", start + 1)
    if nxt == -1:
        nxt = cfg.index("\nnotifier:", start)
    return cfg[start:nxt]


class TestSSO(unittest.TestCase):
    def test_authelia_session_is_shared_across_public_subdomains_and_long_lived(self):
        cfg = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        session = cfg[cfg.index("session:"):cfg.index("\nstorage:")]
        self.assertIn("name: authelia_session", session)
        self.assertIn("expiration: 12h", session)
        self.assertIn("inactivity: 1h", session)
        self.assertIn("domain: '${PUBLIC_DOMAIN}'", session)
        self.assertIn("authelia_url: 'https://${AUTHELIA_DOMAIN}'", session)

    def test_authelia_passkey_login_and_management_are_enabled(self):
        cfg = render_template(
            (REPO / "config/authelia/configuration.yml.tpl").read_text(),
            build_env(REPO / ".env.example"),
        )
        self.assertIn("\nwebauthn:\n", cfg)
        block = cfg[cfg.index("\nwebauthn:\n"):cfg.index("\nauthentication_backend:")] if "\nauthentication_backend:" in cfg else cfg[cfg.index("\nwebauthn:\n"):]
        for needle in (
            "disable: false",
            "enable_passkey_login: true",
            "experimental_enable_passkey_uv_two_factors: true",
            "display_name: 'ARP Cloud'",
            "prohibit_backup_eligibility: false",
            "user_verification: 'required'",
            "discoverability: 'preferred'",
        ):
            self.assertIn(needle, block, needle)

    def test_portal_exposes_passkey_and_mfa_management_entrypoint(self):
        account = (REPO / "portal/web/src/routes/account/+page.svelte").read_text()
        sidebar = (REPO / "portal/web/src/lib/components/AppSidebar.svelte").read_text()
        self.assertIn("Passkeys", account)
        self.assertIn("me.passkeys_url", account)
        self.assertIn("Passkeys", sidebar)
        self.assertIn("me.passkeys_url", sidebar)
        api = (REPO / "portal/internal/server/api.go").read_text()
        self.assertIn("/settings/two-factor-authentication", api)

    def test_all_oidc_clients_skip_consent_for_silent_sso(self):
        cfg = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        for client in OIDC_CLIENTS:
            block = _client_block(cfg, client)
            self.assertIn("consent_mode: implicit", block, client)
            self.assertRegex(block, r"authorization_policy:\s*(two_factor|'admins')", client)

    def test_admin_interfaces_require_admins_and_mfa_before_general_public_rule(self):
        cfg = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        rendered = render_template(cfg, build_env(REPO / ".env.example"))
        acl = rendered[rendered.index("access_control:"):rendered.index("\nidentity_providers:")]
        admin_idx = acl.index("subject: 'group:admins'")
        public_rule_header = "- domain:\n        - 'ar-philipot.fr'\n        - '*.ar-philipot.fr'"
        public_idx = acl.index(public_rule_header)
        self.assertLess(admin_idx, public_idx, "la règle admin doit précéder la règle publique générale")
        admin_rule = acl[:public_idx]
        for host in PUBLIC_ADMIN_HOSTS:
            self.assertIn(f"'{host}'", admin_rule, host)
        public_rule = acl[public_idx:]
        self.assertIn("policy: two_factor", public_rule)

    def test_caddy_public_admin_uis_are_behind_forward_auth_and_internal_tls(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        for host in (
            "lldap-ui.${PUBLIC_DOMAIN}",
            "crowdsec.${PUBLIC_DOMAIN}",
            "quadletman.${PUBLIC_DOMAIN}",
            "vaultwarden-secrets-api.${PUBLIC_DOMAIN}",
        ):
            header = host + " {"
            self.assertIn(header, caddy)
            start = caddy.index(header)
            end = caddy.find("\n}", start)
            block = caddy[start:end]
            self.assertIn("import forward_auth", block, host)
            self.assertIn("reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443", block, host)
            internal_name = host.replace("${PUBLIC_DOMAIN}", "${INTERNAL_DOMAIN}")
            self.assertIn(f'import upstream "{internal_name}"', block, host)

    def test_caddy_forward_auth_uses_internal_tls_https_with_step_ca_trust(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        block = caddy[caddy.index("(forward_auth) {"):caddy.index("\n}\n\n# --- Sites publics")]
        self.assertIn("forward_auth https://auth.${PUBLIC_DOMAIN} {", block)
        self.assertNotIn(":${AUTHELIA_PORT}", block)
        self.assertIn("uri /api/authz/forward-auth", block)
        self.assertIn("copy_headers Remote-User Remote-Groups Remote-Email Remote-Name", block)
        self.assertIn("transport http", block)
        self.assertIn("tls_server_name auth.${PUBLIC_DOMAIN}", block)
        self.assertIn("tls_trust_pool file /etc/arp-homelab/ca/step-ca-root.crt", block)

    def test_internal_tls_serves_public_auth_with_step_ca_for_containers(self):
        gw = (REPO / "config/internal-tls/Caddyfile.tpl").read_text()
        self.assertIn("auth.${PUBLIC_DOMAIN} {", gw)
        block = gw[gw.index("auth.${PUBLIC_DOMAIN} {"):]
        block = block[:block.find("\n}")]
        self.assertIn("import tls_step_ca", block)
        self.assertIn("reverse_proxy http://authelia:${AUTHELIA_PORT}", block)
        internal_unit = (REPO / "quadlet/02-ingress/internal-tls.container").read_text()
        caddy_unit = (REPO / "quadlet/02-ingress/caddy.container").read_text()
        self.assertIn("NetworkAlias=auth.${PUBLIC_DOMAIN}", internal_unit)
        self.assertNotIn("NetworkAlias=auth.${PUBLIC_DOMAIN}", caddy_unit)

    def test_lldap_ui_uses_sso_proxy_without_local_login(self):
        gw = (REPO / "config/internal-tls/Caddyfile.tpl").read_text()
        self.assertIn("reverse_proxy http://portal:${LLDAP_SSO_PROXY_PORT}", gw)
        self.assertNotIn("reverse_proxy http://lldap:${LLDAP_UI_PORT}", gw)
        unit = (REPO / "quadlet/07-applications/portal.container").read_text()
        self.assertIn("Secret=lldap_admin_password,type=mount,target=/run/secrets/lldap_admin_password,mode=0444", unit)
        env = (REPO / "config/portal/portal.env.example").read_text()
        for needle in (
            "PORTAL_LLDAP_PROXY_LISTEN_ADDR=0.0.0.0:${LLDAP_SSO_PROXY_PORT}",
            "PORTAL_LLDAP_UPSTREAM_URL=http://lldap:${LLDAP_UI_PORT}",
            "PORTAL_LLDAP_ADMIN_USER=admin",
            "PORTAL_LLDAP_ADMIN_PASSWORD_FILE=/run/secrets/lldap_admin_password",
            "PORTAL_LLDAP_REQUIRED_GROUP=admins",
            "PORTAL_LLDAP_PROXY_ALLOWED_SOURCE=internal-tls.${INTERNAL_DOMAIN}",
            "PORTAL_LLDAP_COOKIE_SECURE=true",
        ):
            self.assertIn(needle, env, needle)
        self.assertIn("LLDAP_SSO_PROXY_PORT=17171", (REPO / ".env.example").read_text())
        self.assertNotIn("lldap-secret", env)

    def test_artemis_console_uses_sso_proxy_preserving_broker_auth(self):
        gw = (REPO / "config/internal-tls/Caddyfile.tpl").read_text()
        self.assertIn("reverse_proxy http://portal:${ARTEMIS_SSO_PROXY_PORT}", gw)
        self.assertNotIn("reverse_proxy http://artemis:${ARTEMIS_CONSOLE_PORT}", gw)
        unit = (REPO / "quadlet/07-applications/portal.container").read_text()
        self.assertIn("Secret=artemis_admin_password,type=mount,target=/run/secrets/artemis_admin_password,mode=0444", unit)
        env = (REPO / "config/portal/portal.env.example").read_text()
        for needle in (
            "PORTAL_ARTEMIS_PROXY_LISTEN_ADDR=0.0.0.0:${ARTEMIS_SSO_PROXY_PORT}",
            "PORTAL_ARTEMIS_UPSTREAM_URL=http://artemis:${ARTEMIS_CONSOLE_PORT}",
            "PORTAL_ARTEMIS_ADMIN_USER=admin",
            "PORTAL_ARTEMIS_ADMIN_PASSWORD_FILE=/run/secrets/artemis_admin_password",
            "PORTAL_ARTEMIS_REQUIRED_GROUP=admins",
            "PORTAL_ARTEMIS_PROXY_ALLOWED_SOURCE=internal-tls.${INTERNAL_DOMAIN}",
            "PORTAL_ARTEMIS_COOKIE_SECURE=true",
        ):
            self.assertIn(needle, env, needle)
        self.assertIn("ARTEMIS_SSO_PROXY_PORT=17172", (REPO / ".env.example").read_text())
        # Le broker et Hawtio conservent leur authentification JAAS réelle : le
        # proxy exécute un login admin, il ne désactive pas la sécurité.
        self.assertIn("OIDCLoginModule", (REPO / "config/artemis/login.config.tpl").read_text())
        self.assertIn("PropertiesLoginModule", (REPO / "config/artemis/login.config.tpl").read_text())
        self.assertNotIn("hawtio.authenticationEnabled=false", (REPO / "config/artemis/entrypoint.sh.tpl").read_text())
        self.assertIn('roles="amq,admin,mqtt"', (REPO / "config/artemis/management.xml.tpl").read_text())

    def test_node_and_public_issuer_clients_trust_internal_step_ca(self):
        sync_in = (REPO / "quadlet/07-applications/sync-in.container").read_text()
        self.assertIn("NODE_EXTRA_CA_CERTS=/etc/arp-homelab/ca/step-ca-root.crt", sync_in)
        self.assertIn("SSL_CERT_FILE=/etc/arp-homelab/ca/step-ca-root.crt", sync_in)

    def test_forgejo_uses_authelia_headers_for_silent_web_sso(self):
        app_ini = (REPO / "config/forgejo/app.ini.tpl").read_text()
        for needle in (
            "INSTALL_LOCK = true",
            "ENABLE_REVERSE_PROXY_AUTHENTICATION = true",
            "ENABLE_REVERSE_PROXY_AUTO_REGISTRATION = true",
            "ENABLE_REVERSE_PROXY_EMAIL = true",
            "ENABLE_REVERSE_PROXY_FULL_NAME = true",
            "ENABLE_INTERNAL_SIGNIN = false",
            "ALLOW_ONLY_EXTERNAL_REGISTRATION = true",
            "SHOW_REGISTRATION_BUTTON = false",
            "REVERSE_PROXY_AUTHENTICATION_USER = Remote-User",
            "REVERSE_PROXY_AUTHENTICATION_EMAIL = Remote-Email",
            "REVERSE_PROXY_AUTHENTICATION_FULL_NAME = Remote-Name",
        ):
            self.assertIn(needle, app_ini, needle)
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        for header in ("forgejo.${PUBLIC_DOMAIN} {", "forgejo.${INTERNAL_DOMAIN} {"):
            block = caddy[caddy.index(header):]
            block = block[:block.find("\n}")]
            self.assertIn("import forward_auth", block)

    def test_silo_oidc_uses_public_issuer_for_shared_browser_session(self):
        env = (REPO / "config/silo/silo.env.example").read_text()
        self.assertIn(
            "MINIO_IDENTITY_OPENID_CONFIG_URL=https://${AUTHELIA_DOMAIN}/.well-known/openid-configuration",
            env,
        )
        self.assertNotIn("https://authelia.${INTERNAL_DOMAIN}/.well-known/openid-configuration", env)

    def test_catalog_links_all_services_through_public_sso_domain(self):
        env = build_env(REPO / ".env.example")
        rendered = render_template((REPO / "config/portal/catalog.json.tpl").read_text(), env)
        data = json.loads(rendered)
        by_id = {svc["id"]: svc for svc in data["services"]}
        for svc in data["services"]:
            self.assertTrue(svc.get("url_public"), f"{svc['id']} doit avoir une URL publique SSO")
            self.assertIn(".ar-philipot.fr", svc["url_public"], svc["id"])
            self.assertNotIn(".home.lab", svc["url_public"], svc["id"])
        self.assertEqual(by_id["directory"]["url_public"], "https://lldap-ui.ar-philipot.fr")
        self.assertEqual(by_id["security"]["url_public"], "https://crowdsec.ar-philipot.fr")
        self.assertEqual(by_id["secrets"]["url_public"], "https://vaultwarden-secrets-api.ar-philipot.fr")
        if "containers" in by_id:
            self.assertEqual(by_id["containers"]["url_public"], "https://quadletman.ar-philipot.fr")

    def test_public_hosts_env_lists_new_sso_admin_interfaces(self):
        env = build_env(REPO / ".env.example")
        public_hosts = set(env["PUBLIC_HOSTS"].split(","))
        for host in ("lldap-ui", "crowdsec", "quadletman", "vaultwarden-secrets-api"):
            self.assertIn(host, public_hosts, host)


if __name__ == "__main__":
    unittest.main()
