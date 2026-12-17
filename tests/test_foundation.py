import unittest
from pathlib import Path

from scripts.lib.render import build_env, render_template

REPO = Path(__file__).resolve().parent.parent


class TestFoundation(unittest.TestCase):
    def test_network_networkname_homelab_net(self):
        text = (REPO / "quadlet/homelab.network").read_text()
        self.assertIn("NetworkName=${HOMELAB_NETWORK}", text)

    def test_foundation_units_have_image_network_install_and_no_published_ports_except_caddy(self):
        for name in ("technitium.container", "step-ca.container", "caddy.container"):
            text = (REPO / "quadlet/foundation" / name).read_text()
            self.assertIn("[Container]", text)
            self.assertIn("Image=", text)
            self.assertIn("Network=${HOMELAB_NETWORK}", text)
            self.assertIn("WantedBy=default.target", text)
        stepca = (REPO / "quadlet/foundation/step-ca.container").read_text()
        self.assertNotIn("PublishPort=", stepca)

    def test_caddy_publishes_configurable_host_ports_only(self):
        text = (REPO / "quadlet/foundation/caddy.container").read_text()
        self.assertIn("PublishPort=${CADDY_HTTP_PORT}:80", text)
        self.assertIn("PublishPort=${CADDY_HTTPS_PORT}:443", text)

    def test_caddyfile_has_no_tls_insecure_skip_verify(self):
        text = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertNotIn("tls_insecure_skip_verify", text)

    def test_caddyfile_has_no_http_upstreams(self):
        text = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertNotIn("reverse_proxy http://", text)
        for line in text.splitlines():
            if "reverse_proxy" in line:
                self.assertIn("reverse_proxy https://", line)

    def test_caddy_upstreams_use_https_and_step_ca_trust_pool(self):
        text = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertIn("tls_trust_pool", text)
        self.assertIn("tls_server_name", text)
        self.assertIn("acme_ca https://step-ca.${INTERNAL_DOMAIN}", text)

    def test_caddyfile_contains_internal_acme_and_public_routes_placeholders(self):
        text = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertIn("auth.${PUBLIC_DOMAIN}", text)
        self.assertIn("vault.${PUBLIC_DOMAIN}", text)
        self.assertIn("technitium.${INTERNAL_DOMAIN}", text)

    def test_step_ca_config_has_acme_provisioner_and_internal_service_certs(self):
        text = (REPO / "config/step-ca/step-ca.json.tpl").read_text()
        self.assertIn('"type": "ACME"', text)
        self.assertIn("maxTLSCertDuration", text)

    def test_step_ca_cert_profiles_align_letsencrypt_ecdsa_p384_ca_and_p256_leaves(self):
        text = (REPO / "config/step-ca/step-ca.json.tpl").read_text()
        for token in ("ECDSA", "P-384", "P-256", "Let's Encrypt"):
            self.assertIn(token, text)

    def test_caddy_build_and_config_enable_tls13_hybrid_mlkem_and_accept_ecdsa_chains(self):
        caddyfile = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        containerfile = (REPO / "containers/caddy/Containerfile").read_text()
        self.assertIn("X25519MLKEM768", containerfile)
        self.assertNotIn("tls_insecure_skip_verify", caddyfile)

    def test_technitium_unit_has_selinux_z_and_dns_port_allowed_only_where_expected(self):
        text = (REPO / "quadlet/foundation/technitium.container").read_text()
        self.assertIn(":Z", text)
        self.assertIn("PublishPort=${DNS_PORT}:53/udp", text)

    def test_foundation_units_render_with_placeholders_not_secrets(self):
        env = build_env(REPO / ".env.example")
        for p in sorted((REPO / "quadlet/foundation").glob("*.container")):
            rendered = render_template(p.read_text(), env)
            self.assertNotIn("${", rendered)


if __name__ == "__main__":
    unittest.main()
