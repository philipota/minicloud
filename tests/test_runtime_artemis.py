import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

from scripts.lib.render import build_env, render_template

REPO = Path(__file__).resolve().parent.parent
IMAGE = "docker.io/apache/activemq-artemis:2.44.0"


def _ready() -> bool:
    if not shutil.which("podman") or not shutil.which("openssl"):
        return False
    return subprocess.run(["podman", "image", "exists", IMAGE], capture_output=True).returncode == 0


@unittest.skipUnless(_ready(), "Podman/image Artemis/openssl indisponible")
class TestRuntimeArtemis(unittest.TestCase):
    def test_artemis_starts_with_mqtt_tls_wss_and_app_owned_data(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        name = f"arp-artemis-test-{os.getpid()}"
        with tempfile.TemporaryDirectory(dir=base) as d:
            tmp = Path(d)
            config = tmp / "config"
            certs = tmp / "certs"
            data = tmp / "data"
            ca = tmp / "ca"
            for p in (config, certs, data, ca):
                p.mkdir()
                os.chmod(p, 0o700)
            env = build_env(REPO / ".env.example")
            for src, dst in [
                ("config/artemis/entrypoint.sh.tpl", "entrypoint.sh"),
                ("config/artemis/broker.xml.tpl", "broker.xml"),
                ("config/artemis/login.config.tpl", "login.config"),
            ]:
                (config / dst).write_text(render_template((REPO / src).read_text(), env))
            os.chmod(config / "entrypoint.sh", 0o750)
            subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                            "-keyout", str(certs / "server.key"), "-out", str(certs / "server.crt"),
                            "-subj", "/CN=artemis.home.lab", "-days", "1"], check=True, capture_output=True)
            subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                            "-keyout", os.devnull, "-out", str(ca / "step-ca-root.crt"),
                            "-subj", "/CN=test-ca", "-days", "1"], check=True, capture_output=True)
            keypass = tmp / "keypass"
            keypass.write_text("testkeystorepass")
            os.chmod(keypass, 0o600)
            subprocess.run(["openssl", "pkcs12", "-export", "-name", "artemis",
                            "-in", str(certs / "server.crt"), "-inkey", str(certs / "server.key"),
                            "-out", str(certs / "server.p12"), "-passout", f"file:{keypass}"],
                           check=True, capture_output=True)
            cmd = [
                "timeout", "18", "podman", "run", "--rm", "--name", name, "--network=none",
                "--userns=keep-id:uid=1001,gid=1001",
                "-v", f"{config}:/config:ro,Z", "-v", f"{certs}:/certs:Z",
                "-v", f"{data}:/var/lib/artemis-instance:Z",
                "-v", f"{ca / 'step-ca-root.crt'}:/etc/arp-homelab/ca/step-ca-root.crt:ro,Z",
                "-e", "ARTEMIS_INSTANCE_DIR=/var/lib/artemis-instance",
                "-e", "ARTEMIS_ADMIN_USER=admin", "-e", "ARTEMIS_ADMIN_PASSWORD=testAdminPass123",
                "-e", "ARTEMIS_KEYSTORE_PASSWORD=testkeystorepass",
                "-e", "ARTEMIS_MQTT_USER=mqtt", "-e", "ARTEMIS_MQTT_PASSWORD=testMqttPass123",
                "--entrypoint", "/bin/sh", IMAGE, "/config/entrypoint.sh",
            ]
            try:
                res = subprocess.run(cmd, capture_output=True, text=True)
            finally:
                subprocess.run(["podman", "rm", "-f", name], capture_output=True)
            log = res.stdout + res.stderr
            self.assertIn("Started EPOLL Acceptor at 0.0.0.0:8883 for protocols [MQTT]", log)
            self.assertIn("Started EPOLL Acceptor at 0.0.0.0:8884 for protocols [MQTT]", log)
            self.assertIn("Server is now active", log)
            broker = data / "etc" / "broker.xml"
            self.assertTrue(broker.exists())
            st = broker.stat()
            self.assertEqual((st.st_uid, st.st_gid), (os.getuid(), os.getgid()))


if __name__ == "__main__":
    unittest.main()
