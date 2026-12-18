import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
IMAGE = "docker.io/library/caddy:latest"


def _podman_ready() -> bool:
    if not shutil.which("podman"):
        return False
    try:
        if subprocess.run(["podman", "image", "exists", IMAGE], capture_output=True).returncode != 0:
            return False
        return subprocess.run(["podman", "info"], capture_output=True).returncode == 0
    except Exception:
        return False


@unittest.skipUnless(_podman_ready(), "Podman/image caddy indisponible")
class TestRuntimePodman(unittest.TestCase):
    def test_userns_keep_id_preserves_app_ownership_on_bind_mount(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        with tempfile.TemporaryDirectory(dir=base) as d:
            data = Path(d)
            res = subprocess.run(
                ["podman", "run", "--rm", "--network=none", "--userns=keep-id:uid=999,gid=999",
                 "-v", f"{data}:/data:Z", IMAGE, "sh", "-c", "id -u; id -g; echo ok > /data/out.txt"],
                capture_output=True, text=True,
            )
            self.assertEqual(res.returncode, 0, res.stderr)
            self.assertEqual(res.stdout.split(), ["999", "999"])
            out = data / "out.txt"
            st = out.stat()
            self.assertEqual((st.st_uid, st.st_gid), (os.getuid(), os.getgid()))
            self.assertEqual(out.read_text().strip(), "ok")


if __name__ == "__main__":
    unittest.main()
