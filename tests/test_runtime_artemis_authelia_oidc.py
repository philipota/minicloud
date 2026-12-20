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
from tests.test_runtime_artemis import _Mqtt5, _free_port

REPO = Path(__file__).resolve().parent.parent
IMAGES = {
    "postgres": "docker.io/library/postgres:18",
    "lldap": "docker.io/lldap/lldap:stable",
    "authelia": "docker.io/authelia/authelia:4.39",
    "caddy": "docker.io/library/caddy:2.10",
    "artemis": "docker.io/apache/artemis:2.57.0",
}


def _ready() -> bool:
    if not all(shutil.which(x) for x in ("podman", "openssl", "curl")):
        return False
    return all(
        subprocess.run(["podman", "image", "exists", image], capture_output=True).returncode == 0
        for image in IMAGES.values()
    )


def _totp(secret_b32: str) -> str:
    key = base64.b32decode(secret_b32 + "=" * ((8 - len(secret_b32) % 8) % 8))
    counter = int(time.time()) // 30
    digest = hmac.new(key, struct.pack(">Q", counter), hashlib.sha1).digest()
    offset = digest[-1] & 0x0F
    value = (struct.unpack(">I", digest[offset:offset + 4])[0] & 0x7FFFFFFF) % 1000000
    return f"{value:06d}"


@unittest.skipUnless(_ready(), "Podman/images stack Authelia/Artemis/curl indisponibles")
class TestRuntimeArtemisAutheliaOidc(unittest.TestCase):
    def test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        with tempfile.TemporaryDirectory(dir=base) as d:
            base_dir = Path(d)
            for sub in (
                "config", "pgconfig", "certs", "ca", "pgdata", "lldapdata",
                "autheliadata", "artemispatch", "artemiscerts", "artemisdata",
                "secrets", "caddy", "artemisconfig",
            ):
                (base_dir / sub).mkdir()
                os.chmod(base_dir / sub, 0o700)
            network = f"arp-aa-net-{os.getpid()}"
            names = {
                "postgres": f"arp-aa-pg-{os.getpid()}",
                "lldap": f"arp-aa-lldap-{os.getpid()}",
                "authelia": f"arp-aa-auth-{os.getpid()}",
                "caddy": f"arp-aa-caddy-{os.getpid()}",
                "artemis": f"arp-aa-art-{os.getpid()}",
            }

            def run(cmd, *, check=True, env=None):
                res = subprocess.run(cmd, capture_output=True, text=True, env=env)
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
                make_cert("authelia", "DNS:authelia.home.lab")
                make_cert("artemis", "DNS:localhost,IP:127.0.0.1")
                (base_dir / "kp").write_text("testkeystorepass")
                os.chmod(base_dir / "kp", 0o600)
                run([
                    "openssl", "pkcs12", "-export", "-name", "artemis",
                    "-in", str(base_dir / "certs/artemis.crt"),
                    "-inkey", str(base_dir / "certs/artemis.key"),
                    "-certfile", str(ca),
                    "-out", str(base_dir / "artemiscerts/server.p12"),
                    "-passout", f"file:{base_dir}/kp",
                ])

                env = build_env(REPO / ".env.example")

                # PostgreSQL TLS
                for src, dst in [
                    ("config/postgres/postgresql.conf.tpl", "postgresql.conf"),
                    ("config/postgres/pg_hba.conf.tpl", "pg_hba.conf"),
                    ("config/postgres/init-db.sh.tpl", "init-db.sh"),
                ]:
                    (base_dir / "pgconfig" / dst).write_text(
                        render_template((REPO / src).read_text(), env)
                    )
                (base_dir / "pgconfig/server.crt").write_text(
                    (base_dir / "certs/postgres.crt").read_text()
                )
                (base_dir / "pgconfig/server.key").write_text(
                    (base_dir / "certs/postgres.key").read_text()
                )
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

                # LLDAP LDAPS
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

                # Authelia secrets and config (claims_policy production conservée;
                # seules policy two_factor/consent implicite/sans refresh_token et
                # mapping lldap_admin=admin sont adaptés pour le test automatisé)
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
                acfg = acfg.replace("authorization_policy: 'admins'", "authorization_policy: two_factor")
                acfg = acfg.replace(
                    "        public: false\n",
                    "        public: false\n        consent_mode: implicit\n",
                )
                acfg = acfg.replace(
                    "        grant_types: [authorization_code, refresh_token]\n",
                    "        grant_types: [authorization_code]\n",
                )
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

                # TOTP réel pour admin via la CLI Authelia (machine à états DB)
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

                # Caddy HTTPS front Authelia
                (base_dir / "caddy/Caddyfile").write_text(
                    "{\n    auto_https off\n}\n"
                    "https://authelia.home.lab {\n"
                    "    tls /certs/authelia.crt /certs/authelia.key\n"
                    "    reverse_proxy http://authelia:9091\n"
                    "}\n"
                )
                caddy_port = _free_port()
                run([
                    "podman", "run", "-d", "--name", names["caddy"],
                    "--network", network, "--network-alias", "authelia.home.lab",
                    "-p", f"127.0.0.1:{caddy_port}:443",
                    "-v", f"{base_dir}/caddy:/etc/caddy:ro,Z",
                    "-v", f"{base_dir}/certs/authelia.crt:/certs/authelia.crt:ro,z",
                    "-v", f"{base_dir}/certs/authelia.key:/certs/authelia.key:ro,z",
                    IMAGES["caddy"],
                ])
                time.sleep(1.5)

                # Artemis avec config OIDC JAAS de production (+ mapping test lldap_admin)
                for src, dst in [
                    ("config/artemis/entrypoint.sh.tpl", "entrypoint.sh"),
                    ("config/artemis/broker.xml.tpl", "broker.xml"),
                    ("config/artemis/login.config.tpl", "login.config"),
                    ("config/artemis/jolokia-access.xml.tpl", "jolokia-access.xml"),
                    ("config/artemis/management.xml.tpl", "management.xml"),
                ]:
                    (base_dir / "artemispatch" / dst).write_text(
                        render_template((REPO / src).read_text(), env)
                    )
                lc = base_dir / "artemispatch/login.config"
                lc.write_text(lc.read_text().replace(
                    'roleMapping="admins=admin,mqtt=mqtt"',
                    'roleMapping="admins=admin,mqtt=mqtt,lldap_admin=admin"',
                ))
                os.chmod(base_dir / "artemispatch/entrypoint.sh", 0o750)
                artemis_port = _free_port()
                run([
                    "podman", "run", "-d", "--name", names["artemis"],
                    "--network", network, "--network-alias", "artemis.home.lab",
                    "--userns=keep-id:uid=1001,gid=1001",
                    "-p", f"127.0.0.1:{artemis_port}:8883",
                    "-v", f"{base_dir}/artemispatch:/config:ro,Z",
                    "-v", f"{base_dir}/artemiscerts:/certs:Z",
                    "-v", f"{base_dir}/artemisdata:/var/lib/artemis-instance:Z",
                    "-v", f"{ca}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                    "-e", "ARTEMIS_INSTANCE_DIR=/var/lib/artemis-instance",
                    "-e", "ARTEMIS_ADMIN_USER=admin",
                    "-e", "ARTEMIS_ADMIN_PASSWORD=testAdminPass123",
                    "-e", "ARTEMIS_KEYSTORE_PASSWORD=testkeystorepass",
                    "-e", "ARTEMIS_MQTT_USER=mqtt",
                    "-e", "ARTEMIS_MQTT_PASSWORD=testMqttPass123",
                    "-e", "ARTEMIS_HAWTIO_ROLES=amq,admin,mqtt",
                    "--entrypoint", "/bin/sh", IMAGES["artemis"], "/config/entrypoint.sh",
                ])
                for _ in range(80):
                    logs = run(["podman", "logs", names["artemis"]], check=False)
                    if "Server is now active" in logs.stdout + logs.stderr:
                        break
                    time.sleep(0.25)
                else:
                    self.fail("Artemis non prêt")

                cookie_jar = base_dir / "cookies.txt"

                def curl_api(method: str, path: str, *, json_body=None, form=None):
                    body_file = base_dir / "body.out"
                    header_file = base_dir / "headers.out"
                    cmd = [
                        "curl", "-sS", "--cacert", str(ca),
                        "--resolve", f"authelia.home.lab:{caddy_port}:127.0.0.1",
                        "-H", "Host: authelia.home.lab",
                        "-H", "Origin: https://authelia.home.lab",
                        "-H", "X-Forwarded-Proto: https",
                        "-H", "X-Forwarded-Host: authelia.home.lab",
                        "-c", str(cookie_jar), "-b", str(cookie_jar),
                        "-o", str(body_file), "-D", str(header_file),
                        "-w", "%{http_code} %{redirect_url}", "-X", method,
                    ]
                    if json_body is not None:
                        cmd += ["-H", "Content-Type: application/json",
                                "--data", json.dumps(json_body)]
                    if form is not None:
                        cmd += ["-H", "Content-Type: application/x-www-form-urlencoded",
                                "--data", form]
                    cmd.append(f"https://authelia.home.lab:{caddy_port}{path}")
                    res = run(cmd, check=False)
                    status, _, redirect = res.stdout.partition(" ")
                    return int(status or 0), body_file.read_text(), header_file.read_text(), redirect

                status, body, _, _ = curl_api(
                    "POST", "/api/firstfactor",
                    json_body={"username": "admin", "password": "testLldapAdmin123",
                               "keepMeLoggedIn": False, "targetURL": "https://authelia.home.lab"},
                )
                self.assertEqual(status, 200, body)
                self.assertIn("authelia_session", cookie_jar.read_text())

                status, body, _, _ = curl_api(
                    "POST", "/api/secondfactor/totp",
                    json_body={"token": _totp(totp_b32), "targetURL": "https://authelia.home.lab"},
                )
                self.assertEqual(status, 200, body)

                verifier = base64.urlsafe_b64encode(os.urandom(40)).rstrip(b"=").decode()
                challenge = base64.urlsafe_b64encode(
                    hashlib.sha256(verifier.encode()).digest()
                ).rstrip(b"=").decode()
                state = "st" + secrets.token_hex(8)
                nonce = "nn" + secrets.token_hex(8)
                redirect_uri = "http://127.0.0.1:8765/callback"
                qs = urllib.parse.urlencode({
                    "client_id": "artemis", "redirect_uri": redirect_uri,
                    "response_type": "code", "scope": "openid profile email groups",
                    "state": state, "nonce": nonce, "code_challenge": challenge,
                    "code_challenge_method": "S256",
                })
                status, body, headers, redirect = curl_api("GET", f"/api/oidc/authorization?{qs}")
                self.assertEqual(status, 303, body)
                location = redirect
                if not location:
                    for line in headers.splitlines():
                        if line.lower().startswith("location:"):
                            location = line.split(":", 1)[1].strip()
                            break
                self.assertIn(redirect_uri, location, headers)
                parsed_loc = urllib.parse.urlparse(location)
                auth_code = urllib.parse.parse_qs(parsed_loc.query).get("code", [""])[0]
                self.assertTrue(auth_code, location)

                form = urllib.parse.urlencode({
                    "grant_type": "authorization_code", "code": auth_code,
                    "redirect_uri": redirect_uri, "client_id": "artemis",
                    "client_secret": values["oidc_client_secret_artemis"],
                    "code_verifier": verifier,
                })
                status, body, _, _ = curl_api("POST", "/api/oidc/token", form=form)
                self.assertEqual(status, 200, body)
                token_response = json.loads(body)
                identity_jwt = token_response.get("id_token", "")
                self.assertEqual(identity_jwt.count("."), 2, body)
                payload_b64 = identity_jwt.split(".")[1]
                payload = json.loads(base64.urlsafe_b64decode(
                    payload_b64 + "=" * ((4 - len(payload_b64) % 4) % 4)
                ))
                self.assertEqual(payload["iss"], "https://authelia.home.lab")
                self.assertIn("artemis", payload["aud"])
                self.assertEqual(payload["preferred_username"], "admin")
                self.assertIn("lldap_admin", payload.get("groups", []))
                self.assertIn("otp", payload.get("amr", []))

                client = _Mqtt5(artemis_port, ca)
                try:
                    reason = client.connect("ignored", identity_jwt, f"aa-{time.time_ns()}")
                    self.assertEqual(reason, 0)
                    topic = f"aa/{secrets.token_hex(4)}"
                    client.subscribe(topic, 2)
                    msgs = client.publish_and_receive(topic, b"real-authelia-token", 2)
                    self.assertEqual(msgs, [(topic, b"real-authelia-token", 2)])
                finally:
                    client.close()
            finally:
                for name in names.values():
                    subprocess.run(["podman", "rm", "-f", name], capture_output=True)
                subprocess.run(["podman", "network", "rm", "-f", network], capture_output=True)


if __name__ == "__main__":
    unittest.main()
