import os
import tempfile
import unittest
from pathlib import Path

from scripts.lib.render import build_env
from scripts.lib.storage import check_data_ownership, data_mount_relpaths, ensure_data_dirs

REPO = Path(__file__).resolve().parent.parent


class TestOwnership(unittest.TestCase):
    def test_all_data_mounts_discovered_and_no_u_suffix(self):
        env = build_env(REPO / ".env.example")
        rels = data_mount_relpaths(REPO, env)
        self.assertIn("postgres", rels)
        self.assertIn("caddy/data", rels)
        for p in (REPO / "quadlet").rglob("*.container"):
            self.assertNotIn(":U", p.read_text(), p.name)

    def test_ensure_data_dirs_creates_app_owned_directories(self):
        with tempfile.TemporaryDirectory() as d:
            env = build_env(REPO / ".env.example")
            env["HOMELAB_DATA_DIR"] = str(Path(d) / "data")
            created = ensure_data_dirs(REPO, env, uid=os.getuid(), gid=os.getgid())
            self.assertTrue((Path(d) / "data/postgres").is_dir())
            self.assertEqual((Path(d) / "data/postgres").stat().st_mode & 0o777, 0o700)
            self.assertEqual((Path(d) / "data/postgres").stat().st_uid, os.getuid())
            self.assertEqual(check_data_ownership(Path(d) / "data", os.getuid(), os.getgid()), [])
            self.assertTrue(check_data_ownership(Path(d) / "data", os.getuid() + 1, os.getgid()))
            self.assertTrue(created)

    def test_bootstrap_refuses_root_and_checks_ownership(self):
        src = (REPO / "scripts/bootstrap.py").read_text()
        self.assertIn("os.geteuid() == 0", src)
        self.assertIn("check_data_ownership", src)


if __name__ == "__main__":
    unittest.main()
