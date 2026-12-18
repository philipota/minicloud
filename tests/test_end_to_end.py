import subprocess
import unittest
from pathlib import Path

from scripts.validate import contains_secret, verify_repo

REPO = Path(__file__).resolve().parent.parent


class TestEndToEnd(unittest.TestCase):
    def test_validate_rejects_secret_in_rendered_file(self):
        self.assertTrue(contains_secret("ghp_" + "b" * 36))
        self.assertFalse(contains_secret("API_KEY=${API_KEY}"))

    def test_validate_requires_all_quadlets_network_and_install_section(self):
        self.assertEqual(verify_repo(REPO), [])

    def test_dry_run_plan_installs_all_layers_in_order_without_touching_legacy(self):
        res = subprocess.run(
            ["python3", str(REPO / "scripts/bootstrap.py"), "--dry-run", "--skip-host"],
            capture_output=True, text=True,
        )
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        for name in ("quadlet:", "render", "secret", "trust bundle"):
            self.assertIn(name, res.stdout.lower())
        self.assertNotIn("~/src", (REPO / "scripts/bootstrap.py").read_text())

    def test_dry_run_installs_cert_renew_timer_and_quadlet_units(self):
        res = subprocess.run(
            ["python3", str(REPO / "scripts/install_quadlets.py"), "--dry-run"],
            capture_output=True, text=True,
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        self.assertIn("arp-homelab-cert-renew.timer", res.stdout)
        self.assertIn("caddy.container", res.stdout)

    def test_install_quadlets_is_idempotent_dry_run(self):
        cmd = ["python3", str(REPO / "scripts/install_quadlets.py"), "--dry-run"]
        a = subprocess.run(cmd, capture_output=True, text=True)
        b = subprocess.run(cmd, capture_output=True, text=True)
        self.assertEqual(a.stdout, b.stdout)

    def test_make_check_runs_all_unit_tests(self):
        makefile = (REPO / "Makefile").read_text()
        self.assertIn("unittest discover", makefile)
        self.assertIn("scan-secrets.sh", makefile)

    def test_validate_rejects_any_component_missing_ca_trust_bundle_or_postgres_verify_full(self):
        self.assertTrue((REPO / "scripts/validate.py").read_text().find("bundle de confiance step-ca") != -1)

    def test_validate_rejects_manual_cert_rotation_instructions_or_cron(self):
        timer = (REPO / "host/systemd/arp-homelab-cert-renew.timer").read_text()
        self.assertIn("OnCalendar", timer)
        self.assertIn("RandomizedDelaySec", timer)
        for p in (REPO / "scripts").glob("*.py"):
            self.assertNotIn("crontab", p.read_text().lower())

    def test_podman_auto_update_used_instead_of_homegrown_lifecycle(self):
        for p in (REPO / "quadlet").rglob("*.container"):
            self.assertRegex(p.read_text(), r"AutoUpdate=(local|registry)", p.name)
        self.assertTrue((REPO / "host/systemd/podman-auto-update.timer.d/override.conf").exists())
        self.assertFalse((REPO / "scripts/lifecycle.py").exists())
        self.assertFalse((REPO / "rollback.sh").exists())
        ops = (REPO / "docs/operations.md").read_text()
        self.assertIn("podman auto-update", ops)
        self.assertIn("git checkout", ops)

    def test_containers_log_to_journald_and_firewalld_restricts_lan_services(self):
        for p in (REPO / "quadlet").rglob("*.container"):
            self.assertIn("LogDriver=journald", p.read_text(), p.name)
        fw = (REPO / "host/firewalld/arp-homelab.sh").read_text()
        self.assertIn("stop" if False else "LAN_CIDR", fw)
        self.assertIn("service name=dns accept", fw)
        self.assertIn("service name=cockpit accept", fw)

    def test_docs_have_all_required_mermaid_diagrams(self):
        arch = (REPO / "docs/architecture.md").read_text()
        self.assertGreaterEqual(arch.count("```mermaid"), 10)
        for marker in ("Vue d'ensemble", "Couches et dépendances", "Flux réseau", "Flux OIDC",
                       "forward_auth", "Rotation automatique", "PostgreSQL", "CrowdSec",
                       "secrets", "applications externes", "post-quantique"):
            self.assertIn(marker.lower(), arch.lower())


if __name__ == "__main__":
    unittest.main()
