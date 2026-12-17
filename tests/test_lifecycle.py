import json
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from scripts import lifecycle

REPO = Path(__file__).resolve().parent.parent


class TestLifecycle(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        root = Path(self.tmp.name)
        self.config = root / "config"
        self.quadlet = root / "quadlet"
        self.systemd = root / "systemd"
        self.state = root / "state"
        self.releases = self.state / "releases"
        for d in (self.config, self.quadlet, self.systemd):
            d.mkdir(parents=True)
        (self.config / "caddy").mkdir()
        (self.config / "caddy" / "Caddyfile").write_text("v1")
        (self.config / "secrets").mkdir()
        (self.config / "secrets" / "postgres_admin_password").write_text("TOPSECRETVALUE")
        (self.quadlet / "caddy.container").write_text("Image=v1")
        (self.systemd / "arp-homelab-cert-renew.timer").write_text("[Timer]")
        (self.systemd / "other-user.service").write_text("[Unit]")
        self.env = {"HOMELAB_CONFIG_DIR": str(self.config), "IMAGE_CADDY": "localhost/caddy:1"}

    def tearDown(self):
        self.tmp.cleanup()

    def test_snapshot_creates_manifest_without_secrets(self):
        rid = lifecycle.create_snapshot(self.config, self.quadlet, self.systemd, self.releases, REPO, self.env)
        rdir = self.releases / rid
        self.assertTrue((rdir / "manifest.json").exists())
        manifest = json.loads((rdir / "manifest.json").read_text())
        self.assertEqual(manifest["schema_version"], 1)
        self.assertIn("git_rev", manifest)
        self.assertEqual(manifest["images"]["IMAGE_CADDY"], "localhost/caddy:1")
        self.assertTrue(any(k.endswith("Caddyfile") for k in manifest["files"]))
        self.assertFalse((rdir / "config/secrets").exists())
        self.assertFalse((rdir / "systemd/other-user.service").exists())
        self.assertNotIn("TOPSECRETVALUE", (rdir / "manifest.json").read_text())

    def test_restore_snapshot_preserves_secrets_and_unrelated_systemd_units(self):
        rid = lifecycle.create_snapshot(self.config, self.quadlet, self.systemd, self.releases, REPO, self.env)
        (self.config / "caddy" / "Caddyfile").write_text("broken")
        (self.quadlet / "caddy.container").write_text("Image=broken")
        lifecycle.restore_snapshot(self.releases, rid, self.config, self.quadlet, self.systemd)
        self.assertEqual((self.config / "caddy" / "Caddyfile").read_text(), "v1")
        self.assertEqual((self.quadlet / "caddy.container").read_text(), "Image=v1")
        self.assertEqual((self.config / "secrets" / "postgres_admin_password").read_text(), "TOPSECRETVALUE")
        self.assertTrue((self.systemd / "other-user.service").exists())

    def test_rollback_restores_previous_release_and_updates_history(self):
        old = lifecycle.create_snapshot(self.config, self.quadlet, self.systemd, self.releases, REPO, self.env, label="applied")
        (self.config / "caddy" / "Caddyfile").write_text("v2")
        (self.quadlet / "caddy.container").write_text("Image=v2")
        self.env["IMAGE_CADDY"] = "localhost/caddy:2"
        new = lifecycle.create_snapshot(self.config, self.quadlet, self.systemd, self.releases, REPO, self.env, label="applied")
        lifecycle.set_current_release(self.state, new, action="apply")
        (self.config / "caddy" / "Caddyfile").write_text("broken")
        calls = []
        target = lifecycle.rollback(
            self.releases, self.state, self.config, self.quadlet, self.systemd, self.env,
            runner=lambda cmd, check=False: calls.append(cmd),
        )
        self.assertEqual(target, old)
        self.assertEqual((self.config / "caddy" / "Caddyfile").read_text(), "v1")
        self.assertEqual(lifecycle.get_current_release(self.state), old)
        history = (self.state / "history.jsonl").read_text()
        self.assertIn("rollback", history)
        self.assertTrue(any("daemon-reload" in " ".join(c) for c in calls))

    def test_rollback_dry_run_does_not_modify(self):
        rid = lifecycle.create_snapshot(self.config, self.quadlet, self.systemd, self.releases, REPO, self.env, label="applied")
        lifecycle.set_current_release(self.state, rid, action="apply")
        (self.config / "caddy" / "Caddyfile").write_text("current")
        lifecycle.rollback(
            self.releases, self.state, self.config, self.quadlet, self.systemd, self.env,
            target=rid, dry_run=True, runner=mock.Mock(),
        )
        self.assertEqual((self.config / "caddy" / "Caddyfile").read_text(), "current")

    def test_cleanup_releases_keeps_newest(self):
        ids = []
        for i in range(3):
            (self.config / "caddy" / "Caddyfile").write_text(f"v{i}")
            ids.append(lifecycle.create_snapshot(self.config, self.quadlet, self.systemd, self.releases, REPO, self.env, label=f"r{i}"))
        lifecycle.cleanup_releases(self.releases, keep=1)
        remaining = [r["release_id"] for r in lifecycle.list_releases(self.releases)]
        self.assertEqual(len(remaining), 1)

    def test_bootstrap_mentions_transactional_snapshot(self):
        src = (REPO / "scripts/bootstrap.py").read_text()
        self.assertIn("pre-apply", src)
        self.assertIn("auto-rollback", src)
        self.assertIn("healthcheck", src)


if __name__ == "__main__":
    unittest.main()
