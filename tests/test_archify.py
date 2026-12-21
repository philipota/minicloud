import json
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestArchifyArchitecture(unittest.TestCase):
    def test_archify_source_covers_sso_passkeys_and_internal_proxies(self):
        source = json.loads((REPO / "docs/archify/arp-homelab.architecture.json").read_text())
        self.assertEqual(source["schema_version"], 1)
        self.assertEqual(source["diagram_type"], "architecture")
        self.assertEqual(source["meta"]["locale"], "en")
        self.assertEqual(source["meta"]["output"], "portal/web/static/architecture-archify.html")
        ids = {c["id"] for c in source["components"]}
        for expected in (
            "users", "caddy", "internal_tls", "authelia", "lldap", "step_ca",
            "postgres", "portal", "portal_agent", "artemis", "forgejo",
            "vaultwarden", "syncin", "gotify", "wgeasy", "technitium",
            "silo", "crowdsec", "secrets_api", "quadletman", "backup",
        ):
            self.assertIn(expected, ids, expected)
        labels = " ".join(
            [c.get("label", "") + " " + c.get("sublabel", "") + " " + c.get("detail", "") for c in source["components"]]
            + [e.get("label", "") for e in source["connections"]]
            + [item for card in source["cards"] for item in card["items"]]
        ).lower()
        for needle in ("passkey", "webauthn", "17171", "17172", "proxy sso", "oidc", "jaas"):
            self.assertIn(needle, labels, needle)
        connections = {(e["from"], e["to"]) for e in source["connections"]}
        self.assertIn(("portal", "lldap"), connections)
        self.assertIn(("portal", "artemis"), connections)
        self.assertIn(("internal_tls", "portal"), connections)
        self.assertIn(("portal_agent", "systemd"), connections)

    def test_generated_archify_html_is_embedded_for_portal(self):
        artifact = REPO / "portal/web/static/architecture-archify.html"
        self.assertTrue(artifact.exists())
        self.assertGreater(artifact.stat().st_size, 500_000)
        html = artifact.read_text(errors="ignore")
        self.assertIn("arp-homelab — architecture SSO, passkeys et proxys", html)
        self.assertIn("archify-diagram-title", html)
        self.assertIn("proxy SSO LLDAP", html)
        self.assertIn("proxy SSO Hawtio", html)
        self.assertIn("data-node-id", html)


if __name__ == "__main__":
    unittest.main()
