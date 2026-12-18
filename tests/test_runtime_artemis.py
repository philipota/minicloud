import base64
import json
import os
import shutil
import socket
import ssl
import struct
import subprocess
import tempfile
import threading
import time
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import urllib.error
import urllib.request
from pathlib import Path

from scripts.lib.render import build_env, render_template

REPO = Path(__file__).resolve().parent.parent
IMAGE = "docker.io/apache/artemis:2.57.0"


def _ready() -> bool:
    if not shutil.which("podman") or not shutil.which("openssl"):
        return False
    return subprocess.run(["podman", "image", "exists", IMAGE], capture_output=True).returncode == 0


def _free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def _varint(value: int) -> bytes:
    out = bytearray()
    while True:
        byte = value % 128
        value //= 128
        if value:
            byte |= 0x80
        out.append(byte)
        if not value:
            return bytes(out)


def _utf8(value: str) -> bytes:
    raw = value.encode("utf-8")
    return struct.pack(">H", len(raw)) + raw


class _Stream:
    def __init__(self, sock: socket.socket):
        self.sock = sock
        self.buf = bytearray()

    def send(self, data: bytes) -> None:
        self.sock.sendall(data)

    def read_exact(self, size: int) -> bytes:
        while len(self.buf) < size:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise ConnectionError("connexion fermée")
            self.buf.extend(chunk)
        out = bytes(self.buf[:size])
        del self.buf[:size]
        return out

    def read_until(self, marker: bytes) -> bytes:
        while marker not in self.buf:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise ConnectionError("connexion fermée")
            self.buf.extend(chunk)
        idx = self.buf.index(marker) + len(marker)
        out = bytes(self.buf[:idx])
        del self.buf[:idx]
        return out


class _WebSocketStream(_Stream):
    """Client WebSocket binaire minimal (sans dépendance externe)."""

    def __init__(self, sock: socket.socket):
        super().__init__(sock)
        self._raw = bytearray()

    def _raw_exact(self, size: int) -> bytes:
        while len(self._raw) < size:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise ConnectionError("connexion fermée")
            self._raw.extend(chunk)
        out = bytes(self._raw[:size])
        del self._raw[:size]
        return out

    def handshake(self, host: str) -> None:
        key = base64.b64encode(os.urandom(16)).decode("ascii")
        request = (
            "GET / HTTP/1.1\r\n"
            f"Host: {host}\r\n"
            "Upgrade: websocket\r\n"
            "Connection: Upgrade\r\n"
            f"Origin: https://{host}\r\n"
            f"Sec-WebSocket-Key: {key}\r\n"
            "Sec-WebSocket-Version: 13\r\n"
            "Sec-WebSocket-Protocol: mqtt\r\n\r\n"
        )
        self.sock.sendall(request.encode("ascii"))
        response = self.read_until(b"\r\n\r\n")
        if b" 101 " not in response.split(b"\r\n", 1)[0]:
            raise ConnectionError(f"handshake WebSocket refusé: {response[:120]!r}")

    def send(self, data: bytes) -> None:
        mask = os.urandom(4)
        length = len(data)
        header = bytearray([0x82])
        if length < 126:
            header.append(0x80 | length)
        elif length <= 0xFFFF:
            header.append(0x80 | 126)
            header.extend(struct.pack(">H", length))
        else:
            header.append(0x80 | 127)
            header.extend(struct.pack(">Q", length))
        header.extend(mask)
        masked = bytes(b ^ mask[i % 4] for i, b in enumerate(data))
        self.sock.sendall(bytes(header) + masked)

    def _read_frame(self) -> tuple[int, bytes]:
        first, second = self._raw_exact(2)
        opcode = first & 0x0F
        masked = bool(second & 0x80)
        length = second & 0x7F
        if length == 126:
            length = struct.unpack(">H", self._raw_exact(2))[0]
        elif length == 127:
            length = struct.unpack(">Q", self._raw_exact(8))[0]
        mask = self._raw_exact(4) if masked else b""
        payload = self._raw_exact(length)
        if masked:
            payload = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
        if opcode == 0x9:  # ping -> pong
            self._send_control(0xA, payload)
            return self._read_frame()
        if opcode == 0x8:
            raise ConnectionError("WebSocket fermé par le serveur")
        return opcode, payload

    def _send_control(self, opcode: int, payload: bytes) -> None:
        mask = os.urandom(4)
        masked = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
        self.sock.sendall(bytes([0x80 | opcode, 0x80 | len(payload)]) + mask + masked)

    def _fill(self) -> None:
        opcode, payload = self._read_frame()
        if opcode in (0x0, 0x1, 0x2):
            self.buf.extend(payload)

    def read_exact(self, size: int) -> bytes:
        while len(self.buf) < size:
            self._fill()
        out = bytes(self.buf[:size])
        del self.buf[:size]
        return out


class _Mqtt5:
    def __init__(self, port: int, cafile: Path, websockets: bool = False):
        raw = socket.create_connection(("127.0.0.1", port), timeout=5)
        ctx = ssl.create_default_context(cafile=str(cafile))
        ctx.check_hostname = True
        ctx.verify_mode = ssl.CERT_REQUIRED
        tls = ctx.wrap_socket(raw, server_hostname="localhost")
        self.stream: _Stream = _WebSocketStream(tls) if websockets else _Stream(tls)
        if websockets:
            self.stream.handshake(f"127.0.0.1:{port}")
        self._next_id = 1

    def close(self) -> None:
        try:
            self.stream.sock.close()
        except OSError:
            pass

    def _send_packet(self, packet_type_flags: int, body: bytes) -> None:
        self.stream.send(bytes([packet_type_flags]) + _varint(len(body)) + body)

    def _read_packet(self) -> tuple[int, int, bytes]:
        first = self.stream.read_exact(1)[0]
        multiplier = 1
        length = 0
        for _ in range(4):
            byte = self.stream.read_exact(1)[0]
            length += (byte & 0x7F) * multiplier
            if not byte & 0x80:
                break
            multiplier *= 128
        else:
            raise ValueError("remaining length MQTT invalide")
        return first >> 4, first & 0x0F, self.stream.read_exact(length)

    def connect(self, username: str, password: str, client_id: str, keepalive: int = 30) -> int:
        body = (
            _utf8("MQTT")
            + bytes([5])  # niveau MQTT 5
            + bytes([0xC2])  # clean start + username + password
            + struct.pack(">H", keepalive)
            + b"\x00"  # properties vides
            + _utf8(client_id)
            + _utf8(username)
            + _utf8(password)
        )
        self._send_packet(0x10, body)
        ptype, _, payload = self._read_packet()
        if ptype != 2 or len(payload) < 2:
            raise ConnectionError(f"CONNACK MQTT5 attendu, reçu type={ptype}")
        return payload[1]

    def subscribe(self, topic: str, qos: int) -> None:
        packet_id = self._next_id
        self._next_id += 1
        body = struct.pack(">H", packet_id) + b"\x00" + _utf8(topic) + bytes([qos])
        self._send_packet(0x82, body)
        ptype, _, payload = self._read_packet()
        if ptype != 9 or len(payload) < 4:
            raise ConnectionError(f"SUBACK attendu, reçu type={ptype} payload={payload!r}")
        granted = payload[-1]
        if granted > qos:
            raise ConnectionError(f"QoS accordée {granted} > demandée {qos}")

    def _ack(self, packet_type_flags: int, packet_id: int) -> None:
        # MQTT 5 : packet id + reason code 0 + properties vides
        self._send_packet(packet_type_flags, struct.pack(">H", packet_id) + b"\x00\x00")

    def publish_only(self, topic: str, payload: bytes, qos: int) -> None:
        packet_id = self._next_id
        self._next_id += 1
        body = _utf8(topic)
        if qos:
            body += struct.pack(">H", packet_id)
        body += b"\x00" + payload
        self._send_packet(0x30 | (qos << 1), body)
        if qos == 1:
            ptype, _, _ = self._read_packet()
            if ptype != 4:
                raise ConnectionError(f"PUBACK attendu, reçu {ptype}")
        elif qos == 2:
            ptype, _, _ = self._read_packet()
            if ptype != 5:
                raise ConnectionError(f"PUBREC attendu, reçu {ptype}")
            self.stream.send(bytes([0x62]) + _varint(2) + struct.pack(">H", packet_id))
            ptype, _, _ = self._read_packet()
            if ptype != 7:
                raise ConnectionError(f"PUBCOMP attendu, reçu {ptype}")

    def receive_messages(self, timeout: float = 5.0, limit: int = 1) -> list[tuple[str, bytes, int]]:
        received: list[tuple[str, bytes, int]] = []
        deadline = time.time() + timeout
        while time.time() < deadline and len(received) < limit:
            ptype, flags, body = self._read_packet()
            if ptype == 6:
                pid = struct.unpack(">H", body[:2])[0]
                self._ack(0x70, pid)
            if ptype != 3:
                continue
            qos_recv = (flags >> 1) & 0x03
            tlen = struct.unpack(">H", body[:2])[0]
            msg_topic = body[2:2 + tlen].decode("utf-8")
            idx = 2 + tlen
            msg_pid = None
            if qos_recv:
                msg_pid = struct.unpack(">H", body[idx:idx + 2])[0]
                idx += 2
            prop_len = 0
            shift = 0
            while True:
                byte = body[idx]
                idx += 1
                prop_len += (byte & 0x7F) << shift
                if not byte & 0x80:
                    break
                shift += 7
            idx += prop_len
            received.append((msg_topic, body[idx:], qos_recv))
            if qos_recv == 1 and msg_pid is not None:
                self._ack(0x40, msg_pid)
            elif qos_recv == 2 and msg_pid is not None:
                self._ack(0x50, msg_pid)
        return received

    def publish_and_receive(self, topic: str, payload: bytes, qos: int) -> list[tuple[str, bytes, int]]:
        packet_id = self._next_id
        self._next_id += 1
        body = _utf8(topic)
        if qos:
            body += struct.pack(">H", packet_id)
        body += b"\x00" + payload
        self._send_packet(0x30 | (qos << 1), body)

        need_puback = qos == 1
        need_pubrec = qos == 2
        need_pubcomp = False
        received: list[tuple[str, bytes, int]] = []
        deadline = time.time() + 5
        while time.time() < deadline:
            if received and not need_puback and not need_pubcomp:
                break
            ptype, flags, body = self._read_packet()
            if ptype == 3:
                qos_recv = (flags >> 1) & 0x03
                tlen = struct.unpack(">H", body[:2])[0]
                msg_topic = body[2:2 + tlen].decode("utf-8")
                idx = 2 + tlen
                msg_pid = None
                if qos_recv:
                    msg_pid = struct.unpack(">H", body[idx:idx + 2])[0]
                    idx += 2
                prop_len = 0
                shift = 0
                while True:
                    byte = body[idx]
                    idx += 1
                    prop_len += (byte & 0x7F) << shift
                    if not byte & 0x80:
                        break
                    shift += 7
                idx += prop_len
                received.append((msg_topic, body[idx:], qos_recv))
                if qos_recv == 1 and msg_pid is not None:
                    self._ack(0x40, msg_pid)
                elif qos_recv == 2 and msg_pid is not None:
                    self._ack(0x50, msg_pid)
            elif ptype == 4 and need_puback:
                need_puback = False
            elif ptype == 5 and need_pubrec:
                need_pubrec = False
                self.stream.send(bytes([0x62]) + _varint(2) + struct.pack(">H", packet_id))
                need_pubcomp = True
            elif ptype == 7 and need_pubcomp:
                need_pubcomp = False
            elif ptype == 6:
                pid = struct.unpack(">H", body[:2])[0]
                self._ack(0x70, pid)
        return received


@unittest.skipUnless(_ready(), "Podman/image Artemis/openssl indisponible")
class TestRuntimeArtemis(unittest.TestCase):
    def test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        name = f"arp-artemis-test-{os.getpid()}"
        with tempfile.TemporaryDirectory(dir=base) as d:
            tmp = Path(d)
            config, certs, data, ca = tmp / "config", tmp / "certs", tmp / "data", tmp / "ca"
            for p in (config, certs, data, ca):
                p.mkdir()
                os.chmod(p, 0o700)
            env = build_env(REPO / ".env.example")
            for src, dst in [
                ("config/artemis/entrypoint.sh.tpl", "entrypoint.sh"),
                ("config/artemis/broker.xml.tpl", "broker.xml"),
                ("config/artemis/login.config.tpl", "login.config"),
                ("config/artemis/jolokia-access.xml.tpl", "jolokia-access.xml"),
                ("config/artemis/management.xml.tpl", "management.xml"),
            ]:
                (config / dst).write_text(render_template((REPO / src).read_text(), env))
            os.chmod(config / "entrypoint.sh", 0o750)

            # CA de test + feuilles serveur Artemis et provider OIDC
            subprocess.run([
                "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                "-keyout", str(ca / "ca.key"), "-out", str(ca / "step-ca-root.crt"),
                "-subj", "/CN=Test step-ca", "-days", "1",
                "-addext", "basicConstraints=critical,CA:TRUE",
                "-addext", "keyUsage=critical,keyCertSign,cRLSign",
            ], check=True, capture_output=True)

            def make_cert(name: str, san: str) -> None:
                ext = tmp / f"{name}.ext"
                ext.write_text(
                    "basicConstraints=CA:FALSE\n"
                    "subjectKeyIdentifier=hash\n"
                    "authorityKeyIdentifier=keyid,issuer\n"
                    "keyUsage=digitalSignature,keyEncipherment\n"
                    "extendedKeyUsage=serverAuth\n"
                    f"subjectAltName={san}\n"
                )
                subprocess.run([
                    "openssl", "req", "-newkey", "rsa:2048", "-nodes",
                    "-keyout", str(certs / f"{name}.key"), "-out", str(tmp / f"{name}.csr"),
                    "-subj", f"/CN={name}",
                ], check=True, capture_output=True)
                subprocess.run([
                    "openssl", "x509", "-req", "-in", str(tmp / f"{name}.csr"),
                    "-CA", str(ca / "step-ca-root.crt"), "-CAkey", str(ca / "ca.key"),
                    "-CAcreateserial", "-out", str(certs / f"{name}.crt"),
                    "-days", "1", "-extfile", str(ext),
                ], check=True, capture_output=True)

            make_cert("server", "DNS:localhost,IP:127.0.0.1")
            make_cert("provider", "DNS:host.containers.internal,IP:169.254.1.2")
            keypass = tmp / "keypass"
            keypass.write_text("testkeystorepass")
            os.chmod(keypass, 0o600)
            subprocess.run([
                "openssl", "pkcs12", "-export", "-name", "artemis",
                "-in", str(certs / "server.crt"), "-inkey", str(certs / "server.key"),
                "-certfile", str(ca / "step-ca-root.crt"),
                "-out", str(certs / "server.p12"), "-passout", f"file:{keypass}",
            ], check=True, capture_output=True)

            # Mock provider OIDC HTTPS minimal (discovery + JWKS + JWT RS256)
            oidc_key = tmp / "oidc.key"
            subprocess.run([
                "openssl", "genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:2048",
                "-out", str(oidc_key),
            ], check=True, capture_output=True)
            modulus = subprocess.run(
                ["openssl", "rsa", "-in", str(oidc_key), "-noout", "-modulus"],
                capture_output=True, text=True, check=True,
            ).stdout.strip().split("=", 1)[1]
            modulus_int = int(modulus, 16)
            modulus_bytes = modulus_int.to_bytes((modulus_int.bit_length() + 7) // 8, "big")

            def b64u(raw: bytes) -> str:
                return base64.urlsafe_b64encode(raw).rstrip(b"=").decode("ascii")

            provider_port = _free_port()
            issuer = f"https://host.containers.internal:{provider_port}"
            jwks = {"keys": [{
                "kty": "RSA", "kid": "test-key", "use": "sig", "alg": "RS256",
                "n": b64u(modulus_bytes), "e": b64u((65537).to_bytes(3, "big")),
            }]}
            discovery = {
                "issuer": issuer,
                "jwks_uri": f"{issuer}/jwks.json",
                "authorization_endpoint": f"{issuer}/authorize",
                "token_endpoint": f"{issuer}/token",
                "response_types_supported": ["code"],
                "subject_types_supported": ["public"],
                "id_token_signing_alg_values_supported": ["RS256"],
            }

            class OidcHandler(BaseHTTPRequestHandler):
                def do_GET(self):  # noqa: N802
                    if self.path == "/.well-known/openid-configuration":
                        body = json.dumps(discovery).encode()
                    elif self.path == "/jwks.json":
                        body = json.dumps(jwks).encode()
                    else:
                        self.send_response(404)
                        self.end_headers()
                        return
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)

                def log_message(self, *args):
                    pass

            oidc_server = ThreadingHTTPServer(("0.0.0.0", provider_port), OidcHandler)
            ssl_ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            ssl_ctx.load_cert_chain(str(certs / "provider.crt"), str(certs / "provider.key"))
            oidc_server.socket = ssl_ctx.wrap_socket(oidc_server.socket, server_side=True)
            threading.Thread(target=oidc_server.serve_forever, daemon=True).start()

            login_text = (config / "login.config").read_text()
            self.assertIn('provider="https://authelia.home.lab"', login_text)
            (config / "login.config").write_text(
                login_text.replace("https://authelia.home.lab", issuer)
            )

            def make_jwt(groups=("mqtt",), username="mqtt-oidc", aud="artemis", exp_delta=3600):
                now = int(time.time())
                header = {"alg": "RS256", "typ": "JWT", "kid": "test-key"}
                payload = {
                    "iss": issuer, "aud": aud, "sub": "sub-oidc", "azp": "artemis",
                    "preferred_username": username, "groups": list(groups),
                    "iat": now, "nbf": now - 5, "exp": now + exp_delta,
                }
                h = b64u(json.dumps(header, separators=(",", ":")).encode())
                p = b64u(json.dumps(payload, separators=(",", ":")).encode())
                sig = subprocess.run(
                    ["openssl", "dgst", "-sha256", "-sign", str(oidc_key)],
                    input=f"{h}.{p}".encode(), capture_output=True, check=True,
                ).stdout
                return f"{h}.{p}.{b64u(sig)}"

            port_tls, port_wss, port_console = _free_port(), _free_port(), _free_port()
            cmd = [
                "podman", "run", "-d", "--name", name,
                "--userns=keep-id:uid=1001,gid=1001",
                "-p", f"127.0.0.1:{port_tls}:8883",
                "-p", f"127.0.0.1:{port_wss}:8884",
                "-p", f"127.0.0.1:{port_console}:8161",
                "-v", f"{config}:/config:ro,Z", "-v", f"{certs}:/certs:Z",
                "-v", f"{data}:/var/lib/artemis-instance:Z",
                "-v", f"{ca / 'step-ca-root.crt'}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                "-e", "ARTEMIS_INSTANCE_DIR=/var/lib/artemis-instance",
                "-e", "ARTEMIS_ADMIN_USER=admin", "-e", "ARTEMIS_ADMIN_PASSWORD=testAdminPass123",
                "-e", "ARTEMIS_KEYSTORE_PASSWORD=testkeystorepass",
                "-e", "ARTEMIS_MQTT_USER=mqtt", "-e", "ARTEMIS_MQTT_PASSWORD=testMqttPass123",
                "-e", "ARTEMIS_HAWTIO_ROLES=amq,admin,mqtt",
                "--entrypoint", "/bin/sh", IMAGE, "/config/entrypoint.sh",
            ]
            try:
                res = subprocess.run(cmd, capture_output=True, text=True)
                self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
                log = ""
                for _ in range(80):
                    logs_res = subprocess.run(["podman", "logs", name], capture_output=True, text=True)
                    log = logs_res.stdout + logs_res.stderr
                    if "Console available" in log:
                        break
                    time.sleep(0.25)
                self.assertIn("Started EPOLL Acceptor at 0.0.0.0:8883 for protocols [MQTT]", log)
                self.assertIn("Started EPOLL Acceptor at 0.0.0.0:8884 for protocols [MQTT]", log)
                self.assertIn("Server is now active", log)
                self.assertIn("HTTP Server started at http://0.0.0.0:8161", log)

                broker = data / "etc" / "broker.xml"
                self.assertTrue(broker.exists())
                st = broker.stat()
                self.assertEqual((st.st_uid, st.st_gid), (os.getuid(), os.getgid()))

                # Healthcheck Quadlet (bash /dev/tcp) opérationnel
                health = subprocess.run(
                    ["podman", "exec", name, "/bin/bash", "-c",
                     "exec 3<>/dev/tcp/127.0.0.1/8161"], capture_output=True, text=True,
                )
                self.assertEqual(health.returncode, 0, health.stderr)

                # Console web : auth Jolokia requise, bind 0.0.0.0 (via port publié)
                url = f"http://127.0.0.1:{port_console}/console/jolokia/version"
                with self.assertRaises(urllib.error.HTTPError) as ctx:
                    urllib.request.urlopen(url, timeout=5)
                self.assertEqual(ctx.exception.code, 403)
                ctx.exception.close()
                req = urllib.request.Request(url)
                auth_blob = base64.b64encode(b"admin:testAdminPass123").decode("ascii")
                req.add_header("Authorization", f"Basic {auth_blob}")
                req.add_header("Origin", "https://artemis.home.lab")
                with urllib.request.urlopen(req, timeout=5) as resp:
                    self.assertEqual(resp.status, 200)
                    self.assertIn("agent", json.loads(resp.read().decode("utf-8"))["value"])
                bad_req = urllib.request.Request(url)
                bad_req.add_header("Authorization", f"Basic {auth_blob}")
                bad_req.add_header("Origin", "https://evil.example")
                try:
                    with urllib.request.urlopen(bad_req, timeout=5) as resp:
                        bad_body = resp.read().decode("utf-8")
                except urllib.error.HTTPError as exc:
                    bad_body = exc.read().decode("utf-8")
                self.assertNotIn('"value"', bad_body)

                # Rôles console : admin, mqtt et amq autorisés ; toutes les
                # fonctions d'administration JMX disponibles pour admin et mqtt.
                profile = (data / "etc/artemis.profile").read_text()
                self.assertIn("HAWTIO_ROLES='amq,admin,mqtt'", profile)
                management = (data / "etc/management.xml").read_text()
                self.assertIn('roles="amq,admin,mqtt"', management)

                def jolokia(path: str, *, username: str = "admin",
                            credential: str = "testAdminPass123",
                            method: str = "GET", payload: dict | None = None):
                    data_bytes = json.dumps(payload).encode() if payload is not None else None
                    request = urllib.request.Request(
                        f"http://127.0.0.1:{port_console}/console/jolokia{path}",
                        data=data_bytes, method=method,
                    )
                    auth_value = base64.b64encode(f"{username}:{credential}".encode()).decode()
                    request.add_header("Authorization", f"Basic {auth_value}")
                    request.add_header("Origin", "https://artemis.home.lab")
                    if data_bytes:
                        request.add_header("Content-Type", "application/json")
                    try:
                        with urllib.request.urlopen(request, timeout=10) as response:
                            body = response.read().decode()
                            return response.status, json.loads(body) if body else {}
                    except urllib.error.HTTPError as exc:
                        body = exc.read().decode()
                        exc.close()
                        return exc.code, json.loads(body) if body else {}

                def exec_broker(op: str, args: list, *, username: str, credential: str):
                    payload = {
                        "type": "exec",
                        "mbean": 'org.apache.activemq.artemis:broker="artemis"',
                        "operation": op,
                        "arguments": args,
                    }
                    return jolokia("/", username=username, credential=credential,
                                   method="POST", payload=payload)

                for console_user, console_cred in (
                    ("admin", "testAdminPass123"),
                    ("mqtt", "testMqttPass123"),
                ):
                    with self.subTest(console_role=console_user):
                        status, body = jolokia("/version", username=console_user, credential=console_cred)
                        self.assertEqual(status, 200, body)
                        status, body = jolokia(
                            "/search/org.apache.activemq.artemis:*",
                            username=console_user, credential=console_cred,
                        )
                        self.assertEqual(status, 200, body)
                        address_name = f"ui.{console_user}"
                        queue_name = f"ui.{console_user}.q"
                        temp_user = f"ui-{console_user}"
                        checks = [
                            ("listAddresses(java.lang.String)", [","]),
                            ("createAddress(java.lang.String,java.lang.String)", [address_name, "ANYCAST"]),
                            ("createQueue(java.lang.String,java.lang.String)", [address_name, queue_name]),
                            ("listQueues(java.lang.String,int,int)", ["", 0, 50]),
                            ("getQueueNames(java.lang.String)", ["ANYCAST"]),
                            ("destroyQueue(java.lang.String)", [queue_name]),
                            ("deleteAddress(java.lang.String)", [address_name]),
                            ("addUser(java.lang.String,java.lang.String,java.lang.String,boolean)",
                             [temp_user, "TestPass123!", "mqtt", False]),
                            ("removeUser(java.lang.String)", [temp_user]),
                            ("reloadConfigurationFile()", []),
                        ]
                        for op, args in checks:
                            status, body = exec_broker(
                                op, args, username=console_user, credential=console_cred
                            )
                            self.assertEqual(status, 200, f"{op}: {body}")
                            self.assertEqual(body.get("status"), 200, f"{op}: {body}")

                # Un rôle non autorisé dans HAWTIO_ROLES reste refusé à la console
                status, body = exec_broker(
                    "addUser(java.lang.String,java.lang.String,java.lang.String,boolean)",
                    ["ui-viewer", "TestPass123!", "viewer", False],
                    username="admin", credential="testAdminPass123",
                )
                self.assertEqual(status, 200, body)
                self.assertEqual(body.get("status"), 200, body)
                status, _ = jolokia("/version", username="ui-viewer", credential="TestPass123!")
                self.assertEqual(status, 403)
                status, body = exec_broker(
                    "removeUser(java.lang.String)", ["ui-viewer"],
                    username="admin", credential="testAdminPass123",
                )
                self.assertEqual(status, 200, body)
                self.assertEqual(body.get("status"), 200, body)

                cafile = ca / "step-ca-root.crt"

                def exchange(port: int, *, websockets: bool = False, qos: int = 2,
                             username: str = "mqtt", credential: str = "testMqttPass123",
                             protocol_ok: bool = True):
                    client = _Mqtt5(port, cafile, websockets=websockets)
                    try:
                        cid = f"test-{os.getpid()}-{time.time_ns()}"
                        reason = client.connect(username, credential, cid)
                        if not protocol_ok:
                            return reason
                        self.assertEqual(reason, 0)
                        topic = f"test/{cid}"
                        client.subscribe(topic, qos)
                        msgs = client.publish_and_receive(topic, b"stepca-payload", qos)
                        self.assertEqual(msgs, [(topic, b"stepca-payload", qos)])
                        return reason
                    finally:
                        client.close()

                for qos in (0, 1, 2):
                    with self.subTest(transport="mqtts", qos=qos):
                        self.assertEqual(exchange(port_tls, qos=qos), 0)
                with self.subTest(transport="wss", qos=2):
                    self.assertEqual(exchange(port_wss, websockets=True, qos=2), 0)
                with self.subTest(auth="bad-password"):
                    bad = exchange(port_tls, credential="wrong", protocol_ok=False)
                    self.assertNotEqual(bad, 0)

                # OIDC JAAS : JWT Authelia placé dans le password MQTT (username ignoré)
                jwt_mqtt = make_jwt(groups=("mqtt",), username="mqtt-oidc")
                with self.subTest(auth="oidc-mqtt-tls", qos=2):
                    self.assertEqual(
                        exchange(port_tls, username="ignored", credential=jwt_mqtt, qos=2), 0
                    )
                with self.subTest(auth="oidc-mqtt-wss", qos=2):
                    self.assertEqual(
                        exchange(port_wss, websockets=True, username="ignored",
                                 credential=jwt_mqtt, qos=2), 0
                    )
                with self.subTest(auth="oidc-admin-role", qos=1):
                    jwt_admin = make_jwt(groups=("admins",), username="admin-oidc")
                    self.assertEqual(
                        exchange(port_tls, username="ignored", credential=jwt_admin, qos=1), 0
                    )
                bad_signature = jwt_mqtt[:-4] + ("BBBB" if jwt_mqtt.endswith("AAAA") else "AAAA")
                for label, jwt_bad in (
                    ("oidc-bad-audience", make_jwt(aud="other")),
                    ("oidc-expired", make_jwt(exp_delta=-60)),
                    ("oidc-bad-signature", bad_signature),
                ):
                    with self.subTest(auth=label):
                        reason = exchange(port_tls, username="ignored",
                                          credential=jwt_bad, protocol_ok=False)
                        self.assertNotEqual(reason, 0)

            finally:
                subprocess.run(["podman", "rm", "-f", name], capture_output=True)
                oidc_server.shutdown()
                oidc_server.server_close()


if __name__ == "__main__":
    unittest.main()
