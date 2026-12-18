import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

from scripts.lib.render import build_env, render_template

REPO = Path(__file__).resolve().parent.parent
IMAGE = "docker.io/library/caddy:2.10"


def _ready() -> bool:
    if not shutil.which("podman") or not shutil.which("openssl"):
        return False
    return subprocess.run(["podman", "image", "exists", IMAGE], capture_output=True).returncode == 0


@unittest.skipUnless(_ready(), "Podman/image caddy/openssl indisponible")
class TestRuntimeCaddy(unittest.TestCase):
    def _validate(self, template: str, dest_name: str):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        with tempfile.TemporaryDirectory(dir=base) as d:
            tmp = Path(d)
            env = build_env(REPO / ".env.example")
            cfg = tmp / dest_name
            cfg.parent.mkdir(parents=True, exist_ok=True)
            cfg.write_text(render_template((REPO / template).read_text(), env))
            root = tmp / "step-ca-root.crt"
            subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                            "-keyout", os.devnull, "-out", str(root), "-subj", "/CN=test", "-days", "1"],
                           check=True, capture_output=True)
            res = subprocess.run(
                ["podman", "run", "--rm", "--network=none",
                 "-v", f"{tmp}:/etc/caddy:Z",
                 "-v", f"{root}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                 IMAGE, "caddy", "validate", "--adapter", "caddyfile", "--config", f"/etc/caddy/{dest_name}"],
                capture_output=True, text=True,
            )
            self.assertEqual(res.returncode, 0, res.stdout + res.stderr)

    def test_main_caddyfile_is_valid(self):
        self._validate("config/caddy/Caddyfile.tpl", "Caddyfile")

    def test_internal_tls_caddyfile_is_valid(self):
        self._validate("config/internal-tls/Caddyfile.tpl", "internal-tls/Caddyfile")


if __name__ == "__main__":
    unittest.main()
