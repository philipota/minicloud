import base64
import hashlib
import hmac
import json
import os
import secrets
import shutil
import socket
import struct
import subprocess
import tempfile
import time
import unittest
import urllib.parse
from pathlib import Path

from scripts.lib.render import build_env, render_env_example, render_template
from scripts.secrets_init import OIDC_SECRET_HASHES, authelia_password_hash

REPO = Path(__file__).resolve().parent.parent
IMAGES = {
    "postgres": "docker.io/library/postgres:18",
    "lldap": "docker.io/lldap/lldap:stable",
    "authelia": "docker.io/authelia/authelia:4.39",
    "caddy": "docker.io/library/caddy:2.10",
}


def _ready() -> bool:
    if not all(shutil.which(x) for x in ("podman", "openssl", "curl")):
        return False
    return all(
        subprocess.run(["podman", "image", "exists", image], capture_output=True).returncode == 0
        for image in IMAGES.values()
    )


def _free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def _totp(secret_b32: str) -> str:
    key = base64.b32decode(secret_b32 + "=" * ((8 - len(secret_b32) % 8) % 8))
    counter = int(time.time()) // 30
    digest = hmac.new(key, struct.pack(">Q", counter), hashlib.sha1).digest()
    offset = digest[-1] & 0x0F
    value = (struct.unpack(">I", digest[offset:offset + 4])[0] & 0x7FFFFFFF) % 1000000
    return f"{value:06d}"


@unittest.skipUnless(_ready(), "Podman/images stack SSO indisponibles")
class TestRuntimeSSO(unittest.TestCase):
    def test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        with tempfile.TemporaryDirectory(dir=base) as d:
            base_dir = Path(d)
            for sub in (
                "config", "pgconfig", "certs", "ca", "pgdata", "lldapdata",
                "autheliadata", "secrets", "caddy", "caddy-internal",
            ):
                (base_dir / sub).mkdir()
                os.chmod(base_dir / sub, 0o700)
            network = f"arp-sso-net-{os.getpid()}"
            names = {
                "postgres": f"arp-sso-pg-{os.getpid()}",
                "lldap": f"arp-sso-lldap-{os.getpid()}",
                "authelia": f"arp-sso-auth-{os.getpid()}",
                "caddy": f"arp-sso-caddy-{os.getpid()}",
                "caddy_internal": f"arp-sso-ctls-{os.getpid()}",
            }

            def run(cmd, *, check=True):
                res = subprocess.run(cmd, capture_output=True, text=True)
                if check and res.returncode != 0:
                    raise AssertionError(f"{cmd}: {res.returncode}\n{res.stdout}\n{res.stderr}")
                return res

            subprocess.run(["podman", "network", "rm", "-f", network], capture_output=True)
            subprocess.run(["podman", "network", "create", network], check=True, capture_output=True)
            try:
                ca = base_dir / "ca/step-ca-root.crt"
                run([
                    "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                    "-keyout", str(base_dir / "ca/ca.key"), "-out", str(ca),
                    "-subj", "/CN=Test step-ca", "-days", "1",
                    "-addext", "basicConstraints=critical,CA:TRUE",
                    "-addext", "keyUsage=critical,keyCertSign,cRLSign",
                ])

                def make_cert(name: str, san: str) -> None:
                    ext = base_dir / f"{name}.ext"
                    ext.write_text(
                        "basicConstraints=CA:FALSE\n"
                        "subjectKeyIdentifier=hash\n"
                        "authorityKeyIdentifier=keyid,issuer\n"
                        "keyUsage=digitalSignature,keyEncipherment\n"
                        "extendedKeyUsage=serverAuth\n"
                        f"subjectAltName={san}\n"
                    )
                    run([
                        "openssl", "req", "-newkey", "rsa:2048", "-nodes",
                        "-keyout", str(base_dir / f"certs/{name}.key"),
                        "-out", str(base_dir / f"{name}.csr"), "-subj", f"/CN={name}",
                    ])
                    run([
                        "openssl", "x509", "-req", "-in", str(base_dir / f"{name}.csr"),
                        "-CA", str(ca), "-CAkey", str(base_dir / "ca/ca.key"),
                        "-CAcreateserial", "-out", str(base_dir / f"certs/{name}.crt"),
                        "-days", "1", "-extfile", str(ext),
                    ])

                make_cert("postgres", "DNS:postgres.home.lab")
                make_cert("lldap", "DNS:lldap.home.lab")
                make_cert(
                    "authelia",
                    "DNS:authelia.home.lab,DNS:auth.ar-philipot.fr,"
                    "DNS:portal.ar-philipot.fr,DNS:vault.ar-philipot.fr",
                )

                env = build_env(REPO / ".env.example")
                for src, dst in [
                    ("config/postgres/postgresql.conf.tpl", "postgresql.conf"),
                    ("config/postgres/pg_hba.conf.tpl", "pg_hba.conf"),
                    ("config/postgres/init-db.sh.tpl", "init-db.sh"),
                ]:
                    (base_dir / "pgconfig" / dst).write_text(
                        render_template((REPO / src).read_text(), env)
                    )
                (base_dir / "pgconfig/server.crt").write_text((base_dir / "certs/postgres.crt").read_text())
                (base_dir / "pgconfig/server.key").write_text((base_dir / "certs/postgres.key").read_text())
                os.chmod(base_dir / "pgconfig/server.key", 0o600)
                (base_dir / "postgres.env").write_text(
                    "POSTGRES_PASSWORD=testAdminPg123\n"
                    "POSTGRES_AUTHELIA_PASSWORD=testAutheliaPg123\n"
                    "POSTGRES_FORGEJO_PASSWORD=testForgejoPg123\n"
                    "POSTGRES_VAULTWARDEN_PASSWORD=testVaultwardenPg123\n"
                    "POSTGRES_SYNCIN_PASSWORD=testSyncinPg123\n"
                    "POSTGRES_GOTIFY_PASSWORD=testGotifyPg123\n"
                    "POSTGRES_VWSECRETS_PASSWORD=testVwsecretsPg123\n"
                )
                os.chmod(base_dir / "postgres.env", 0o600)
                run([
                    "podman", "run", "-d", "--name", names["postgres"],
                    "--network", network, "--network-alias", "postgres.home.lab",
                    "--userns=keep-id:uid=999,gid=999",
                    "-e", "PGDATA=/var/lib/postgresql/data/pgdata",
                    "-e", "POSTGRES_HOST_AUTH_METHOD=scram-sha-256",
                    "-e", "POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256",
                    "--env-file", str(base_dir / "postgres.env"),
                    "-v", f"{base_dir}/pgdata:/var/lib/postgresql/data:Z",
                    "-v", f"{base_dir}/pgconfig:/etc/postgresql/custom:ro,z",
                    "-v", f"{base_dir}/pgconfig:/docker-entrypoint-initdb.d:ro,z",
                    "-v", f"{base_dir}/pgconfig:/var/lib/postgresql/certs:ro,z",
                    "-v", f"{ca}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                    IMAGES["postgres"], "postgres", "-c",
                    "config_file=/etc/postgresql/custom/postgresql.conf",
                ])
                for _ in range(60):
                    logs = run(["podman", "logs", names["postgres"]], check=False)
                    if "ready to accept connections" in logs.stdout + logs.stderr:
                        break
                    time.sleep(0.25)
                else:
                    self.fail("PostgreSQL non prêt")

                (base_dir / "lldap.env").write_text(render_env_example(
                    (REPO / "config/lldap/lldap.env.example").read_text(), env,
                    {"lldap_admin_password": "testLldapAdmin123",
                     "lldap_jwt_secret": "testLldapJwtSecret1234567890"},
                ))
                os.chmod(base_dir / "lldap.env", 0o600)
                run([
                    "podman", "run", "-d", "--name", names["lldap"],
                    "--network", network, "--network-alias", "lldap.home.lab",
                    "-e", "UID=0", "-e", "GID=0", "-e", "TZ=Europe/Paris",
                    "-e", "SSL_CERT_FILE=/etc/arp-homelab/ca/step-ca-root.crt",
                    "-e", "LLDAP_LDAP_PORT=3890", "-e", "LLDAP_LDAPS_OPTIONS__PORT=636",
                    "-e", "LLDAP_HTTP_PORT=17170", "-e", "LLDAP_LDAP_BASE_DN=dc=home,dc=lab",
                    "--env-file", str(base_dir / "lldap.env"),
                    "-v", f"{base_dir}/lldapdata:/data:Z",
                    "-v", f"{base_dir}/certs/lldap.crt:/certs/server.crt:ro,z",
                    "-v", f"{base_dir}/certs/lldap.key:/certs/server.key:ro,z",
                    "-v", f"{ca}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                    IMAGES["lldap"],
                ])
                for _ in range(60):
                    logs = run(["podman", "logs", names["lldap"]], check=False)
                    if "Starting the LDAPS server" in logs.stdout + logs.stderr:
                        break
                    time.sleep(0.25)
                else:
                    self.fail("LLDAP non prêt")

                sec = base_dir / "secrets"
                values = {
                    "authelia_jwt_secret": secrets.token_urlsafe(64),
                    "authelia_storage_encryption_key": secrets.token_urlsafe(64),
                    "authelia_oidc_hmac_secret": secrets.token_urlsafe(64),
                    "authelia_session_secret": secrets.token_urlsafe(64),
                    "postgres_authelia_password": "testAutheliaPg123",
                    "authelia_ldap_password": "testLldapAdmin123",
                    "oidc_client_secret_forgejo": secrets.token_urlsafe(32),
                    "oidc_client_secret_vaultwarden": secrets.token_urlsafe(32),
                    "oidc_client_secret_gotify": secrets.token_urlsafe(32),
                    "oidc_client_secret_syncin": secrets.token_urlsafe(32),
                    "oidc_client_secret_artemis": secrets.token_urlsafe(32),
                    "oidc_client_secret_silo": secrets.token_urlsafe(32),
                    "oidc_client_secret_portal": secrets.token_urlsafe(32),
                    "technitium_oidc_client_secret": secrets.token_urlsafe(32),
                    "wg_easy_oidc_client_secret": secrets.token_urlsafe(32),
                }
                for name, value in values.items():
                    (sec / name).write_text(value)
                    os.chmod(sec / name, 0o644)
                for hash_name, plain_name in OIDC_SECRET_HASHES.items():
                    (sec / hash_name).write_text(
                        authelia_password_hash((sec / plain_name).read_text().strip())
                    )
                    os.chmod(sec / hash_name, 0o644)
                jwks_key = run([
                    "openssl", "genpkey", "-algorithm", "RSA",
                    "-pkeyopt", "rsa_keygen_bits:2048",
                ]).stdout
                (sec / "authelia_oidc_jwks_key").write_text(jwks_key)
                os.chmod(sec / "authelia_oidc_jwks_key", 0o644)
                acfg = render_template(
                    (REPO / "config/authelia/configuration.yml.tpl").read_text(), env
                )
                # Le compte de test LLDAP est lldap_admin (pas encore le groupe
                # admins métier) : on teste ici la session MFA + consentement
                # implicite + partage de cookie, pas la politique d'appartenance.
                acfg = acfg.replace("authorization_policy: 'admins'", "authorization_policy: two_factor")
                (base_dir / "config/configuration.yml").write_text(acfg)
                os.chmod(base_dir / "config/configuration.yml", 0o640)
                run([
                    "podman", "run", "-d", "--name", names["authelia"],
                    "--network", network, "--network-alias", "authelia",
                    "-v", f"{base_dir}/config:/config:ro,Z",
                    "-v", f"{sec}:/run/secrets:ro,z",
                    "-v", f"{base_dir}/autheliadata:/var/lib/authelia:Z",
                    "-v", f"{ca}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                    "-e", "SSL_CERT_FILE=/etc/arp-homelab/ca/step-ca-root.crt",
                    "-e", "X_AUTHELIA_CONFIG_FILTERS=template",
                    "-e", "X_AUTHELIA_CONFIG=/config/configuration.yml",
                    "--entrypoint", "/app/authelia", IMAGES["authelia"],
                ])
                for _ in range(80):
                    logs = run(["podman", "logs", names["authelia"]], check=False)
                    text = logs.stdout + logs.stderr
                    if "Listening for non-TLS" in text:
                        break
                    if "fatal" in text.lower():
                        self.fail(text[-1500:])
                    time.sleep(0.25)
                else:
                    self.fail("Authelia non prête")

                totp_b32 = base64.b32encode(b"0123456789abcdef0123456789abcdef").decode().rstrip("=")
                cli = run([
                    "podman", "run", "--rm", "--network", network,
                    "-v", f"{base_dir}/config:/config:ro,z",
                    "-v", f"{sec}:/run/secrets:ro,z",
                    "-v", f"{ca}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                    "-e", "SSL_CERT_FILE=/etc/arp-homelab/ca/step-ca-root.crt",
                    "-e", "X_AUTHELIA_CONFIG_FILTERS=template",
                    "-e", "X_AUTHELIA_CONFIG=/config/configuration.yml",
                    "--entrypoint", "/app/authelia", IMAGES["authelia"],
                    "storage", "user", "totp", "generate", "admin",
                    "--secret", totp_b32, "--force",
                ], check=False)
                self.assertEqual(cli.returncode, 0, cli.stdout + cli.stderr)

                # Reproduit la topologie de production : le Caddy principal
                # résout auth.ar-philipot.fr vers le terminateur interne
                # (certificat step-ca) pour son forward_auth HTTPS.
                (base_dir / "caddy-internal/Caddyfile").write_text(
                    "{\n    auto_https off\n}\n"
                    "https://auth.ar-philipot.fr {\n"
                    "    tls /certs/authelia.crt /certs/authelia.key\n"
                    "    reverse_proxy http://authelia:9091\n"
                    "}\n"
                )
                run([
                    "podman", "run", "-d", "--name", names["caddy_internal"],
                    "--network", network,
                    "--network-alias", "auth.ar-philipot.fr",
                    "-v", f"{base_dir}/caddy-internal:/etc/caddy:ro,Z",
                    "-v", f"{base_dir}/certs/authelia.crt:/certs/authelia.crt:ro,z",
                    "-v", f"{base_dir}/certs/authelia.key:/certs/authelia.key:ro,z",
                    IMAGES["caddy"],
                ])
                (base_dir / "caddy/Caddyfile").write_text(
                    "{\n    auto_https off\n}\n"
                    "https://auth.ar-philipot.fr {\n"
                    "    tls /certs/authelia.crt /certs/authelia.key\n"
                    "    reverse_proxy http://authelia:9091\n"
                    "}\n"
                    "https://vault.ar-philipot.fr {\n"
                    "    tls /certs/authelia.crt /certs/authelia.key\n"
                    "    forward_auth https://auth.ar-philipot.fr {\n"
                    "        uri /api/authz/forward-auth\n"
                    "        copy_headers Remote-User Remote-Groups Remote-Email Remote-Name\n"
                    "        header_up Host auth.ar-philipot.fr\n"
                    "        transport http {\n"
                    "            tls_server_name auth.ar-philipot.fr\n"
                    "            tls_trust_pool file /etc/arp-homelab/ca/step-ca-root.crt\n"
                    "        }\n"
                    "    }\n"
                    '    respond "sso-ok {http.request.header.Remote-User} {http.request.header.Remote-Groups}" 200\n'
                    "}\n"
                )
                caddy_port = _free_port()
                run([
                    "podman", "run", "-d", "--name", names["caddy"],
                    "--network", network,
                    "--network-alias", "vault.ar-philipot.fr",
                    "--network-alias", "portal.ar-philipot.fr",
                    "-p", f"127.0.0.1:{caddy_port}:443",
                    "-v", f"{base_dir}/caddy:/etc/caddy:ro,Z",
                    "-v", f"{base_dir}/certs/authelia.crt:/certs/authelia.crt:ro,z",
                    "-v", f"{base_dir}/certs/authelia.key:/certs/authelia.key:ro,z",
                    "-v", f"{ca}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                    IMAGES["caddy"],
                ])
                time.sleep(2.0)

                cookie_jar = base_dir / "cookies.txt"

                def curl(host: str, method: str, path: str, *, json_body=None, form=None,
                         jar: Path = cookie_jar, headers=()):
                    body_file = base_dir / "body.out"
                    header_file = base_dir / "headers.out"
                    cmd = [
                        "curl", "-sS", "--cacert", str(ca),
                        "--resolve", f"{host}:{caddy_port}:127.0.0.1",
                        "-H", f"Host: {host}",
                        "-H", f"Origin: https://{host}",
                        "-H", "X-Forwarded-Proto: https",
                        "-H", f"X-Forwarded-Host: {host}",
                        "-c", str(jar), "-b", str(jar),
                        "-o", str(body_file), "-D", str(header_file),
                        "-w", "%{http_code} %{redirect_url}", "-X", method,
                    ]
                    for header in headers:
                        cmd += ["-H", header]
                    if json_body is not None:
                        cmd += ["-H", "Content-Type: application/json", "--data", json.dumps(json_body)]
                    if form is not None:
                        cmd += ["-H", "Content-Type: application/x-www-form-urlencoded", "--data", form]
                    cmd.append(f"https://{host}:{caddy_port}{path}")
                    res = run(cmd, check=False)
                    status, _, redirect = res.stdout.partition(" ")
                    return int(status or 0), body_file.read_text(), header_file.read_text(), redirect

                # Passkey/login sans mot de passe : le challenge WebAuthn est
                # exposé sur le domaine public auth.ar-philipot.fr.
                anon_jar = base_dir / "passkey-anon.txt"
                status, body, _, _ = curl(
                    "auth.ar-philipot.fr", "GET", "/api/firstfactor/passkey", jar=anon_jar
                )
                self.assertEqual(status, 200, body)
                challenge = json.loads(body)
                public_key = challenge.get("data", {}).get("publicKey", challenge.get("publicKey", {}))
                self.assertEqual(public_key.get("rpId"), "auth.ar-philipot.fr", body)
                self.assertTrue(public_key.get("challenge"), body)
                self.assertEqual(public_key.get("userVerification"), "required", body)

                # Authentification unique au portail via Authelia public (mot de passe + TOTP).
                status, body, _, _ = curl(
                    "auth.ar-philipot.fr", "POST", "/api/firstfactor",
                    json_body={
                        "username": "admin", "password": "testLldapAdmin123",
                        "keepMeLoggedIn": False, "targetURL": "https://auth.ar-philipot.fr",
                    },
                )
                self.assertEqual(status, 200, body)
                jam = cookie_jar.read_text()
                self.assertIn("authelia_session", jam)
                self.assertIn("ar-philipot.fr", jam)
                status, body, _, _ = curl(
                    "auth.ar-philipot.fr", "POST", "/api/secondfactor/totp",
                    json_body={"token": _totp(totp_b32), "targetURL": "https://auth.ar-philipot.fr"},
                )
                self.assertEqual(status, 200, body)

                def authorize(client_id: str, redirect_uri: str, scope: str) -> str:
                    verifier = base64.urlsafe_b64encode(os.urandom(40)).rstrip(b"=").decode()
                    challenge = base64.urlsafe_b64encode(
                        hashlib.sha256(verifier.encode()).digest()
                    ).rstrip(b"=").decode()
                    qs = urllib.parse.urlencode({
                        "client_id": client_id, "redirect_uri": redirect_uri,
                        "response_type": "code", "scope": scope,
                        "state": "st" + secrets.token_hex(8),
                        "nonce": "nn" + secrets.token_hex(8),
                        "code_challenge": challenge, "code_challenge_method": "S256",
                    })
                    st, b, h, redirect = curl(
                        "auth.ar-philipot.fr", "GET", f"/api/oidc/authorization?{qs}"
                    )
                    self.assertEqual(st, 303, b + h)
                    location = redirect
                    if not location:
                        for line in h.splitlines():
                            if line.lower().startswith("location:"):
                                location = line.split(":", 1)[1].strip()
                                break
                    self.assertIn(redirect_uri, location, h)
                    parsed = urllib.parse.urlparse(location)
                    code = urllib.parse.parse_qs(parsed.query).get("code", [""])[0]
                    self.assertTrue(code, location)
                    return location

                # Deux clients OIDC distincts obtiennent un code sans nouvelle
                # authentification ni écran de consentement (consent implicite).
                portal_loc = authorize(
                    "portal", "https://portal.ar-philipot.fr/auth/callback",
                    "openid profile email groups",
                )
                self.assertNotIn("consent", portal_loc)
                authorize(
                    "vaultwarden", "https://vault.ar-philipot.fr/identity/connect/oidc-signin",
                    "openid profile email",
                )
                authorize(
                    "silo", "https://silo.ar-philipot.fr/oauth_callback",
                    "openid profile email groups",
                )

                # Gestion des passkeys/TOTP : l'API WebAuthn de gestion des
                # credentials est disponible avec la session authentifiée.
                status, body, _, _ = curl(
                    "auth.ar-philipot.fr", "GET", "/api/secondfactor/webauthn/credentials"
                )
                self.assertEqual(status, 200, body)
                creds = json.loads(body) if body.strip() else {}
                self.assertEqual(creds.get("status"), "OK", body)
                self.assertIsInstance(creds.get("data"), (list, type(None)), body)
                status, body, headers, _ = curl(
                    "auth.ar-philipot.fr", "GET", "/settings/two-factor-authentication"
                )
                self.assertEqual(status, 200, body + headers)

                # Le cookie de session public .ar-philipot.fr est accepté par une
                # autre sous-domaine via forward_auth et transmet l'identité.
                status, body, headers, _ = curl("vault.ar-philipot.fr", "GET", "/")
                self.assertEqual(status, 200, body + headers)
                self.assertIn("sso-ok admin", body)

                # Sans cookie, la même route est redirigée vers le portail public.
                fresh_jar = base_dir / "anon-cookies.txt"
                status, body, headers, _ = curl("vault.ar-philipot.fr", "GET", "/", jar=fresh_jar)
                self.assertIn(status, (302, 303, 401), body + headers)
                self.assertIn("auth.ar-philipot.fr", headers)
            finally:
                for name in names.values():
                    subprocess.run(["podman", "rm", "-f", name], capture_output=True)
                subprocess.run(["podman", "network", "rm", "-f", network], capture_output=True)


if __name__ == "__main__":
    unittest.main()
