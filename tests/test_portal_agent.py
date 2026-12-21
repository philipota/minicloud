import http.client
import json
import os
import socket
import tempfile
import threading
import unittest
from pathlib import Path

from scripts import portal_agent

REPO = Path(__file__).resolve().parent.parent


class FakeRunner:
    def __init__(self):
        self.actions = []

    def show_unit(self, unit):
        return {
            "unit": unit, "load_state": "loaded", "active_state": "active",
            "sub_state": "running", "unit_file_state": "enabled",
            "main_pid": 42, "exec_main_code": 0,
        }

    def action(self, unit, action):
        self.actions.append((unit, action))
        return "done"

    def logs(self, unit, lines):
        return [f"log {unit} {lines}"]


class UnixHTTPConnection(http.client.HTTPConnection):
    def __init__(self, socket_path: Path):
        super().__init__("localhost", timeout=5)
        self.socket_path = socket_path

    def connect(self):
        sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        sock.settimeout(5)
        sock.connect(str(self.socket_path))
        self.sock = sock


class TestPortalAgent(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(dir="/tmp/opencode" if Path("/tmp/opencode").exists() else None)
        self.sock = Path(self.tmp.name) / "agent.sock"
        self.auth_value = "test-agent-auth-value-not-a-real-secret"
        self.runner = FakeRunner()
        self.agent = portal_agent.Agent(
            self.runner,
            allowed_units=["forgejo.service", "authelia.service"],
            protected_units=["authelia.service"],
            auth_value=self.auth_value,
        )
        self.server = portal_agent.make_server(self.sock, self.agent)
        self.thread = threading.Thread(target=self.server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True)
        self.thread.start()

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=2)
        self.tmp.cleanup()

    def request(self, method, path, body=None, authorized=True):
        conn = UnixHTTPConnection(self.sock)
        headers = {"Accept": "application/json"}
        if authorized:
            headers["Authorization"] = f"Bearer {self.auth_value}"
        raw = None
        if body is not None:
            raw = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        conn.request(method, path, body=raw, headers=headers)
        resp = conn.getresponse()
        data = resp.read()
        conn.close()
        return resp.status, json.loads(data.decode()) if data else {}

    def test_units_action_logs_and_policy_over_unix_socket(self):
        status, data = self.request("GET", "/v1/units")
        self.assertEqual(status, 200)
        self.assertEqual({u["unit"] for u in data["units"]}, {"forgejo.service", "authelia.service"})

        status, data = self.request("POST", "/v1/units/forgejo.service/action", {"action": "restart"})
        self.assertEqual(status, 200, data)
        self.assertTrue(data["ok"])
        self.assertEqual(self.runner.actions, [("forgejo.service", "restart")])

        status, data = self.request("GET", "/v1/units/forgejo.service/logs?lines=50")
        self.assertEqual(status, 200)
        self.assertEqual(data["lines"], ["log forgejo.service 50"])

        status, data = self.request("POST", "/v1/units/authelia.service/action", {"action": "stop"})
        self.assertEqual(status, 403)
        self.assertEqual(data["error"]["code"], "unit_protected")
        self.assertEqual(len(self.runner.actions), 1)

        status, data = self.request("POST", "/v1/units/authelia.service/action", {"action": "restart"})
        self.assertEqual(status, 403)
        self.assertEqual(data["error"]["code"], "unit_protected")
        self.assertEqual(len(self.runner.actions), 1)

        status, data = self.request("POST", "/v1/units/authelia.service/action", {"action": "restart", "force": True})
        self.assertEqual(status, 200, data)
        self.assertTrue(data["force"])
        self.assertEqual(self.runner.actions[-1], ("authelia.service", "restart"))

        status, data = self.request("POST", "/v1/units/authelia.service/action", {"action": "stop", "force": True})
        self.assertEqual(status, 200, data)
        self.assertTrue(data["force"])
        self.assertEqual(self.runner.actions[-1], ("authelia.service", "stop"))

        status, data = self.request("GET", "/v1/system")
        self.assertEqual(status, 200, data)
        self.assertIn("hostname", data)
        self.assertIn("cpu", data)
        self.assertIn("memory", data)
        self.assertIn("disks", data)
        self.assertIn("percent", data["memory"])

        status, data = self.request("POST", "/v1/units/unknown.service/action", {"action": "restart"})
        self.assertEqual(status, 404)
        status, data = self.request("POST", "/v1/units/forgejo.service/action", {"action": "eviltest"})
        self.assertEqual(status, 422)
        status, _ = self.request("GET", "/v1/units", authorized=False)
        self.assertEqual(status, 401)
        status, data = self.request("GET", "/v1/health")
        self.assertEqual(status, 200)

    def test_build_agent_requires_token_and_valid_units(self):
        secrets_dir = Path(self.tmp.name) / "secrets"
        secrets_dir.mkdir()
        with self.assertRaises(FileNotFoundError):
            portal_agent.build_agent({
                "HOMELAB_SECRETS_DIR": str(secrets_dir),
                "HOMELAB_DATA_DIR": str(Path(self.tmp.name) / "data"),
            })
        (secrets_dir / "portal_agent_token").write_text("x" * 64)
        agent = portal_agent.build_agent({
            "HOMELAB_SECRETS_DIR": str(secrets_dir),
            "HOMELAB_DATA_DIR": str(Path(self.tmp.name) / "data"),
        })
        self.assertIn("forgejo.service", agent.allowed)
        self.assertIn("authelia.service", agent.protected)

    def test_service_unit_and_agent_files_present(self):
        unit = (REPO / "host/systemd/arp-homelab-portal-agent.service").read_text()
        self.assertIn("scripts/portal_agent.py", unit)
        self.assertIn("Restart=always", unit)
        self.assertTrue(os.access(REPO / "scripts/portal_agent.py", os.X_OK))


if __name__ == "__main__":
    unittest.main()
