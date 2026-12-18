import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestBackup(unittest.TestCase):
    def test_backup_uses_restic_and_pg_dumpall(self):
        script = (REPO / "scripts/backup.sh").read_text()
        self.assertIn("restic", script)
        self.assertIn("pg_dumpall", script)
        self.assertIn("RESTIC_REPOSITORY", script)
        self.assertIn("--keep-daily", script)
        self.assertTrue((REPO / "host/systemd/arp-homelab-backup.service").exists())
        self.assertTrue((REPO / "host/systemd/arp-homelab-backup.timer").exists())
        self.assertIn("backup.env", (REPO / "host/backup/backup.env.example").read_text())


if __name__ == "__main__":
    unittest.main()
