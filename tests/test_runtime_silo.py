import base64
import json
import os
import shutil
import socket
import subprocess
import tempfile
import threading
import time
import unittest
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
IMAGE = "docker.io/pgsty/silo:RELEASE.2026-12-16T00-00-00Z"


def _ready() -> bool:
    if not all(shutil.which(x) for x in ("podman", "openssl")):
        return False
    return subprocess.run(["podman", "image", "exists", IMAGE], capture_output=True).returncode == 0


def _free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class _MockOidc:
    def __init__(self, key_pem: Path):
        out = subprocess.run(
            ["openssl", "rsa", "-in", str(key_pem), "-noout", "-modulus"],
            capture_output=True, text=True, check=True,
        ).stdout.strip()
        modulus_int = int(out.split("=", 1)[1], 16)
        modulus = modulus_int.to_bytes((modulus_int.bit_length() + 7) // 8, "big")
        enc = lambda b: base64.urlsafe_b64encode(b).rstrip(b"=").decode()
        self.jwks = {
            "keys": [{
                "kty": "RSA", "kid": "test", "use": "sig", "alg": "RS256",
                "n": enc(modulus), "e": "AQAB",
            }]
        }
        outer = self

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                base = f"http://{self.headers.get('Host')}"
                if self.path == "/.well-known/openid-configuration":
                    body = json.dumps({
                        "issuer": base,
                        "authorization_endpoint": base + "/authorize",
                        "token_endpoint": base + "/token",
                        "jwks_uri": base + "/jwks",
                        "response_types_supported": ["code"],
                        "subject_types_supported": ["public"],
                        "id_token_signing_alg_values_supported": ["RS256"],
                        "scopes_supported": ["openid", "profile", "email", "groups"],
                    }).encode()
                elif self.path == "/jwks":
                    body = json.dumps(outer.jwks).encode()
                else:
                    body = b"{}"
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, format, *args):
                pass

        self.server = ThreadingHTTPServer(("0.0.0.0", 0), Handler)
        self.port = self.server.server_address[1]
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def close(self):
        self.server.shutdown()
        self.server.server_close()


@unittest.skipUnless(_ready(), "Podman/image Silo/openssl indisponibles")
class TestRuntimeSilo(unittest.TestCase):
    def test_silo_rootless_health_s3_console_oidc_and_admins_policy(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        with tempfile.TemporaryDirectory(dir=base) as d:
            tmp = Path(d)
            os.chmod(tmp, 0o700)
            data = tmp / "data"
            secrets_dir = tmp / "secrets"
            config_dir = tmp / "config"
            certs_dir = tmp / "certs"
            data.mkdir()
            secrets_dir.mkdir()
            (config_dir / "silo").mkdir(parents=True)
            (certs_dir / "CAs").mkdir(parents=True)
            os.chmod(data, 0o700)
            os.chmod(certs_dir, 0o700)
            prefix = f"silo-{os.getpid()}"
            container = f"arp-{prefix}"
            root_pass = "testSiloRootPassword1234567890"
            secret_path = secrets_dir / "silo_root_password"
            secret_path.write_text(root_pass + "\n")
            os.chmod(secret_path, 0o600)
            shutil.copy2(REPO / "config/silo/admins-policy.json", config_dir / "silo/admins-policy.json")
            env_file = tmp / "env"
            env_file.write_text(
                f"HOMELAB_CONFIG_DIR={config_dir}\n"
                f"HOMELAB_SECRETS_DIR={secrets_dir}\n"
                f"SILO_CONTAINER={container}\n"
            )
            # Certificat TLS de test (SAN silo/s3 + loopback pour le test), trust root monté.
            cert = certs_dir / "public.crt"
            cert_key = certs_dir / "private.key"
            subprocess.run(
                ["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                 "-keyout", str(cert_key), "-out", str(cert),
                 "-subj", "/CN=silo.home.lab", "-days", "1",
                 "-addext", "basicConstraints=critical,CA:TRUE",
                 "-addext", "keyUsage=critical,keyCertSign,digitalSignature,keyEncipherment",
                 "-addext", "subjectAltName=DNS:silo.home.lab,DNS:s3.home.lab,IP:127.0.0.1"],
                capture_output=True, check=True,
            )
            os.chmod(cert_key, 0o600)
            key = tmp / "oidc-key.pem"
            subprocess.run(
                ["openssl", "genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:2048",
                 "-out", str(key)],
                capture_output=True, check=True,
            )
            oidc = _MockOidc(key)
            api_port = _free_port()
            console_port = _free_port()

            def run(cmd, *, check=True, env=None):
                res = subprocess.run(cmd, capture_output=True, text=True, env=env)
                if check and res.returncode != 0:
                    raise AssertionError(f"{cmd}: {res.returncode}\n{res.stdout}\n{res.stderr}")
                return res

            subprocess.run(["podman", "rm", "-f", container], capture_output=True)
            try:
                run([
                    "podman", "run", "-d", "--name", container,
                    "-p", f"127.0.0.1:{api_port}:9000",
                    "-p", f"127.0.0.1:{console_port}:9001",
                    "-e", "MINIO_ROOT_USER=silo-admin",
                    "-e", "MINIO_ROOT_PASSWORD_FILE=/run/secrets/silo_root_password",
                    "-e", "MINIO_ADDRESS=:9000",
                    "-e", "MINIO_CONSOLE_ADDRESS=:9001",
                    "-e", "SILO_INTERNAL_HOST=silo.home.lab",
                    "-e", "SSL_CERT_FILE=/etc/arp-homelab/ca/step-ca-root.crt",
                    "-e", "MINIO_BROWSER_REDIRECT_URL=https://silo.ar-philipot.fr",
                    "-e", f"MINIO_IDENTITY_OPENID_CONFIG_URL=http://host.containers.internal:{oidc.port}/.well-known/openid-configuration",
                    "-e", "MINIO_IDENTITY_OPENID_CLIENT_ID=silo",
                    "-e", "MINIO_IDENTITY_OPENID_CLIENT_SECRET=test-oidc-client-secret",
                    "-e", "MINIO_IDENTITY_OPENID_CLAIM_NAME=groups",
                    "-e", "MINIO_IDENTITY_OPENID_DISPLAY_NAME=Authelia",
                    "-e", "MINIO_IDENTITY_OPENID_SCOPES=openid,profile,email,groups",
                    "-v", f"{data}:/data:Z",
                    "-v", f"{secret_path}:/run/secrets/silo_root_password:ro,z",
                    "-v", f"{certs_dir}:/certs:ro,z",
                    "-v", f"{cert}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                    IMAGE, "server", "/data", "--certs-dir", "/certs",
                    "--address", ":9000", "--console-address", ":9001",
                ])
                for _ in range(80):
                    if subprocess.run(
                        ["podman", "exec", container, "/usr/bin/silo", "--certs-dir", "/certs",
                         "healthcheck", "ready"],
                        capture_output=True,
                    ).returncode == 0:
                        break
                    time.sleep(0.25)
                else:
                    logs = run(["podman", "logs", container], check=False)
                    self.fail("Silo non prêt\n" + logs.stdout + logs.stderr)

                # Console OIDC natif : le login redirige vers Authelia avec le callback public.
                ctx = __import__("ssl").create_default_context(cafile=str(cert))
                details = None
                last_exc = None
                for _ in range(60):
                    try:
                        with urllib.request.urlopen(
                            f"https://127.0.0.1:{console_port}/api/v1/login", timeout=5, context=ctx
                        ) as resp:
                            details = json.loads(resp.read().decode())
                        break
                    except Exception as exc:  # noqa: BLE001
                        last_exc = exc
                        time.sleep(0.25)
                if details is None:
                    logs = run(["podman", "logs", container], check=False)
                    self.fail(f"console Silo indisponible: {last_exc}\n{logs.stdout}\n{logs.stderr}")
                self.assertEqual(details["loginStrategy"], "redirect")
                self.assertEqual(details["redirectRules"][0]["displayName"], "Authelia")
                auth_url = urllib.parse.urlparse(details["redirectRules"][0]["redirect"])
                query = urllib.parse.parse_qs(auth_url.query)
                self.assertEqual(query["client_id"], ["silo"])
                self.assertEqual(query["redirect_uri"], ["https://silo.ar-philipot.fr/oauth_callback"])
                self.assertEqual(query["response_type"], ["code"])
                self.assertIn("groups", " ".join(query["scope"]).split())
                self.assertTrue(auth_url.path.endswith("/authorize"))

                # API S3 : création de bucket + écriture/lecture via mcli embarqué.
                res = run([
                    "podman", "exec", container, "sh", "-ec",
                    'MC_HOST_silo="https://${MINIO_ROOT_USER}:$(cat /run/secrets/silo_root_password)@silo.home.lab:9000"; '
                    'export MC_HOST_silo; '
                    'mcli --resolve silo.home.lab:9000=127.0.0.1 mb silo/test-bucket >/dev/null; '
                    'printf silo-ok | mcli --resolve silo.home.lab:9000=127.0.0.1 pipe silo/test-bucket/hello.txt >/dev/null; '
                    'mcli --resolve silo.home.lab:9000=127.0.0.1 cat silo/test-bucket/hello.txt',
                ])
                self.assertEqual(res.stdout.strip(), "silo-ok")

                # Politique admins alignée sur le groupe LLDAP admins + idempotence.
                res = run(["bash", str(REPO / "scripts/silo_init.sh"), str(env_file)])
                self.assertIn("politique admins créée", res.stdout)
                res = run(["bash", str(REPO / "scripts/silo_init.sh"), str(env_file)])
                self.assertIn("politique admins déjà présente", res.stdout)
                res = run([
                    "podman", "exec", container, "sh", "-ec",
                    'MC_HOST_silo="https://${MINIO_ROOT_USER}:$(cat /run/secrets/silo_root_password)@silo.home.lab:9000"; '
                    'export MC_HOST_silo; mcli --resolve silo.home.lab:9000=127.0.0.1 admin policy info silo admins',
                ])
                self.assertIn('"PolicyName":"admins"', res.stdout)

                # Les fichiers créés dans /data restent possédés par l'utilisateur hôte app.
                st = (data / ".minio.sys" / "format.json").stat()
                self.assertEqual((st.st_uid, st.st_gid), (os.getuid(), os.getgid()))
            finally:
                subprocess.run(["podman", "rm", "-f", container], capture_output=True)
                oidc.close()


if __name__ == "__main__":
    unittest.main()
