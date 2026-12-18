import os
import shutil
import subprocess
import tempfile
import time
import unittest
from pathlib import Path

from scripts.lib.render import build_env, render_template
from tests.test_runtime_artemis import _Mqtt5, _free_port

REPO = Path(__file__).resolve().parent.parent
IMAGE = "docker.io/apache/artemis:2.57.0"


def _ready() -> bool:
    if not shutil.which("podman") or not shutil.which("openssl"):
        return False
    return subprocess.run(["podman", "image", "exists", IMAGE], capture_output=True).returncode == 0


@unittest.skipUnless(_ready(), "Podman/image Artemis/openssl indisponible")
class TestRuntimeArtemisCluster(unittest.TestCase):
    def test_two_node_cluster_forwards_mqtt_qos2_both_directions(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        with tempfile.TemporaryDirectory(dir=base) as d:
            tmp = Path(d)
            pki = tmp / "certs"
            ca = tmp / "ca"
            for p in (pki, ca):
                p.mkdir()
                os.chmod(p, 0o700)
            env = build_env(REPO / ".env.example")
            network = f"arp-cl-net-{os.getpid()}"
            names = [f"arp-cl-n1-{os.getpid()}", f"arp-cl-n2-{os.getpid()}"]
            aliases = [f"cl-n1-{os.getpid()}", f"cl-n2-{os.getpid()}"]
            ports = [_free_port(), _free_port()]
            subprocess.run(["podman", "network", "rm", "-f", network], capture_output=True)
            subprocess.run(["podman", "network", "create", network], check=True, capture_output=True)
            try:
                subprocess.run([
                    "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                    "-keyout", str(ca / "ca.key"), "-out", str(ca / "step-ca-root.crt"),
                    "-subj", "/CN=Test step-ca", "-days", "1",
                    "-addext", "basicConstraints=critical,CA:TRUE",
                    "-addext", "keyUsage=critical,keyCertSign,cRLSign",
                ], check=True, capture_output=True)
                (tmp / "ext.cnf").write_text(
                    "basicConstraints=CA:FALSE\n"
                    "subjectKeyIdentifier=hash\n"
                    "authorityKeyIdentifier=keyid,issuer\n"
                    "keyUsage=digitalSignature,keyEncipherment\n"
                    "extendedKeyUsage=serverAuth\n"
                    "subjectAltName=DNS:localhost,IP:127.0.0.1\n"
                )
                subprocess.run([
                    "openssl", "req", "-newkey", "rsa:2048", "-nodes",
                    "-keyout", str(pki / "server.key"), "-out", str(tmp / "s.csr"),
                    "-subj", "/CN=localhost",
                ], check=True, capture_output=True)
                subprocess.run([
                    "openssl", "x509", "-req", "-in", str(tmp / "s.csr"),
                    "-CA", str(ca / "step-ca-root.crt"), "-CAkey", str(ca / "ca.key"),
                    "-CAcreateserial", "-out", str(pki / "server.crt"),
                    "-days", "1", "-extfile", str(tmp / "ext.cnf"),
                ], check=True, capture_output=True)
                keypass = tmp / "kp"
                keypass.write_text("testkeystorepass")
                os.chmod(keypass, 0o600)
                subprocess.run([
                    "openssl", "pkcs12", "-export", "-name", "artemis",
                    "-in", str(pki / "server.crt"), "-inkey", str(pki / "server.key"),
                    "-certfile", str(ca / "step-ca-root.crt"),
                    "-out", str(pki / "server.p12"), "-passout", f"file:{keypass}",
                ], check=True, capture_output=True)

                for idx in (0, 1):
                    node = tmp / f"n{idx + 1}"
                    (node / "config").mkdir(parents=True)
                    (node / "data").mkdir()
                    os.chmod(node / "config", 0o700)
                    os.chmod(node / "data", 0o700)
                    for src, dst in [
                        ("config/artemis/entrypoint.sh.tpl", "entrypoint.sh"),
                        ("config/artemis/broker-cluster.xml.tpl", "broker-cluster.xml"),
                        ("config/artemis/broker.xml.tpl", "broker.xml"),
                        ("config/artemis/login.config.tpl", "login.config"),
                        ("config/artemis/jolokia-access.xml.tpl", "jolokia-access.xml"),
                        ("config/artemis/management.xml.tpl", "management.xml"),
                    ]:
                        (node / "config" / dst).write_text(
                            render_template((REPO / src).read_text(), env)
                        )
                    os.chmod(node / "config/entrypoint.sh", 0o750)
                    res = subprocess.run([
                        "podman", "run", "-d", "--name", names[idx],
                        "--network", network, "--network-alias", aliases[idx],
                        "--userns=keep-id:uid=1001,gid=1001",
                        "-p", f"127.0.0.1:{ports[idx]}:8883",
                        "-v", f"{node}/config:/config:ro,Z",
                        "-v", f"{pki}:/certs:ro,z",
                        "-v", f"{node}/data:/var/lib/artemis-instance:Z",
                        "-v", f"{ca / 'step-ca-root.crt'}:/etc/arp-homelab/ca/step-ca-root.crt:ro,z",
                        "-e", "ARTEMIS_INSTANCE_DIR=/var/lib/artemis-instance",
                        "-e", "ARTEMIS_ADMIN_USER=admin",
                        "-e", "ARTEMIS_ADMIN_PASSWORD=testAdminPass123",
                        "-e", "ARTEMIS_KEYSTORE_PASSWORD=testkeystorepass",
                        "-e", "ARTEMIS_MQTT_USER=mqtt",
                        "-e", "ARTEMIS_MQTT_PASSWORD=testMqttPass123",
                        "-e", "ARTEMIS_HAWTIO_ROLES=amq,admin,mqtt",
                        "-e", "ARTEMIS_CLUSTER_ENABLED=true",
                        "-e", "ARTEMIS_CLUSTER_USER=artemis-cluster",
                        "-e", "ARTEMIS_CLUSTER_PASSWORD=testClusterPass123",
                        "-e", f"ARTEMIS_NODE_NAME=node{idx + 1}",
                        "-e", f"ARTEMIS_NODE_HOST={aliases[idx]}",
                        "-e", f"ARTEMIS_PEER_HOST={aliases[1 - idx]}",
                        "--entrypoint", "/bin/sh", IMAGE, "/config/entrypoint.sh",
                    ], capture_output=True, text=True)
                    self.assertEqual(res.returncode, 0, res.stdout + res.stderr)

                for name in names:
                    connected = False
                    for _ in range(120):
                        logs = subprocess.run(["podman", "logs", name], capture_output=True, text=True)
                        text = logs.stdout + logs.stderr
                        if "Server is now active" in text and "ClusterConnectionBridge" in text and "is connected" in text:
                            connected = True
                            break
                        time.sleep(0.25)
                    self.assertTrue(
                        connected,
                        subprocess.run(["podman", "logs", name], capture_output=True, text=True).stdout[-2000:],
                    )
                    self.assertIn("Started EPOLL Acceptor at 0.0.0.0:61616 for protocols [CORE]",
                                  subprocess.run(["podman", "logs", name], capture_output=True, text=True).stdout)

                cafile = ca / "step-ca-root.crt"

                def cross_node(src_port: int, dst_port: int, label: str) -> None:
                    sub = _Mqtt5(dst_port, cafile)
                    pub = _Mqtt5(src_port, cafile)
                    try:
                        self.assertEqual(sub.connect("mqtt", "testMqttPass123", f"sub-{label}"), 0)
                        topic = f"cluster/{label}/{time.time_ns()}"
                        sub.subscribe(topic, qos=2)
                        self.assertEqual(pub.connect("mqtt", "testMqttPass123", f"pub-{label}"), 0)
                        time.sleep(0.8)
                        pub.publish_only(topic, b"cluster-msg", qos=2)
                        msgs = sub.receive_messages(timeout=6)
                        self.assertEqual(msgs, [(topic, b"cluster-msg", 2)])
                    finally:
                        sub.close()
                        pub.close()

                cross_node(ports[0], ports[1], "n1-to-n2")
                cross_node(ports[1], ports[0], "n2-to-n1")
            finally:
                for name in names:
                    subprocess.run(["podman", "rm", "-f", name], capture_output=True)
                subprocess.run(["podman", "network", "rm", "-f", network], capture_output=True)


if __name__ == "__main__":
    unittest.main()
