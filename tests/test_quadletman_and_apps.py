import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestQuadletmanAndApps(unittest.TestCase):
    def test_quadletman_route_requires_auth_on_internal_and_public_sso_hosts(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        for header in ("quadletman.${INTERNAL_DOMAIN} {", "quadletman.${PUBLIC_DOMAIN} {"):
            self.assertIn(header, caddy)
            block = caddy[caddy.index(header):]
            block = block[:block.find("\n}")]
            self.assertIn("import forward_auth", block)
            self.assertIn("reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443", block)
        internal_block = caddy[caddy.index("quadletman.${INTERNAL_DOMAIN} {"):]
        internal_block = internal_block[:internal_block.find("\n}")]
        self.assertIn("import internal_tls", internal_block)

    def test_quadletman_env_has_secure_cookies_and_no_test_auth_user(self):
        env = (REPO / "host/quadletman/quadletman.env.example").read_text()
        self.assertIn("QUADLETMAN_SECURE_COOKIES=true", env)
        self.assertNotIn("QUADLETMAN_TEST_AUTH_USER", env)
        self.assertIn("SSL_CERT_FILE=/etc/arp-homelab/ca/step-ca-root.crt", env)

    def test_external_app_contract_mentions_image_secrets_oidc_no_code(self):
        doc = (REPO / "docs/external-apps.md").read_text()
        for word in ("Image", "OIDC", "secrets", "sslmode=verify-full", "vaultwarden-secrets-api"):
            self.assertIn(word, doc)
        self.assertIn("pas dans ce dépôt", doc)

    def test_apps_dir_contains_no_business_app_code_or_secrets(self):
        for p in (REPO / "apps").rglob("*"):
            if p.is_file():
                self.assertNotIn(p.suffix, {".py", ".go", ".js", ".ts"})
                text = p.read_text(errors="ignore")
                self.assertNotIn("ghp_", text)
                self.assertNotIn("sk-live", text)


if __name__ == "__main__":
    unittest.main()
