import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestQuadletmanAndApps(unittest.TestCase):
    def test_quadletman_route_requires_auth_and_no_direct_public_exposure(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertIn("quadletman.${INTERNAL_DOMAIN}", caddy)
        self.assertNotIn("quadletman.${PUBLIC_DOMAIN}", caddy)
        block_start = caddy.index("quadletman.${INTERNAL_DOMAIN}")
        block = caddy[block_start:block_start + 400]
        self.assertIn("forward_auth", block)
        self.assertIn("import internal_tls", block)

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
