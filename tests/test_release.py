import subprocess
import tarfile
import tempfile
import unittest
from pathlib import Path

from scripts import installer, package_release

REPO = Path(__file__).resolve().parent.parent


class TestRelease(unittest.TestCase):
    def test_package_release_creates_archive_without_git_or_secrets(self):
        with tempfile.TemporaryDirectory() as d:
            archive, sums, standalone = package_release.build_archive(REPO, Path(d), "0.1.0-test")
            self.assertTrue(archive.exists())
            self.assertTrue(sums.exists())
            self.assertTrue(standalone.exists())
            text = sums.read_text()
            self.assertIn(archive.name, text)
            expected = package_release.sha256(archive)
            self.assertIn(expected, text)
            with tarfile.open(archive, "r:gz") as tf:
                names = tf.getnames()
            self.assertTrue(any(n.endswith("install-release.sh") for n in names))
            self.assertTrue(any(n.endswith("scripts/installer.py") for n in names))
            self.assertTrue(any(n.endswith("VERSION") for n in names))
            self.assertFalse(any("/.git/" in n for n in names))
            self.assertFalse(any("/secrets/" in n for n in names))

    def test_repo_slug_parsing(self):
        self.assertEqual(installer.parse_repo_slug("owner/arp-homelab"), "owner/arp-homelab")
        self.assertEqual(installer.repo_slug_from_remote("git@github.com:owner/arp-homelab.git"), "owner/arp-homelab")
        self.assertEqual(installer.repo_slug_from_remote("https://github.com/owner/arp-homelab.git"), "owner/arp-homelab")
        with self.assertRaises(ValueError):
            installer.parse_repo_slug("CHANGE_ME/arp-homelab")

    def test_checksum_and_asset_selection(self):
        self.assertEqual(installer.checksum_for("abc  file.tar.gz\n", "file.tar.gz"), "abc")
        release = {"tag_name": "v0.1.0", "assets": [
            {"name": "other.txt", "browser_download_url": "x"},
            {"name": "arp-homelab-0.1.0.tar.gz", "browser_download_url": "y"},
        ]}
        asset = installer.select_asset(release, lambda n: n.endswith(".tar.gz"))
        self.assertEqual(asset["name"], "arp-homelab-0.1.0.tar.gz")

    def test_install_release_archive_and_current_symlink(self):
        with tempfile.TemporaryDirectory() as d:
            d = Path(d)
            archive, _, _ = package_release.build_archive(REPO, d / "dist", "0.1.0-test")
            root = d / "opt"
            target = installer.install_release_archive(archive, "v0.1.0-test", root, use_sudo=False)
            self.assertTrue((target / "install.sh").exists())
            self.assertEqual(installer.current_release(root), "v0.1.0-test")
            self.assertEqual(installer.list_releases(root), ["v0.1.0-test"])

    def test_installer_no_self_update_dry_run_uses_local_repo(self):
        with tempfile.TemporaryDirectory() as d:
            env_file = Path(d) / "install.env"
            res = subprocess.run(
                ["python3", str(REPO / "scripts/installer.py"), "--no-self-update",
                 "--dry-run", "--skip-host", "--env-file", str(env_file)],
                capture_output=True, text=True,
            )
            self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
            self.assertIn("mode dépôt local", res.stdout)

    def test_workflow_and_docs_release_self_update(self):
        wf = (REPO / ".github/workflows/release.yml").read_text()
        self.assertIn("package_release.py", wf)
        self.assertIn("gh release create", wf)
        self.assertIn("SHA256SUMS", wf)
        docs = (REPO / "README.md").read_text() + (REPO / "docs/operations.md").read_text()
        self.assertIn("install-release.sh", docs)
        self.assertIn("--rollback", docs)
        self.assertIn("HOMELAB_GITHUB_REPO", docs)


if __name__ == "__main__":
    unittest.main()
