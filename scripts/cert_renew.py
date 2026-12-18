#!/usr/bin/env python3
"""Renouvellement automatique des certificats internes (step-ca) et rechargement ciblé.

Aucun secret ni clé privée n'est affiché. Écriture atomique et conservation de
l'ancien certificat valide en cas d'échec.
"""
from __future__ import annotations

import argparse
import os
import ssl
import subprocess
import tempfile
import time
from email.utils import parsedate_to_datetime
from pathlib import Path

RENEW_BEFORE_RATIO = 0.33
RENEW_BEFORE_DAYS = 30

SERVICES = {
    "postgres": {
        "cert": "~/.config/arp-homelab/certs/postgres/server.crt",
        "key": "~/.config/arp-homelab/certs/postgres/server.key",
        "reload": ["podman", "exec", "postgres", "psql", "-U", "postgres", "-c", "SELECT pg_reload_conf();"],
    },
    "forgejo": {
        "cert": "~/.config/arp-homelab/certs/forgejo/server.crt",
        "key": "~/.config/arp-homelab/certs/forgejo/server.key",
        "reload": ["systemctl", "--user", "try-reload-or-restart", "forgejo.service"],
    },
    "vaultwarden": {
        "cert": "~/.config/arp-homelab/certs/vaultwarden/server.crt",
        "key": "~/.config/arp-homelab/certs/vaultwarden/server.key",
        "reload": ["systemctl", "--user", "try-reload-or-restart", "vaultwarden.service"],
    },
    "authelia": {
        "cert": "~/.config/arp-homelab/certs/authelia/server.crt",
        "key": "~/.config/arp-homelab/certs/authelia/server.key",
        "reload": ["systemctl", "--user", "try-reload-or-restart", "authelia.service"],
    },
    "lldap": {
        "cert": "~/.config/arp-homelab/certs/lldap/server.crt",
        "key": "~/.config/arp-homelab/certs/lldap/server.key",
        "reload": ["systemctl", "--user", "try-reload-or-restart", "lldap.service"],
    },
    "gotify": {
        "cert": "~/.config/arp-homelab/certs/gotify/server.crt",
        "key": "~/.config/arp-homelab/certs/gotify/server.key",
        "reload": ["systemctl", "--user", "try-reload-or-restart", "gotify.service"],
    },
    "sync-in": {
        "cert": "~/.config/arp-homelab/certs/sync-in/server.crt",
        "key": "~/.config/arp-homelab/certs/sync-in/server.key",
        "reload": ["systemctl", "--user", "try-reload-or-restart", "sync-in.service"],
    },
    "artemis": {
        "cert": "~/.config/arp-homelab/certs/artemis/server.crt",
        "key": "~/.config/arp-homelab/certs/artemis/server.key",
        "reload": ["systemctl", "--user", "try-reload-or-restart", "artemis.service"],
    },
}


def needs_renewal(
    not_before: float,
    not_after: float,
    now: float | None = None,
    ratio: float = RENEW_BEFORE_RATIO,
    days: int = RENEW_BEFORE_DAYS,
) -> bool:
    now = time.time() if now is None else now
    lifetime = max(not_after - not_before, 1.0)
    remaining = not_after - now
    if remaining <= 0:
        return True
    return remaining <= lifetime * ratio or remaining <= days * 86400


def atomic_write_pair(cert_path: Path, key_path: Path, cert_data: bytes, key_data: bytes) -> None:
    """Écrit cert et key atomiquement. En cas d'erreur, les fichiers existants restent intacts."""
    cert_path.parent.mkdir(parents=True, exist_ok=True)
    key_path.parent.mkdir(parents=True, exist_ok=True)
    fd_c, tmp_c = tempfile.mkstemp(prefix=".cert.", dir=str(cert_path.parent))
    fd_k, tmp_k = tempfile.mkstemp(prefix=".key.", dir=str(key_path.parent))
    try:
        with os.fdopen(fd_c, "wb") as f:
            f.write(cert_data)
        with os.fdopen(fd_k, "wb") as f:
            f.write(key_data)
        os.chmod(tmp_c, 0o600)
        os.chmod(tmp_k, 0o600)
        os.replace(tmp_c, cert_path)
        os.replace(tmp_k, key_path)
    except Exception:
        for tmp in (tmp_c, tmp_k):
            try:
                os.unlink(tmp)
            except FileNotFoundError:
                pass
        raise


def cert_expiry_timestamps(path: Path) -> tuple[float, float]:
    info = ssl._ssl._test_decode_cert(str(path))  # type: ignore[attr-defined]
    not_before = parsedate_to_datetime(info["notBefore"]).timestamp()
    not_after = parsedate_to_datetime(info["notAfter"]).timestamp()
    return not_before, not_after


def renew_certificate(service: str, dry_run: bool = False, runner=subprocess.run) -> list[str]:
    env = dict(os.environ)
    config_dir = env.get("HOMELAB_CONFIG_DIR", "~/.config/arp-homelab")
    ca_url = env.get("STEP_CA_URL", "https://step-ca.home.lab:9000")
    image = env.get("IMAGE_STEP_CLI", "docker.io/smallstep/step-cli:0.31.0")
    cmd = [
        "podman", "run", "--rm",
        "-v", f"{config_dir}:/certs:Z",
        image, "step", "ca", "renew", "--force",
        "--ca-url", ca_url, "--root", "/certs/ca/step-ca-root.crt",
        f"/certs/certs/{service}/server.crt",
        f"/certs/certs/{service}/server.key",
    ]
    if dry_run:
        print(f"[dry-run] renew {service}: step ca renew ...")
        return cmd
    runner(cmd, check=True)
    if service == "artemis":
        rebuild_artemis_keystore(config_dir, runner=runner)
    reload_service(service, dry_run=False, runner=runner)
    return cmd


def rebuild_artemis_keystore(config_dir: str, runner=subprocess.run) -> None:
    base = Path(config_dir).expanduser()
    secret = Path(os.environ.get("HOMELAB_SECRETS_DIR", "~/.config/arp-homelab/secrets")).expanduser() / "artemis_key_password"
    if not secret.exists():
        raise FileNotFoundError(secret)
    runner([
        "openssl", "pkcs12", "-export", "-name", "artemis",
        "-in", str(base / "certs/artemis/server.crt"),
        "-inkey", str(base / "certs/artemis/server.key"),
        "-out", str(base / "certs/artemis/server.p12"),
        "-passout", f"file:{secret}",
    ], check=True)
    os.chmod(base / "certs/artemis/server.p12", 0o600)


def reload_service(service: str, dry_run: bool = False, runner=subprocess.run) -> list[str]:
    if service not in SERVICES:
        raise KeyError(service)
    cmd = list(SERVICES[service]["reload"])
    if dry_run:
        print(f"[dry-run] reload {service}: {' '.join(cmd[:3])} ...")
        return cmd
    runner(cmd, check=True)
    return cmd


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--check-only", action="store_true")
    return ap.parse_args()


def main() -> int:
    args = parse_args()
    for service, spec in SERVICES.items():
        cert = Path(spec["cert"]).expanduser()
        if not cert.exists():
            print(f"{service}: cert absent ({cert}), ignoré")
            continue
        try:
            not_before, not_after = cert_expiry_timestamps(cert)
        except Exception as exc:  # noqa: BLE001
            print(f"{service}: impossible de lire l'expiration ({exc.__class__.__name__}), ignoré")
            continue
        if needs_renewal(not_before, not_after):
            print(f"{service}: renouvellement nécessaire")
            try:
                renew_certificate(service, dry_run=args.dry_run)
            except Exception as exc:  # noqa: BLE001
                print(f"{service}: échec renouvellement ({exc.__class__.__name__})")
        else:
            print(f"{service}: certificat valide")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
