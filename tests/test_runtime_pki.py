import os
import re
import shutil
import subprocess
import tempfile
import time
import unittest
from pathlib import Path

from scripts.lib.render import build_env, render_template

REPO = Path(__file__).resolve().parent.parent
IMAGE_STEP_CA = "docker.io/smallstep/step-ca:0.31.0"
IMAGE_STEP_CLI = "docker.io/smallstep/step-cli:0.31.0"
IMAGE_CADDY = "docker.io/library/caddy:2.10"
CA_ALIAS = "step-ca.home.lab"


def _images_ready() -> bool:
    if not shutil.which("podman") or not shutil.which("openssl"):
        return False
    for image in (IMAGE_STEP_CA, IMAGE_STEP_CLI):
        if subprocess.run(["podman", "image", "exists", image], capture_output=True).returncode != 0:
            return False
    return True


def _cert_serial(cert: Path) -> str:
    return subprocess.run(
        ["openssl", "x509", "-in", str(cert), "-noout", "-serial"],
        capture_output=True, text=True, check=True,
    ).stdout.strip()


def _p12_serial(p12: Path, passfile: Path) -> str:
    pem = subprocess.run(
        ["openssl", "pkcs12", "-in", str(p12), "-passin", f"file:{passfile}",
         "-clcerts", "-nokeys"],
        capture_output=True, text=True, check=True,
    ).stdout
    return subprocess.run(
        ["openssl", "x509", "-noout", "-serial"],
        input=pem, capture_output=True, text=True, check=True,
    ).stdout.strip()


@unittest.skipUnless(_images_ready(), "Podman/images step-ca/step-cli/openssl indisponibles")
class TestRuntimePKI(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        cls._tmp_obj = tempfile.TemporaryDirectory(dir=base)
        cls.tmp = Path(cls._tmp_obj.name)
        for sub in ("data", "config", "secrets"):
            (cls.tmp / sub).mkdir()
            os.chmod(cls.tmp / sub, 0o700)
        cls.secrets = cls.tmp / "secrets"
        (cls.secrets / "step_ca_password").write_text("teststepcapass123")
        (cls.secrets / "step_ca_provisioner_password").write_text("testprovpass456")
        (cls.secrets / "artemis_key_password").write_text("testartemispass789")
        for p in cls.secrets.iterdir():
            os.chmod(p, 0o600)
        cls.network = f"arp-pki-net-{os.getpid()}"
        cls.ca_name = f"arp-pki-ca-{os.getpid()}"
        cls.env_file = cls.tmp / "env"
        cls.env_file.write_text(
            f"HOMELAB_DATA_DIR={cls.tmp}/data\n"
            f"HOMELAB_CONFIG_DIR={cls.tmp}/config\n"
            f"HOMELAB_SECRETS_DIR={cls.tmp}/secrets\n"
            f"HOMELAB_NETWORK={cls.network}\n"
            "HOMELAB_DATA_NETWORK=homelab-data\n"
            "INTERNAL_DOMAIN=home.lab\n"
            "STEP_CA_PORT=9000\n"
            f"IMAGE_STEP_CLI={IMAGE_STEP_CLI}\n"
            f"IMAGE_STEP_CA={IMAGE_STEP_CA}\n"
        )
        subprocess.run(["podman", "network", "rm", "-f", cls.network], capture_output=True)
        subprocess.run(["podman", "network", "create", cls.network], check=True, capture_output=True)
        subprocess.run(["podman", "rm", "-f", cls.ca_name], capture_output=True)
        try:
            res = subprocess.run(
                ["bash", str(REPO / "scripts/step_ca_init.sh"), str(cls.env_file)],
                capture_output=True, text=True,
            )
            if res.returncode != 0:
                raise AssertionError(res.stdout + res.stderr)
            res = subprocess.run([
                "podman", "run", "-d", "--name", cls.ca_name,
                "--network", cls.network, "--network-alias", CA_ALIAS,
                "--userns=keep-id:uid=1000,gid=1000",
                "-v", f"{cls.tmp}/data/step-ca:/home/step:z",
                "-e", "STEPPATH=/home/step", IMAGE_STEP_CA,
            ], capture_output=True, text=True)
            if res.returncode != 0:
                raise AssertionError(res.stdout + res.stderr)
            healthy = False
            for _ in range(30):
                check = subprocess.run([
                    "podman", "run", "--rm", "--user", "0", "--network", cls.network,
                    "-v", f"{cls.tmp}/config/ca:/ca:ro,z", IMAGE_STEP_CLI,
                    "step", "ca", "health", "--ca-url", f"https://{CA_ALIAS}:9000",
                    "--root", "/ca/step-ca-root.crt",
                ], capture_output=True)
                if check.returncode == 0:
                    healthy = True
                    break
                time.sleep(0.5)
            if not healthy:
                logs = subprocess.run(["podman", "logs", cls.ca_name], capture_output=True, text=True)
                raise AssertionError(f"step-ca non prêt: {logs.stdout}{logs.stderr}")
            res = subprocess.run(
                ["bash", str(REPO / "scripts/cert_bootstrap.sh"), str(cls.env_file)],
                capture_output=True, text=True,
            )
            if res.returncode != 0:
                raise AssertionError(res.stdout + res.stderr)
        except Exception:
            subprocess.run(["podman", "rm", "-f", cls.ca_name], capture_output=True)
            subprocess.run(["podman", "network", "rm", "-f", cls.network], capture_output=True)
            cls._tmp_obj.cleanup()
            raise

    @classmethod
    def tearDownClass(cls):
        subprocess.run(["podman", "rm", "-f", cls.ca_name], capture_output=True)
        subprocess.run(["podman", "network", "rm", "-f", cls.network], capture_output=True)
        cls._tmp_obj.cleanup()

    def test_step_ca_init_password_file_and_cert_bootstrap_chain_and_pkcs12(self):
        ca_password_file = self.tmp / "data/step-ca/secrets/password"
        self.assertTrue(ca_password_file.exists())
        self.assertEqual(ca_password_file.stat().st_mode & 0o777, 0o600)
        root = self.tmp / "config/ca/step-ca-root.crt"
        self.assertTrue(root.exists())
        for service in ("postgres", "lldap", "artemis"):
            crt = self.tmp / f"config/certs/{service}/server.crt"
            key = self.tmp / f"config/certs/{service}/server.key"
            self.assertTrue(crt.exists(), service)
            self.assertEqual(crt.read_text().count("BEGIN CERTIFICATE"), 2)
            self.assertEqual(key.stat().st_mode & 0o777, 0o600)
        artemis_crt = self.tmp / "config/certs/artemis/server.crt"
        info = subprocess.run(
            ["openssl", "x509", "-in", str(artemis_crt), "-noout", "-subject", "-ext", "subjectAltName"],
            capture_output=True, text=True, check=True,
        ).stdout
        self.assertIn("artemis.home.lab", info)
        blocks = re.findall(r"-----BEGIN CERTIFICATE-----.*?-----END CERTIFICATE-----",
                            artemis_crt.read_text(), flags=re.S)
        self.assertEqual(len(blocks), 2)
        leaf = self.tmp / "leaf.pem"
        intermediate = self.tmp / "intermediate.pem"
        leaf.write_text(blocks[0] + "\n")
        intermediate.write_text(blocks[1] + "\n")
        verify = subprocess.run(
            ["openssl", "verify", "-CAfile", str(root), "-untrusted", str(intermediate), str(leaf)],
            capture_output=True, text=True,
        )
        self.assertEqual(verify.returncode, 0, verify.stdout + verify.stderr)
        p12 = self.tmp / "config/certs/artemis/server.p12"
        self.assertTrue(p12.exists())
        self.assertEqual(p12.stat().st_mode & 0o777, 0o600)
        self.assertEqual(_cert_serial(artemis_crt), _p12_serial(p12, self.secrets / "artemis_key_password"))

    def test_cert_renew_rebuilds_artemis_pkcs12_and_reloads(self):
        cert = self.tmp / "config/certs/artemis/server.crt"
        p12 = self.tmp / "config/certs/artemis/server.p12"
        before = _cert_serial(cert)
        fakebin = self.tmp / "fakebin"
        fakebin.mkdir()
        log = self.tmp / "systemctl.log"
        fake = fakebin / "systemctl"
        fake.write_text(f'#!/bin/sh\necho "$*" >> {log}\nexit 0\n')
        os.chmod(fake, 0o755)
        env = dict(os.environ)
        env.update({
            "PATH": f"{fakebin}:{env.get('PATH', '')}",
            "HOMELAB_CONFIG_DIR": str(self.tmp / "config"),
            "HOMELAB_SECRETS_DIR": str(self.tmp / "secrets"),
            "HOMELAB_NETWORK": self.network,
            "STEP_CA_URL": f"https://{CA_ALIAS}:9000",
            "IMAGE_STEP_CLI": IMAGE_STEP_CLI,
        })
        res = subprocess.run(
            ["python3", "-c", "from scripts import cert_renew; cert_renew.renew_certificate('artemis')"],
            cwd=str(REPO), env=env, capture_output=True, text=True,
        )
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        after = _cert_serial(cert)
        self.assertNotEqual(before, after)
        self.assertEqual(after, _p12_serial(p12, self.secrets / "artemis_key_password"))
        self.assertEqual(p12.stat().st_mode & 0o777, 0o600)
        self.assertEqual(cert.read_text().count("BEGIN CERTIFICATE"), 2)
        self.assertIn("try-reload-or-restart artemis.service", log.read_text())

    def test_caddy_internal_tls_obtains_step_ca_certificate(self):
        if subprocess.run(["podman", "image", "exists", IMAGE_CADDY], capture_output=True).returncode != 0:
            self.skipTest("image Caddy absente")
        ct = self.tmp / "caddy"
        for sub in ("config", "data", "logs"):
            (ct / sub).mkdir(parents=True, exist_ok=True)
            os.chmod(ct / sub, 0o700)
        env = build_env(REPO / ".env.example")
        (ct / "config/Caddyfile").write_text(
            render_template((REPO / "config/internal-tls/Caddyfile.tpl").read_text(), env)
        )
        rendered_gw = render_template((REPO / "quadlet/02-ingress/internal-tls.container").read_text(), env)
        aliases = [line.split("=", 1)[1].strip() for line in rendered_gw.splitlines()
                   if line.startswith("NetworkAlias=")]
        name = f"arp-pki-caddy-{os.getpid()}"
        args = ["podman", "run", "-d", "--name", name, "--network", self.network]
        for alias in aliases:
            args += ["--network-alias", alias]
        args += [
            "-p", "127.0.0.1::443",
            "-v", f"{ct}/config:/etc/caddy:ro,Z",
            "-v", f"{ct}/data:/data:Z",
            "-v", f"{ct}/logs:/config/logs:Z",
            "-v", f"{self.tmp}/config/ca/step-ca-root.crt:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
            IMAGE_CADDY,
        ]
        subprocess.run(["podman", "rm", "-f", name], capture_output=True)
        try:
            res = subprocess.run(args, capture_output=True, text=True)
            self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
            log_file = ct / "logs/internal-tls.log"
            obtained = False
            for _ in range(60):
                if log_file.exists():
                    for line in log_file.read_text(errors="replace").splitlines():
                        if ('"identifier":"artemis.home.lab"' in line
                                and '"msg":"certificate obtained successfully"' in line):
                            obtained = True
                            break
                    if obtained:
                        break
                time.sleep(0.25)
            if not obtained and log_file.exists():
                self.fail(log_file.read_text(errors="replace")[-1200:])
            self.assertTrue(obtained)
            port = subprocess.run(["podman", "port", name, "443/tcp"], capture_output=True, text=True, check=True).stdout.strip()
            host_port = port.rsplit(":", 1)[1]
            verify = subprocess.run([
                "openssl", "s_client", "-connect", f"127.0.0.1:{host_port}",
                "-servername", "artemis.home.lab",
                "-CAfile", str(self.tmp / "config/ca/step-ca-root.crt"),
                "-verify_hostname", "artemis.home.lab",
            ], input="", capture_output=True, text=True, timeout=10)
            self.assertIn("Verify return code: 0 (ok)", verify.stdout + verify.stderr)
        finally:
            subprocess.run(["podman", "rm", "-f", name], capture_output=True)


if __name__ == "__main__":
    unittest.main()
