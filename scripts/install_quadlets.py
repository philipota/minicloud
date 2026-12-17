#!/usr/bin/env python3
"""Installe les Quadlets rendus et les unités systemd utilisateur (idempotent, --dry-run)."""
from __future__ import annotations

import argparse
import os
import shutil
import subprocess
from pathlib import Path

try:
    from .lib.render import build_env, render_template
except ImportError:  # exécution directe
    from lib.render import build_env, render_template

LAYER_ORDER = [
    "homelab.network",
    "technitium.container",
    "step-ca.container",
    "caddy.container",
    "postgres.container",
    "lldap.container",
    "authelia.container",
    "lavinmq.container",
    "forgejo.container",
    "forgejo-runner.container",
    "vaultwarden.container",
    "vaultwarden-secrets-api.container",
    "wg-easy.container",
    "sync-in.container",
    "gotify.container",
    "static-site.container",
    "crowdsec.container",
]


def collect_quadlet_sources(repo: Path) -> list[Path]:
    files = sorted((repo / "quadlet").rglob("*.container"))
    files += sorted((repo / "quadlet").rglob("*.network"))
    return files


def install_quadlets(repo: Path, env: dict[str, str], dry_run: bool = True, skip_systemd: bool = False) -> list[Path]:
    dest = Path(env.get("HOMELAB_QUADLET_DIR", "~/.config/containers/systemd")).expanduser()
    installed: list[Path] = []
    for src in collect_quadlet_sources(repo):
        rendered = render_template(src.read_text(encoding="utf-8"), env)
        target = dest / src.name
        if dry_run:
            print(f"[dry-run] quadlet: {src.relative_to(repo)} -> {target}")
        else:
            dest.mkdir(parents=True, exist_ok=True)
            tmp = target.with_name(target.name + ".tmp")
            tmp.write_text(rendered, encoding="utf-8")
            os.chmod(tmp, 0o644)
            os.replace(tmp, target)
        installed.append(target)

    # Copie récursive des unités/drop-ins systemd utilisateur (inclut timer.d).
    systemd_src = repo / "host/systemd"
    systemd_dest = Path(env.get("HOMELAB_SYSTEMD_USER_DIR", "~/.config/systemd/user")).expanduser()
    for src in sorted(systemd_src.rglob("*")):
        if src.is_dir():
            continue
        rel = src.relative_to(systemd_src)
        target = systemd_dest / rel
        if dry_run:
            print(f"[dry-run] systemd: {rel} -> {target}")
        else:
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, target)
        installed.append(target)

    if dry_run:
        print("[dry-run] systemctl --user daemon-reload && enable --now podman-auto-update.timer + unités par couche")
    elif skip_systemd:
        print("systemd ignoré (--skip-systemd) : fichiers installés uniquement.")
    else:
        subprocess.run(["systemctl", "--user", "daemon-reload"], check=True)
        for unit in LAYER_ORDER:
            service = unit[:-len(".container")] + ".service" if unit.endswith(".container") else "homelab-net-network.service"
            subprocess.run(["systemctl", "--user", "enable", "--now", service], check=False)
        # Mise à jour d'images + rollback automatique : mécanisme natif Podman.
        subprocess.run(["systemctl", "--user", "enable", "--now", "podman-auto-update.timer"], check=False)
    return installed


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", default=None)
    ap.add_argument("--env-file", default=".env")
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--skip-systemd", action="store_true")
    return ap.parse_args()


def main() -> int:
    args = parse_args()
    repo = Path(args.repo or Path(__file__).resolve().parent.parent).resolve()
    env_file = Path(args.env_file)
    if not env_file.is_absolute():
        env_file = repo / env_file
    if not env_file.exists():
        env_file = repo / ".env.example"
    env = build_env(env_file)
    install_quadlets(repo, env, dry_run=args.dry_run, skip_systemd=args.skip_systemd)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
