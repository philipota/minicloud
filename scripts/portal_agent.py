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


class SystemSampler:
    """Lit /proc et statvfs sans dépendance externe pour les métriques hôte."""

    def __init__(self, key_paths: list[tuple[str, str]] | None = None):
        self.key_paths = key_paths or [
            ("Racine /", "/"),
            ("Boot", "/boot"),
            ("Home / données", "/home"),
            ("Var", "/var"),
        ]
        self._cpu_lock = threading.Lock()
        self._cpu_last: tuple[int, int] | None = None

    @staticmethod
    def _cpu_times() -> tuple[int, int]:
        try:
            with open("/proc/stat", encoding="utf-8") as fh:
                parts = fh.readline().split()
            values = [int(x) for x in parts[1:]]
            idle = values[3] + (values[4] if len(values) > 4 else 0)
            return sum(values), idle
        except (OSError, ValueError, IndexError):
            return 0, 0

    def cpu(self) -> dict:
        with self._cpu_lock:
            prev = self._cpu_last
            cur = self._cpu_times()
            if prev is None:
                prev = cur
                time.sleep(0.1)
                cur = self._cpu_times()
            self._cpu_last = cur
        total_delta = cur[0] - prev[0]
        idle_delta = cur[1] - prev[1]
        percent = 0.0
        if total_delta > 0:
            percent = max(0.0, min(100.0, (total_delta - idle_delta) * 100.0 / total_delta))
        try:
            load1, load5, load15 = os.getloadavg()
        except OSError:
            load1 = load5 = load15 = 0.0
        return {
            "percent": round(percent, 1),
            "count": os.cpu_count() or 1,
            "load1": round(load1, 2),
            "load5": round(load5, 2),
            "load15": round(load15, 2),
        }

    @staticmethod
    def memory() -> dict:
        values: dict[str, int] = {}
        try:
            with open("/proc/meminfo", encoding="utf-8") as fh:
                for line in fh:
                    if ":" not in line:
                        continue
                    key, raw = line.split(":", 1)
                    parts = raw.strip().split()
                    if parts and parts[0].isdigit():
                        values[key] = int(parts[0]) * 1024
        except OSError:
            pass
        total = values.get("MemTotal", 0)
        available = values.get("MemAvailable", values.get("MemFree", 0))
        used = max(total - available, 0)
        swap_total = values.get("SwapTotal", 0)
        swap_free = values.get("SwapFree", 0)
        swap_used = max(swap_total - swap_free, 0)
        pct = round(used * 100.0 / total, 1) if total else 0.0
        swap_pct = round(swap_used * 100.0 / swap_total, 1) if swap_total else 0.0
        return {
            "total_bytes": total,
            "used_bytes": used,
            "available_bytes": available,
            "percent": pct,
            "swap_total_bytes": swap_total,
            "swap_used_bytes": swap_used,
            "swap_percent": swap_pct,
        }

    @staticmethod
    def _mounts() -> dict[str, str]:
        mounts: dict[str, str] = {}
        try:
            with open("/proc/mounts", encoding="utf-8") as fh:
                for line in fh:
                    parts = line.split()
                    if len(parts) < 3:
                        continue
                    mount = parts[1].replace("\\040", " ")
                    mounts[mount] = parts[2]
        except OSError:
            pass
        return mounts

    def disks(self) -> list[dict]:
        mounts = self._mounts()
        seen: set[str] = set()
        result: list[dict] = []
        for label, raw_path in self.key_paths:
            path = Path(raw_path).expanduser()
            try:
                real = str(path.resolve())
            except OSError:
                continue
            mount = "/"
            for candidate in mounts:
                if real == candidate or real.startswith(candidate.rstrip("/") + "/"):
                    if len(candidate) > len(mount):
                        mount = candidate
            if mount in seen:
                continue
            seen.add(mount)
            try:
                st = os.statvfs(real)
            except OSError:
                continue
            total = st.f_blocks * st.f_frsize
            free = st.f_bavail * st.f_frsize
            if total <= 0:
                continue
            used = max(total - free, 0)
            result.append({
                "label": label,
                "path": real,
                "mount": mount,
                "filesystem": mounts.get(mount, "unknown"),
                "total_bytes": total,
                "used_bytes": used,
                "free_bytes": free,
                "percent": round(used * 100.0 / total, 1),
            })
        return result

    def collect(self) -> dict:
        uptime = 0.0
        try:
            with open("/proc/uptime", encoding="utf-8") as fh:
                uptime = float(fh.read().split()[0])
        except (OSError, ValueError, IndexError):
            pass
        return {
            "hostname": socket.gethostname(),
            "timestamp": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
            "uptime_seconds": round(uptime, 1),
            "cpu": self.cpu(),
            "memory": self.memory(),
            "disks": self.disks(),
        }


class Agent:
    def __init__(
        self,
        runner: Runner,
        allowed_units: list[str],
        protected_units: list[str],
        auth_value: str,
        sampler: SystemSampler | None = None,
    ):
        self.runner = runner
        self.allowed = set(allowed_units)
        self.protected = set(protected_units)
        self.auth_value = auth_value
        self.sampler = sampler or SystemSampler()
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

    def action(self, unit: str, action: str, force: bool = False) -> dict:
        self.check_unit(unit)
        if action not in ALLOWED_ACTIONS:
            raise AgentError(422, "invalid_action", "action invalide")
        if action in ("stop", "restart") and unit in self.protected and not force:
            raise AgentError(403, "unit_protected", "unité protégée : arrêt ou redémarrage interdit sans force")
        if action in ("stop", "restart") and force:
            result = self.runner.action(unit, action)
            self.audit("unit_action", unit=unit, action=action, force=True, result=result)
            return {"unit": unit, "action": action, "force": True, "result": result, "ok": True}
        result = self.runner.action(unit, action)
        self.audit("unit_action", unit=unit, action=action, result=result)
        return {"unit": unit, "action": action, "result": result, "ok": True}

    def logs(self, unit: str, lines: int) -> dict:
        self.check_unit(unit)
        lines = max(1, min(lines, 500))
        result = self.runner.logs(unit, lines)
        self.audit("unit_logs", unit=unit, lines=lines)
        return {"unit": unit, "lines": result}

    def system(self) -> dict:
        return self.sampler.collect()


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
                if parsed.path == "/v1/system":
                    self._send_json(200, agent.system())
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
                force = body.get("force") is True
                self._send_json(200, agent.action(unit, action, force=force))
            except AgentError as err:
                self._error(err)

    return Handler


def make_server(socket_path: Path, agent: Agent) -> UnixHTTPServer:
    socket_path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    # nosemgrep: python.lang.security.audit.insecure-file-permissions.insecure-file-permissions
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
    sampler = SystemSampler([
        ("Racine /", "/"),
        ("Boot", "/boot"),
        ("Home / données", str(expand_tilde(env.get("HOME", "~")))),
        ("Données applicatives", str(data_dir)),
        ("Var", "/var"),
    ])
    return Agent(runner, allowed, protected, auth_value, sampler=sampler)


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
