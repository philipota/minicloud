import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestNotify(unittest.TestCase):
    def test_failure_notification_configured(self):
        script = (REPO / "scripts/notify_failure.sh").read_text()
        self.assertIn("GOTIFY_URL", script)
        self.assertIn("X-Gotify-Key", script)
        self.assertTrue((REPO / "host/systemd/arp-homelab-notify@.service").exists())
        for p in (REPO / "quadlet").rglob("*.container"):
            self.assertIn("OnFailure=arp-homelab-notify@%n.service", p.read_text(), p.name)


if __name__ == "__main__":
    unittest.main()
