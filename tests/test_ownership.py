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

    def test_userns_injection_for_non_root_images(self):
        from types import SimpleNamespace
        from scripts.lib.userns import inject_userns, resolve_userns
        unit = "[Container]\nContainerName=app\nImage=docker.io/example/app:1\n"
        out = inject_userns(unit, "keep-id:uid=999,gid=999")
        self.assertIn("UserNS=keep-id:uid=999,gid=999", out)
        self.assertEqual(inject_userns(out, "keep-id:uid=1,gid=1").count("UserNS="), 1)
        # override explicite (pas d'appel podman)
        env = {"USERNS_POSTGRES": "keep-id:uid=999,gid=999"}
        self.assertEqual(resolve_userns("docker.io/library/postgres:18", "postgres", env, runner=None, inspect_images=False), "keep-id:uid=999,gid=999")
        # image root => pas de UserNS
        def root_runner(cmd, **kwargs):
            return SimpleNamespace(returncode=0, stdout="", stderr="")
        self.assertIsNone(resolve_userns("docker.io/example/root:1", "rootapp", {}, runner=root_runner, inspect_images=True))
        # image non-root numérique => keep-id
        def app_runner(cmd, **kwargs):
            if cmd[:3] == ["podman", "image", "inspect"]:
                return SimpleNamespace(returncode=0, stdout="1000:1000\n", stderr="")
            return SimpleNamespace(returncode=1, stdout="", stderr="")
        self.assertEqual(resolve_userns("docker.io/example/app:1", "app", {}, runner=app_runner, inspect_images=True), "keep-id:uid=1000,gid=1000")

    def test_podman_secrets_mounted_for_services_using_run_secrets(self):
        for rel in ("quadlet/05-identity/authelia.container", "quadlet/06-messaging/lavinmq.container",
                    "quadlet/07-applications/forgejo.container", "quadlet/07-applications/sync-in.container",
                    "quadlet/03-security-detection/crowdsec.container"):
            self.assertIn("Secret=", (REPO / rel).read_text(), rel)
        self.assertIn("podman=not dry_run", (REPO / "scripts/bootstrap.py").read_text())

    def test_healthchecks_present_for_auto_update_rollback(self):
        self.assertIn("HealthCmd=/usr/bin/pg_isready", (REPO / "quadlet/04-data/postgres.container").read_text())
        self.assertIn("Notify=healthy", (REPO / "quadlet/04-data/postgres.container").read_text())
        self.assertTrue((REPO / "host/journald/99-arp-homelab.conf").exists())

    def test_bootstrap_refuses_root_and_checks_ownership(self):
        src = (REPO / "scripts/bootstrap.py").read_text()
        self.assertIn("os.geteuid() == 0", src)
        self.assertIn("check_data_ownership", src)


if __name__ == "__main__":
    unittest.main()
