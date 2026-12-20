#!/usr/bin/env python3
"""Commandes d'administration en lecture seule : état de la stack, santé, certificats."""
from __future__ import annotations

import argparse
import os
import shutil
import ssl
import subprocess
import sys
from email.utils import parsedate_to_datetime
from pathlib import Path

try:
    from .lib.render import SECRET_NAMES, build_env
except ImportError:
    from lib.render import SECRET_NAMES, build_env

UNITS = [
    "technitium.service", "step-ca.service", "internal-tls.service", "caddy.service", "crowdsec.service",
    "postgres.service", "lldap.service", "authelia.service", "artemis.service",
    "forgejo.service", "forgejo-runner.service", "vaultwarden.service",
    "vaultwarden-secrets-api.service", "wg-easy.service", "sync-in.service",
    "gotify.service", "static-site.service", "silo.service", "portal.service",
    "arp-homelab-portal-agent.service",
]


def _run(cmd: list[str], runner=subprocess.run):
    try:
        res = runner(cmd, capture_output=True, text=True, check=False)
        return res.returncode, (res.stdout or "").strip(), (res.stderr or "").strip()
    except Exception:
        return 1, "", ""


def collect_status(repo: Path, env: dict[str, str], runner=subprocess.run) -> dict:
    config_dir = Path(env.get("HOMELAB_CONFIG_DIR", "~/.config/arp-homelab")).expanduser()
    secrets_dir = Path(env.get("HOMELAB_SECRETS_DIR", "~/.config/arp-homelab/secrets")).expanduser()
    data_dir = Path(env.get("HOMELAB_DATA_DIR", "~/.local/share/arp-homelab")).expanduser()
    uid, gid = os.getuid(), os.getgid()

    services = {}
    for unit in UNITS:
        rc, out, _ = _run(["systemctl", "--user", "is-active", unit], runner)
        services[unit] = out if out else ("active" if rc == 0 else "inactive")

    timers = {}
    for unit in ("podman-auto-update.timer", "arp-homelab-cert-renew.timer", "arp-homelab-backup.timer"):
        rc, out, _ = _run(["systemctl", "--user", "is-active", unit], runner)
        timers[unit] = out if out else ("active" if rc == 0 else "inactive")

    missing_secrets = [n for n in SECRET_NAMES if not (secrets_dir / n).exists()]
    ownership_violations = []
    if data_dir.exists():
        for path in [data_dir, *sorted(data_dir.rglob("*"))]:
            st = path.lstat()
            if st.st_uid != uid or st.st_gid != gid:
                ownership_violations.append(f"{path}: {st.st_uid}:{st.st_gid}")

    certs = []
    certs_root = config_dir / "certs"
    if certs_root.exists():
        for cert in sorted(certs_root.rglob("*.crt")):
            try:
                info = ssl._ssl._test_decode_cert(str(cert))  # type: ignore[attr-defined]
                not_after = parsedate_to_datetime(info["notAfter"])
                days = (not_after.timestamp() - __import__("time").time()) / 86400
                certs.append((str(cert), round(days, 1)))
            except Exception:
                certs.append((str(cert), None))

    disk = None
    if data_dir.exists():
        usage = shutil.disk_usage(data_dir)
        disk = {"total_gib": round(usage.total / 1024**3, 1), "free_gib": round(usage.free / 1024**3, 1)}

    return {
        "services": services,
        "timers": timers,
        "missing_secrets": missing_secrets,
        "ownership_violations": ownership_violations,
        "certs": certs,
        "disk": disk,
        "config_dir_exists": config_dir.exists(),
        "data_dir_exists": data_dir.exists(),
    }


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--env-file", default=".env")
    ap.add_argument("--repo", default=None)
    ap.add_argument("--json", action="store_true")
    ap.add_argument("--check", action="store_true", help="sortie en échec si problème détecté")
    args = ap.parse_args()
    repo = Path(args.repo or Path(__file__).resolve().parent.parent).resolve()
    env_file = Path(args.env_file)
    if not env_file.is_absolute():
        env_file = repo / env_file
    if not env_file.exists():
        env_file = repo / ".env.example"
    env = build_env(env_file)
    status = collect_status(repo, env)
    if args.json:
        import json
        print(json.dumps(status, indent=2))
        return 0
    print("=== Services systemd utilisateur ===")
    for unit, state in status["services"].items():
        mark = "OK " if state == "active" else "KO "
        print(f"  {mark}{unit}: {state}")
    print("=== Timers ===")
    for unit, state in status["timers"].items():
        print(f"  {unit}: {state}")
    print(f"=== Données: config={status['config_dir_exists']} data={status['data_dir_exists']} ===")
    if status["disk"]:
        print(f"  disque: {status['disk']['free_gib']} GiB libres / {status['disk']['total_gib']} GiB")
    if status["ownership_violations"]:
        print(f"  ATTENTION: {len(status['ownership_violations'])} fichiers hors propriétaire app")
    if status["missing_secrets"]:
        print(f"  ATTENTION: secrets manquants: {', '.join(status['missing_secrets'][:10])}")
    print("=== Certificats ===")
    for path, days in status["certs"]:
        print(f"  {path}: {'?' if days is None else str(days) + ' jours'}")
    if args.check and (status["missing_secrets"] or status["ownership_violations"]):
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
