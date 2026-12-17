import re
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestRepoHygiene(unittest.TestCase):
    def test_gitignore_covers_secret_files(self):
        text = (REPO / ".gitignore").read_text()
        for pat in ("secrets/", ".env", "*.pem", "*.key"):
            self.assertIn(pat, text)

    def test_env_example_has_no_literal_secret_values(self):
        for line in (REPO / ".env.example").read_text().splitlines():
            if not line or line.startswith("#") or "=" not in line:
                continue
            key, value = line.split("=", 1)
            if re.search(r"(?i)(password|secret|token|api_key)", key) and not key.startswith("IMAGE_") and not key.endswith(("_PORT", "_FILE", "_PATH", "_HOST", "_DIR", "_URL")):
                self.assertTrue(value.startswith("${") or value.startswith("<") or value == "", line)

    def test_scan_secrets_rejects_fake_token(self):
        token = "ghp_" + "a" * 36
        with tempfile.TemporaryDirectory() as d:
            p = Path(d) / "leak.txt"
            p.write_text(token + "\n")
            res = subprocess.run(
                ["bash", str(REPO / "scripts/scan-secrets.sh"), str(p)],
                capture_output=True, text=True,
            )
            self.assertEqual(res.returncode, 1)
            self.assertNotIn(token, res.stdout + res.stderr)

    def test_scan_secrets_accepts_placeholder(self):
        with tempfile.TemporaryDirectory() as d:
            p = Path(d) / "ok.txt"
            p.write_text("API_KEY=${API_KEY}\n")
            res = subprocess.run(
                ["bash", str(REPO / "scripts/scan-secrets.sh"), str(p)],
                capture_output=True, text=True,
            )
            self.assertEqual(res.returncode, 0, res.stderr)


if __name__ == "__main__":
    unittest.main()
