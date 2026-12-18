import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestRestore(unittest.TestCase):
    def test_restore_script_and_runbook(self):
        script = (REPO / "scripts/restore.sh").read_text()
        self.assertIn("restic restore", script)
        self.assertIn("RESTIC_REPOSITORY", script)
        self.assertTrue((REPO / "docs/runbook-cutover.md").exists())
        runbook = (REPO / "docs/runbook-cutover.md").read_text()
        self.assertIn("make backup", runbook)
        self.assertIn("make restore", runbook)
        makefile = (REPO / "Makefile").read_text()
        self.assertIn("check-health", makefile)
        self.assertIn("restore", makefile)


if __name__ == "__main__":
    unittest.main()
