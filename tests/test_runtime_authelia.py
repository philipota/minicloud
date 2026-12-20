import os
import secrets
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

from scripts.lib.render import SECRET_NAMES, build_env, render_template
from scripts.secrets_init import OIDC_SECRET_HASHES, authelia_password_hash

REPO = Path(__file__).resolve().parent.parent
IMAGE = "docker.io/authelia/authelia:4.39"


def _ready() -> bool:
    if not shutil.which("podman") or not shutil.which("openssl"):
        return False
    return subprocess.run(["podman", "image", "exists", IMAGE], capture_output=True).returncode == 0


@unittest.skipUnless(_ready(), "Podman/image Authelia/openssl indisponibles")
class TestRuntimeAutheliaConfig(unittest.TestCase):
    def test_rendered_authelia_config_with_secret_template_files_is_valid(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        with tempfile.TemporaryDirectory(dir=base) as d:
            tmp = Path(d)
            os.chmod(tmp, 0o755)
            config = tmp / "config"
            secdir = tmp / "secrets"
            config.mkdir()
            secdir.mkdir()
            env = build_env(REPO / ".env.example")
            rendered = render_template((REPO / "config/authelia/configuration.yml.tpl").read_text(), env)
            (config / "configuration.yml").write_text(rendered)
            names = [
                "authelia_jwt_secret", "authelia_storage_encryption_key",
                "authelia_oidc_hmac_secret", "authelia_session_secret",
                "postgres_authelia_password", "authelia_ldap_password",
                "oidc_client_secret_forgejo", "oidc_client_secret_vaultwarden",
                "oidc_client_secret_gotify", "oidc_client_secret_syncin",
                "oidc_client_secret_artemis", "oidc_client_secret_silo", "oidc_client_secret_portal",
                "technitium_oidc_client_secret", "wg_easy_oidc_client_secret",
            ]
            for name in names:
                (secdir / name).write_text(secrets.token_urlsafe(64))
                os.chmod(secdir / name, 0o644)
            for hash_name, plain_name in OIDC_SECRET_HASHES.items():
                digest = authelia_password_hash((secdir / plain_name).read_text())
                (secdir / hash_name).write_text(digest)
                os.chmod(secdir / hash_name, 0o644)
            key = subprocess.run(
                ["openssl", "genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:2048"],
                capture_output=True, check=True,
            ).stdout
            (secdir / "authelia_oidc_jwks_key").write_bytes(key)
            os.chmod(secdir / "authelia_oidc_jwks_key", 0o644)
            res = subprocess.run([
                "podman", "run", "--rm", "--network=none", "--entrypoint", "authelia",
                "-v", f"{config}:/config:ro,z", "-v", f"{secdir}:/run/secrets:ro,z",
                "-e", "X_AUTHELIA_CONFIG_FILTERS=template",
                "-e", "X_AUTHELIA_CONFIG=/config/configuration.yml",
                IMAGE, "validate-config",
            ], capture_output=True, text=True)
            output = res.stdout + res.stderr
            self.assertEqual(res.returncode, 0, output)
            self.assertNotIn("with errors", output)
            self.assertNotIn("not expected", output)
            self.assertNotIn("plaintext", output)
            self.assertIn("Configuration parsed and loaded", output)


if __name__ == "__main__":
    unittest.main()
