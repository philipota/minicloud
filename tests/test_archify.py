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

    def test_archify_levels_and_sequence_candidates_are_validated_and_embedded(self):
        levels = {
            "arp-homelab-context.architecture.json": "architecture-archify-context.html",
            "arp-homelab-logical.architecture.json": "architecture-archify-logical.html",
            "arp-homelab-sso.sequence.json": "architecture-archify-sso.html",
        }
        for source_name, html_name in levels.items():
            source = json.loads((REPO / "docs/archify" / source_name).read_text())
            self.assertEqual(source["schema_version"], 1)
            html_path = REPO / "portal/web/static" / html_name
            self.assertTrue(html_path.exists(), html_name)
            self.assertGreater(html_path.stat().st_size, 500_000)
            html = html_path.read_text(errors="ignore")
            self.assertIn("archify-diagram-title", html)
        context = json.loads((REPO / "docs/archify/arp-homelab-context.architecture.json").read_text())
        self.assertEqual(context["diagram_type"], "architecture")
        ids = {c["id"] for c in context["components"]}
        for expected in ("edge", "identity", "apps", "data", "ops", "pcloud"):
            self.assertIn(expected, ids)
        logical = json.loads((REPO / "docs/archify/arp-homelab-logical.architecture.json").read_text())
        self.assertEqual(logical["diagram_type"], "architecture")
        logical_ids = {c["id"] for c in logical["components"]}
        for expected in ("edge", "sso", "directory", "portal", "collab", "storage", "broker", "security_ops"):
            self.assertIn(expected, logical_ids)
        sso = json.loads((REPO / "docs/archify/arp-homelab-sso.sequence.json").read_text())
        self.assertEqual(sso["diagram_type"], "sequence")
        labels = " ".join(
            [m["label"] for m in sso["messages"]]
            + [p.get("label", "") + " " + p.get("sublabel", "") for p in sso["participants"]]
        ).lower()
        for needle in ("passkey", "webauthn", "lldap", "hawtio", "jaas", "oidc"):
            self.assertIn(needle, labels, needle)
        self.assertIn("arp-homelab — contexte et blocs logiques",
                      (REPO / "portal/web/static/architecture-archify-context.html").read_text(errors="ignore"))
        self.assertIn("arp-homelab — blocs logiques détaillés",
                      (REPO / "portal/web/static/architecture-archify-logical.html").read_text(errors="ignore"))
        self.assertIn("arp-homelab — parcours SSO passkey et proxys",
                      (REPO / "portal/web/static/architecture-archify-sso.html").read_text(errors="ignore"))


if __name__ == "__main__":
    unittest.main()
