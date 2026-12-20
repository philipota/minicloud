#!/usr/bin/env python3
"""Agent d'opérations du portail : socket Unix local, allowlist systemd --user.

Le conteneur du portail n'a jamais accès au socket Podman ni à D-Bus. Il parle
uniquement à cet agent via un socket Unix monté et un jeton partagé. L'agent
n'exécute que des actions start/stop/restart/reload sur des unités autorisées,
et lit leurs logs via journalctl --user.
"""
from __future__ import annotations

import argparse
import hmac
import json
import os
import re
import signal
import socket
import socketserver
import subprocess
import sys
import threading
import time
import urllib.parse
from http.server import BaseHTTPRequestHandler
from pathlib import Path

DEFAULT_UNITS = [
    "authelia.service",
    "vaultwarden.service",
    "forgejo.service",
    "sync-in.service",
    "gotify.service",
    "wg-easy.service",
    "technitium.service",
    "artemis.service",
    "silo.service",
    "lldap.service",
    "vaultwarden-secrets-api.service",
    "crowdsec.service",
    "portal.service",
]

DEFAULT_PROTECTED = [
    "step-ca.service",
    "internal-tls.service",
    "caddy.service",
    "authelia.service",
    "lldap.service",
    "postgres.service",
    "portal.service",
    "portal-agent.service",
    "arp-homelab-portal-agent.service",
]

ALLOWED_ACTIONS = {"start", "stop", "restart", "reload"}
UNIT_RE = re.compile(r"^[a-z0-9][a-z0-9@._-]{0,63}\.service$")
MAX_BODY = 16 * 1024


class AgentError(Exception):
    def __init__(self, status: int, code: str, message: str):
        super().__init__(message)
        self.status = status
        self.code = code
        self.message = message


class Runner:
    """Exécute systemctl/journalctl --user sans shell."""

    def __init__(self, timeout: float = 30.0):
        self.timeout = timeout

    def _run(self, args: list[str], timeout: float | None = None) -> subprocess.CompletedProcess:
        return subprocess.run(
            args,
            capture_output=True,
            text=True,
            check=False,
            timeout=timeout or self.timeout,
        )

    def show_unit(self, unit: str) -> dict:
        props = "LoadState,ActiveState,SubState,UnitFileState,MainPID,ExecMainStatus"
        try:
            res = self._run(["systemctl", "--user", "show", unit, "--no-pager", f"--property={props}"], timeout=10)
        except (OSError, subprocess.TimeoutExpired) as exc:
            raise AgentError(503, "systemctl_unavailable", "systemctl --user indisponible") from exc
        values: dict[str, str] = {}
        for line in (res.stdout or "").splitlines():
            if "=" in line:
                key, value = line.split("=", 1)
                values[key.strip()] = value.strip()
        def as_int(key: str) -> int:
            try:
                return int(values.get(key, "0") or 0)
            except ValueError:
                return 0
        return {
            "unit": unit,
            "load_state": values.get("LoadState", "unknown"),
            "active_state": values.get("ActiveState", "unknown"),
            "sub_state": values.get("SubState", "unknown"),
            "unit_file_state": values.get("UnitFileState", "unknown"),
            "main_pid": as_int("MainPID"),
            "exec_main_code": as_int("ExecMainStatus"),
        }

    def action(self, unit: str, action: str) -> str:
        try:
            res = self._run(["systemctl", "--user", action, unit])
        except (OSError, subprocess.TimeoutExpired) as exc:
            raise AgentError(503, "systemctl_unavailable", "systemctl --user indisponible") from exc
        if res.returncode != 0:
            detail = (res.stderr or res.stdout or "").strip().splitlines()
            message = detail[-1][:200] if detail else "échec de l'action systemd"
            raise AgentError(502, "action_failed", message)
        return "done"

    def logs(self, unit: str, lines: int) -> list[str]:
        try:
            res = self._run(
                ["journalctl", "--user", "-u", unit, "-n", str(lines), "--no-pager", "-o", "short-iso"],
                timeout=10,
            )
        except FileNotFoundError as exc:
            raise AgentError(503, "journalctl_unavailable", "journalctl indisponible") from exc
        except (OSError, subprocess.TimeoutExpired) as exc:
            raise AgentError(503, "journalctl_unavailable", "journalctl --user indisponible") from exc
        if res.returncode != 0:
            raise AgentError(502, "logs_failed", "lecture des logs impossible")
        return (res.stdout or "").splitlines()


class Agent:
    def __init__(
        self,
        runner: Runner,
        allowed_units: list[str],
        protected_units: list[str],
        auth_value: str,
    ):
        self.runner = runner
        self.allowed = set(allowed_units)
        self.protected = set(protected_units)
        self.auth_value = auth_value
        self._audit_lock = threading.Lock()

    def audit(self, event: str, **fields) -> None:
        record = {"time": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "event": event, **fields}
        with self._audit_lock:
            print(json.dumps(record, ensure_ascii=False, separators=(",", ":")), flush=True)

    def check_unit(self, unit: str) -> None:
        if not UNIT_RE.fullmatch(unit) or unit not in self.allowed:
            raise AgentError(404, "unit_not_allowed", "unité non autorisée")

    def units(self) -> list[dict]:
        result = []
        for unit in sorted(self.allowed):
            result.append(self.runner.show_unit(unit))
        return result

    def action(self, unit: str, action: str) -> dict:
        self.check_unit(unit)
        if action not in ALLOWED_ACTIONS:
            raise AgentError(422, "invalid_action", "action invalide")
        if action == "stop" and unit in self.protected:
            raise AgentError(403, "unit_protected", "unité protégée : arrêt interdit")
        result = self.runner.action(unit, action)
        self.audit("unit_action", unit=unit, action=action, result=result)
        return {"unit": unit, "action": action, "result": result, "ok": True}

    def logs(self, unit: str, lines: int) -> dict:
        self.check_unit(unit)
        lines = max(1, min(lines, 500))
        result = self.runner.logs(unit, lines)
        self.audit("unit_logs", unit=unit, lines=lines)
        return {"unit": unit, "lines": result}


class UnixHTTPServer(socketserver.ThreadingUnixStreamServer):
    daemon_threads = True
    allow_reuse_address = True


def make_handler(agent: Agent):
    class Handler(BaseHTTPRequestHandler):
        server_version = "arp-portal-agent/1"
        sys_version = ""

        def log_message(self, fmt, *args):
            # Ne jamais journaliser les en-têtes (jeton) ni les query strings sensibles.
            return

        def _send_json(self, status: int, payload: dict) -> None:
            raw = json.dumps(payload, ensure_ascii=False).encode("utf-8")
            self.send_response(status)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Cache-Control", "no-store")
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)

        def _error(self, err: AgentError) -> None:
            self._send_json(err.status, {"error": {"code": err.code, "message": err.message}})

        def _authorized(self) -> bool:
            header = self.headers.get("Authorization", "")
            if not header.startswith("Bearer "):
                return False
            supplied = header[len("Bearer "):].strip()
            return hmac.compare_digest(supplied, agent.auth_value)

        def _body_json(self) -> dict:
            try:
                length = int(self.headers.get("Content-Length", "0") or "0")
            except ValueError:
                raise AgentError(400, "invalid_request", "Content-Length invalide")
            if length > MAX_BODY:
                raise AgentError(413, "payload_too_large", "corps trop volumineux")
            raw = self.rfile.read(length) if length else b"{}"
            try:
                value = json.loads(raw.decode("utf-8"))
            except (UnicodeDecodeError, json.JSONDecodeError) as exc:
                raise AgentError(400, "invalid_json", "JSON invalide") from exc
            if not isinstance(value, dict):
                raise AgentError(400, "invalid_json", "objet JSON requis")
            return value

        def do_GET(self):
            try:
                if not self._authorized():
                    raise AgentError(401, "unauthorized", "jeton invalide")
                parsed = urllib.parse.urlsplit(self.path)
                if parsed.path == "/v1/health":
                    self._send_json(200, {"status": "ok"})
                    return
                if parsed.path == "/v1/units":
                    self._send_json(200, {"units": agent.units()})
                    return
                parts = parsed.path.split("/")
                if len(parts) == 5 and parts[1] == "v1" and parts[2] == "units" and parts[4] == "logs":
                    unit = urllib.parse.unquote(parts[3])
                    query = urllib.parse.parse_qs(parsed.query)
                    try:
                        lines = int((query.get("lines") or ["200"])[0])
                    except ValueError:
                        lines = 200
                    self._send_json(200, agent.logs(unit, lines))
                    return
                raise AgentError(404, "not_found", "route inconnue")
            except AgentError as err:
                self._error(err)

        def do_POST(self):
            try:
                if not self._authorized():
                    raise AgentError(401, "unauthorized", "jeton invalide")
                parsed = urllib.parse.urlsplit(self.path)
                parts = parsed.path.split("/")
                if not (len(parts) == 5 and parts[1] == "v1" and parts[2] == "units" and parts[4] == "action"):
                    raise AgentError(404, "not_found", "route inconnue")
                unit = urllib.parse.unquote(parts[3])
                body = self._body_json()
                action = body.get("action")
                if not isinstance(action, str):
                    raise AgentError(422, "invalid_action", "action requise")
                self._send_json(200, agent.action(unit, action))
            except AgentError as err:
                self._error(err)

    return Handler


def make_server(socket_path: Path, agent: Agent) -> UnixHTTPServer:
    socket_path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    os.chmod(socket_path.parent, 0o700)
    try:
        socket_path.unlink()
    except FileNotFoundError:
        pass
    server = UnixHTTPServer(str(socket_path), make_handler(agent))
    os.chmod(socket_path, 0o600)
    return server


def expand_tilde(value: str) -> Path:
    return Path(value).expanduser()


def build_agent(env: dict[str, str]) -> Agent:
    data_dir = expand_tilde(env.get("HOMELAB_DATA_DIR", "~/.local/share/arp-homelab"))
    secrets_dir = expand_tilde(env.get("HOMELAB_SECRETS_DIR", "~/.config/arp-homelab/secrets"))
    token_path = Path(env.get("PORTAL_AGENT_TOKEN_FILE", str(secrets_dir / "portal_agent_token"))).expanduser()
    if not token_path.exists():
        raise FileNotFoundError(f"jeton agent absent: {token_path}")
    auth_value = token_path.read_text(encoding="utf-8").strip()
    if len(auth_value) < 32:
        raise ValueError("jeton agent trop court")
    allowed = [u.strip() for u in env.get("PORTAL_AGENT_ALLOWED_UNITS", ",".join(DEFAULT_UNITS)).split(",") if u.strip()]
    protected = [u.strip() for u in env.get("PORTAL_AGENT_PROTECTED_UNITS", ",".join(DEFAULT_PROTECTED)).split(",") if u.strip()]
    for unit in allowed + protected:
        if not UNIT_RE.fullmatch(unit):
            raise ValueError(f"unité invalide dans la configuration de l'agent: {unit!r}")
    runner = Runner()
    return Agent(runner, allowed, protected, auth_value)


def socket_path(env: dict[str, str]) -> Path:
    if env.get("PORTAL_AGENT_SOCKET"):
        return Path(env["PORTAL_AGENT_SOCKET"]).expanduser()
    data_dir = expand_tilde(env.get("HOMELAB_DATA_DIR", "~/.local/share/arp-homelab"))
    return data_dir / "portal-agent" / "agent.sock"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--socket", default=None)
    args = parser.parse_args()
    env = dict(os.environ)
    agent = build_agent(env)
    path = Path(args.socket).expanduser() if args.socket else socket_path(env)
    server = make_server(path, agent)
    stopping = threading.Event()

    def stop(_signum, _frame):
        stopping.set()
        threading.Thread(target=server.shutdown, daemon=True).start()

    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    agent.audit("agent_start", socket=str(path))
    try:
        server.serve_forever(poll_interval=0.5)
    finally:
        server.server_close()
        try:
            path.unlink()
        except FileNotFoundError:
            pass
        agent.audit("agent_stop")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
