import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def make_env(tmp: Path, domain: str) -> Path:
    lines = (REPO / ".env.example").read_text().splitlines()
    overrides = {
        "HOMELAB_CONFIG_DIR": str(tmp / "config"),
        "HOMELAB_DATA_DIR": str(tmp / "data"),
        "HOMELAB_QUADLET_DIR": str(tmp / "quadlet"),
        "HOMELAB_SECRETS_DIR": str(tmp / "config" / "secrets"),
        "HOMELAB_SYSTEMD_USER_DIR": str(tmp / "systemd"),
        "HOMELAB_STATE_DIR": str(tmp / "state"),
        "HOMELAB_GITHUB_REPO": "owner/arp-homelab",
        "INTERNAL_DOMAIN": domain,
    }
    out = []
    for line in lines:
        key = line.split("=", 1)[0] if "=" in line and not line.startswith("#") else None
        out.append(f"{key}={overrides[key]}" if key in overrides else line)
    path = tmp / "install.env"
    path.write_text("\n".join(out) + "\n")
    return path


class TestCutover(unittest.TestCase):
    def test_update_then_rollback_by_reinstall(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        with tempfile.TemporaryDirectory(dir=base) as d:
            tmp = Path(d)
            env_file = make_env(tmp, "home.lab")
            cmd = ["python3", str(REPO / "scripts/bootstrap.py"), "--repo", str(REPO),
                   "--env-file", str(env_file), "--skip-host", "--skip-systemd"]
            r1 = subprocess.run(cmd, capture_output=True, text=True)
            self.assertEqual(r1.returncode, 0, r1.stdout + r1.stderr)
            caddy = (tmp / "config/caddy/Caddyfile").read_text()
            self.assertIn("home.lab", caddy)
            snapshot = tmp / "snapshot"
            shutil.copytree(tmp / "config", snapshot)
            # update : changement de domaine
            env_file.write_text(env_file.read_text().replace("home.lab", "lab2.test"))
            r2 = subprocess.run(cmd, capture_output=True, text=True)
            self.assertEqual(r2.returncode, 0, r2.stdout + r2.stderr)
            self.assertIn("lab2.test", (tmp / "config/caddy/Caddyfile").read_text())
            # rollback : on restaure l'ancienne config puis on réinstalle (équivalent git checkout <tag> && install.sh)
            shutil.rmtree(tmp / "config")
            shutil.copytree(snapshot, tmp / "config")
            env_file.write_text(env_file.read_text().replace("lab2.test", "home.lab"))
            r3 = subprocess.run(cmd, capture_output=True, text=True)
            self.assertEqual(r3.returncode, 0, r3.stdout + r3.stderr)
            self.assertIn("home.lab", (tmp / "config/caddy/Caddyfile").read_text())


if __name__ == "__main__":
    unittest.main()
