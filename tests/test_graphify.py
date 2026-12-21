import json
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestGraphifyProject(unittest.TestCase):
    def test_opencode_skill_plugin_and_agents_wiring_are_present(self):
        skill = REPO / ".opencode/skills/graphify/SKILL.md"
        plugin = REPO / ".opencode/plugins/graphify.js"
        agents = REPO / "AGENTS.md"
        self.assertTrue(skill.exists())
        self.assertIn("name: graphify", skill.read_text()[:200])
        self.assertTrue(plugin.exists())
        plugin_text = plugin.read_text()
        self.assertIn("graphify-out", plugin_text)
        self.assertIn("graph.json", plugin_text)
        self.assertIn("## graphify", agents.read_text())
        self.assertIn("graphify query", agents.read_text())
        self.assertNotIn("ANTHROPIC_API_KEY", plugin.read_text())

    def test_graphify_ignore_excludes_generated_and_vendor_artifacts(self):
        ignore = (REPO / ".graphifyignore").read_text()
        for pattern in ("portal/web/static/architecture-archify*.html", "docs/screenshots/", "graphify-out/cache/"):
            self.assertIn(pattern, ignore)
        gitignore = (REPO / ".gitignore").read_text()
        for pattern in ("graphify-out/cache/", "graphify-out/.graphify_*"):
            self.assertIn(pattern, gitignore)

    def test_graph_artifacts_are_present_and_quote_free_paths(self):
        graph_path = REPO / "graphify-out/graph.json"
        self.assertTrue(graph_path.exists())
        graph = json.loads(graph_path.read_text())
        self.assertEqual(graph["graph"]["schema_version"], 1)
        self.assertIn("graphify_version", graph["graph"])
        self.assertGreater(len(graph["nodes"]), 100)
        self.assertGreater(len(graph["links"]), 100)
        node_ids = {n["id"] for n in graph["nodes"]}
        self.assertIn("server_server_handlearchifyarchitecture", node_ids)
        self.assertIn("hawtioproxy_server", node_ids)
        self.assertIn("lldapproxy_server", node_ids)
        report = (REPO / "graphify-out/GRAPH_REPORT.md").read_text()
        self.assertIn("# Graph Report - arp-homelab", report)
        self.assertIn("God Nodes", report)
        self.assertTrue((REPO / "graphify-out/graph.html").exists())
        self.assertGreater((REPO / "graphify-out/graph.html").stat().st_size, 10_000)
        # Le graphe doit rester portable : pas de chemins absolus de poste.
        self.assertNotIn("/home/app/github/arp-homelab", graph_path.read_text())

    def test_makefile_exposes_graphify_targets(self):
        makefile = (REPO / "Makefile").read_text()
        self.assertIn("graphify:", makefile)
        self.assertIn("graphify-update:", makefile)
        self.assertIn("--code-only", makefile)


if __name__ == "__main__":
    unittest.main()
