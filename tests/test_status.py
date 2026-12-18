import unittest
from pathlib import Path
from types import SimpleNamespace

from scripts.lib.render import build_env
from scripts.status import collect_status

REPO = Path(__file__).resolve().parent.parent


class TestStatus(unittest.TestCase):
    def test_status_collects_services_and_missing_secrets(self):
        env = build_env(REPO / ".env.example")
        def runner(cmd, **kwargs):
            if cmd[:3] == ["systemctl", "--user", "is-active"]:
                active = cmd[3] in ("caddy.service", "podman-auto-update.timer")
                return SimpleNamespace(returncode=0 if active else 3, stdout="active\n" if active else "inactive\n", stderr="")
            return SimpleNamespace(returncode=0, stdout="", stderr="")
        status = collect_status(REPO, env, runner=runner)
        self.assertEqual(status["services"]["caddy.service"], "active")
        self.assertEqual(status["services"]["postgres.service"], "inactive")
        self.assertEqual(status["timers"]["podman-auto-update.timer"], "active")
        self.assertTrue(status["missing_secrets"])

    def test_step_ca_init_and_cert_renew_wired(self):
        self.assertTrue((REPO / "scripts/step_ca_init.sh").exists())
        self.assertIn("step ca init", (REPO / "scripts/step_ca_init.sh").read_text())
        self.assertIn("step ca renew", (REPO / "scripts/cert_renew.py").read_text())
        self.assertIn("step_ca_init.sh", (REPO / "scripts/bootstrap.py").read_text())


if __name__ == "__main__":
    unittest.main()
