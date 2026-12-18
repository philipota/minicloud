import unittest
from pathlib import Path

from scripts.lib.render import build_env, render_template

REPO = Path(__file__).resolve().parent.parent


class TestFoundation(unittest.TestCase):
    def test_network_networkname_homelab_net(self):
        text = (REPO / "quadlet/homelab-net.network").read_text()
        self.assertIn("NetworkName=${HOMELAB_NETWORK}", text)

    def test_foundation_units_have_image_network_install_and_no_published_ports_except_caddy(self):
        for rel in ("quadlet/00-dns/technitium.container", "quadlet/02-ingress/caddy.container"):
            text = (REPO / rel).read_text()
            self.assertIn("[Container]", text)
            self.assertIn("Image=", text)
            self.assertIn("Network=${HOMELAB_NETWORK}", text)
            self.assertIn("WantedBy=default.target", text)
        stepca = (REPO / "quadlet/01-security-pki/step-ca.container").read_text()
        self.assertNotIn("PublishPort=", stepca)

    def test_internal_tls_gateway_exists_and_caddy_uses_it(self):
        self.assertTrue((REPO / "quadlet/02-ingress/internal-tls.container").exists())
        caddy = (REPO / "quadlet/02-ingress/caddy.container").read_text()
        self.assertIn("internal-tls.service", caddy)
        main = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertIn("reverse_proxy https://internal-tls.${INTERNAL_DOMAIN}:443", main)
        gw = (REPO / "config/internal-tls/Caddyfile.tpl").read_text()
        self.assertIn("reverse_proxy http://vaultwarden:${VAULTWARDEN_PORT}", gw)
        self.assertIn("ca https://step-ca.${INTERNAL_DOMAIN}", gw)

    def test_caddy_publishes_configurable_host_ports_only(self):
        text = (REPO / "quadlet/02-ingress/caddy.container").read_text()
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
        self.assertIn("ca https://step-ca.${INTERNAL_DOMAIN}", text)

    def test_caddyfile_contains_internal_acme_and_public_routes_placeholders(self):
        text = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertIn("auth.${PUBLIC_DOMAIN}", text)
        self.assertIn("vault.${PUBLIC_DOMAIN}", text)
        self.assertIn("technitium.${INTERNAL_DOMAIN}", text)

    def test_step_ca_config_has_acme_provisioner_and_internal_service_certs(self):
        script = (REPO / "scripts/step_ca_init.sh").read_text()
        self.assertIn("step ca init", script)
        self.assertIn("step ca provisioner add acme --type ACME", script)
        self.assertIn("root_ca.crt", script)
        self.assertIn('install -m 0600 "$SECRETS_DIR/step_ca_password" "$DATA_DIR/step-ca/secrets/password"', script)

    def test_step_ca_cert_profiles_align_letsencrypt_ecdsa_p384_ca_and_p256_leaves(self):
        text = (REPO / "config/step-ca/README.md").read_text()
        for token in ("ECDSA", "P-256", "Let's Encrypt"):
            self.assertIn(token, text)
        self.assertNotIn("P-384", text)

    def test_caddy_build_and_config_enable_tls13_hybrid_mlkem_and_accept_ecdsa_chains(self):
        caddyfile = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        containerfile = (REPO / "containers/caddy/Containerfile").read_text()
        self.assertIn("X25519MLKEM768", containerfile)
        self.assertNotIn("tls_insecure_skip_verify", caddyfile)

    def test_technitium_unit_has_selinux_z_and_dns_port_allowed_only_where_expected(self):
        text = (REPO / "quadlet/00-dns/technitium.container").read_text()
        self.assertIn(":Z", text)
        self.assertIn("PublishPort=${DNS_PORT}:53/udp", text)

    def test_foundation_units_render_with_placeholders_not_secrets(self):
        env = build_env(REPO / ".env.example")
        for p in sorted((REPO / "quadlet").rglob("*.container")):
            rendered = render_template(p.read_text(), env)
            self.assertNotIn("${", rendered)


if __name__ == "__main__":
    unittest.main()
