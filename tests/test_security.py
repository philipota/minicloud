import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestSecurity(unittest.TestCase):
    def test_step_ca_is_in_security_group(self):
        self.assertTrue((REPO / "quadlet/01-security-pki/step-ca.container").exists())

    def test_crowdsec_reads_caddy_logs_volume(self):
        unit = (REPO / "quadlet/03-security-detection/crowdsec.container").read_text()
        self.assertIn("/config/logs:ro,z", unit)
        acq = (REPO / "config/crowdsec/acquis.yaml.tpl").read_text()
        self.assertIn("/config/logs/caddy.log", acq)

    def test_caddy_protects_crowdsec_internal_and_public_sso_hosts(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        for header in ("crowdsec.${INTERNAL_DOMAIN} {", "crowdsec.${PUBLIC_DOMAIN} {"):
            self.assertIn(header, caddy)
            block = caddy[caddy.index(header):]
            block = block[:block.find("\n}")]
            self.assertIn("import forward_auth", block)
        self.assertIn("forward_auth", caddy)

    def test_caddy_to_crowdsec_bouncer_uses_https_step_ca(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertIn("reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443", caddy)
        self.assertIn("tls_trust_pool file /etc/arp-homelab/ca/step-ca-root.crt", caddy)
        gw = (REPO / "config/internal-tls/Caddyfile.tpl").read_text()
        self.assertIn("reverse_proxy http://crowdsec:${CROWDSEC_PORT}", gw)
        self.assertIn("import tls_step_ca", gw)

    def test_crowdsec_config_references_secret_not_literal(self):
        cfg = (REPO / "config/crowdsec/config.yaml.tpl").read_text()
        self.assertIn("/run/secrets/crowdsec_bouncer_key", cfg)
        self.assertNotIn("api_key:", cfg.lower())

    def test_caddy_build_includes_crowdsec_plugin_pinned(self):
        cf = (REPO / "containers/caddy/Containerfile").read_text()
        self.assertIn("caddy-crowdsec-bouncer@v0.8.0", cf)


if __name__ == "__main__":
    unittest.main()
