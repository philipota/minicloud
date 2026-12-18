#!/usr/bin/env python3
"""Prérequis hôte Fedora : sysctl, firewalld, SSH PQC, linger. Mode --dry-run par défaut pour les tests."""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
from pathlib import Path

try:
    from .lib.render import build_env
except ImportError:  # exécution directe
    from lib.render import build_env


def planned_actions(repo: Path, env: dict[str, str]) -> list[str]:
    return [
        "installer host/sysctl/99-arp-homelab.conf dans /etc/sysctl.d/ et appliquer sysctl --system",
        "ouvrir http/https, dns, cockpit et VPN via firewalld (ports Caddy configurables)",
        "installer host/ssh/99-arp-homelab-pq.conf dans /etc/ssh/sshd_config.d/",
        "générer la clé hôte SSH hybride ssh-mldsa44-ed25519 dans /etc/ssh si absente",
        "activer loginctl enable-linger pour l'utilisateur courant",
    ]


def apply_host_config(repo: Path, env: dict[str, str], dry_run: bool = True) -> list[str]:
    actions = planned_actions(repo, env)
    if dry_run:
        for action in actions:
            print(f"[dry-run] host: {action}")
        return actions

    def run(cmd: list[str], **kwargs):
        subprocess.run(cmd, check=True, **kwargs)

    run(["sudo", "install", "-m", "0644", str(repo / "host/sysctl/99-arp-homelab.conf"), "/etc/sysctl.d/99-arp-homelab.conf"])
    run(["sudo", "sysctl", "--system"])
    run(["sudo", "install", "-d", "/etc/systemd/journald.conf.d"])
    run(["sudo", "install", "-m", "0644", str(repo / "host/journald/99-arp-homelab.conf"), "/etc/systemd/journald.conf.d/99-arp-homelab.conf"])
    run(["sudo", "systemctl", "restart", "systemd-journald"])
    run(["sudo", "install", "-d", "/etc/ssh/sshd_config.d"])
    run(["sudo", "install", "-m", "0644", str(repo / "host/ssh/99-arp-homelab-pq.conf"), "/etc/ssh/sshd_config.d/99-arp-homelab-pq.conf"])
    host_key = "/etc/ssh/ssh_host_mldsa44_ed25519_key"
    if not Path(host_key).exists():
        run(["sudo", "ssh-keygen", "-t", "mldsa44-ed25519", "-f", host_key, "-N", ""])
    run(["bash", str(repo / "host/firewalld/arp-homelab.sh")])
    run(["sudo", "loginctl", "enable-linger", os.environ.get("USER", "app")])
    return actions


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", default=None)
    ap.add_argument("--env-file", default=".env")
    ap.add_argument("--dry-run", action="store_true")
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
    apply_host_config(repo, env, dry_run=args.dry_run)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
