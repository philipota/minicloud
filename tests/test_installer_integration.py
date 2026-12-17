import hashlib
import json
import subprocess
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from scripts import package_release

REPO = Path(__file__).resolve().parent.parent


class MockGitHub:
    """Serveur HTTP local simulant l'API GitHub Releases + assets."""

    def __init__(self):
        self.routes: dict[str, tuple[int, bytes, str]] = {}
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), self._handler())
        self.port = self.server.server_address[1]
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    @property
    def base(self) -> str:
        return f"http://127.0.0.1:{self.port}"

    def add_release(self, tag: str, asset_dir: Path, corrupt_checksum: bool = False):
        version = tag.lstrip("v")
        archive_name = f"arp-homelab-{version}.tar.gz"
        archive = (asset_dir / archive_name).read_bytes()
        self.routes[f"/assets/{tag}/{archive_name}"] = (200, archive, "application/gzip")
        sha = hashlib.sha256(archive).hexdigest()
        if corrupt_checksum:
            sha = "0" * 64
        sums = f"{sha}  {archive_name}\n".encode()
        self.routes[f"/assets/{tag}/SHA256SUMS"] = (200, sums, "text/plain")
        release = {
            "tag_name": tag,
            "assets": [
                {"name": archive_name, "browser_download_url": f"{self.base}/assets/{tag}/{archive_name}"},
                {"name": "SHA256SUMS", "browser_download_url": f"{self.base}/assets/{tag}/SHA256SUMS"},
            ],
        }
        body = json.dumps(release).encode()
        self.routes[f"/repos/owner/arp-homelab/releases/tags/{tag}"] = (200, body, "application/json")
        if tag == "v0.2.0":
            self.routes["/repos/owner/arp-homelab/releases/latest"] = (200, body, "application/json")

    def _handler(self):
        outer = self

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                route = outer.routes.get(self.path)
                if not route:
                    self.send_response(404)
                    self.end_headers()
                    return
                status, body, ctype = route
                self.send_response(status)
                self.send_header("Content-Type", ctype)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, format, *args):
                pass

        return Handler

    def close(self):
        self.server.shutdown()
        self.server.server_close()


class TestInstallerIntegration(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        self.github = MockGitHub()
        for tag in ("v0.1.0", "v0.2.0"):
            dist = self.root / f"dist-{tag}"
            package_release.build_archive(REPO, dist, tag.lstrip("v"))
            self.github.add_release(tag, dist)

    def tearDown(self):
        self.github.close()
        self.tmp.cleanup()

    def _run(self, *args):
        env = dict(**__import__("os").environ)
        env["HOMELAB_GITHUB_API_URL"] = self.github.base
        return subprocess.run(
            ["python3", str(REPO / "scripts/installer.py"),
             "--github-repo", "owner/arp-homelab",
             "--install-root", str(self.root / "opt"),
             "--env-file", str(self.root / "install.env"),
             "--no-sudo", "--skip-stack-install", *args],
            capture_output=True, text=True, env=env,
        )

    def test_self_update_install_version_switch_and_rollback(self):
        # 1. installe explicitement v0.1.0
        r = self._run("--version", "v0.1.0")
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        current = self.root / "opt/current"
        self.assertTrue(current.is_symlink())
        self.assertEqual(current.resolve().name, "v0.1.0")
        self.assertTrue((self.root / "install.env").exists())

        # 2. auto-update vers la dernière release (v0.2.0)
        r = self._run()
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        self.assertEqual(current.resolve().name, "v0.2.0")

        # 3. rollback installateur vers la release précédente
        r = self._run("--rollback")
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        self.assertEqual(current.resolve().name, "v0.1.0")

    def test_bad_checksum_aborts_before_install(self):
        dist = self.root / "dist-bad"
        package_release.build_archive(REPO, dist, "0.3.0")
        self.github.add_release("v0.3.0", dist, corrupt_checksum=True)
        r = self._run("--version", "v0.3.0")
        self.assertNotEqual(r.returncode, 0)
        self.assertFalse((self.root / "opt/releases/v0.3.0").exists())
        self.assertIn("checksum", (r.stdout + r.stderr).lower())


if __name__ == "__main__":
    unittest.main()
