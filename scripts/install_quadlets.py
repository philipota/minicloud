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
    from .lib.userns import inject_userns, resolve_userns
except ImportError:  # exécution directe
    from lib.render import build_env, render_template
    from lib.userns import inject_userns, resolve_userns

def ordered_unit_services(repo: Path) -> list[str]:
    """Ordre de démarrage dérivé des blocs numérotés par utilité fonctionnelle."""
    network = sorted((repo / "quadlet").rglob("*.network"), key=lambda p: str(p.relative_to(repo / "quadlet")))
    containers = sorted((repo / "quadlet").rglob("*.container"), key=lambda p: str(p.relative_to(repo / "quadlet")))
    services: list[str] = []
    for p in network:
        # Podman Quadlet : <stem>.network -> <stem>-network.service
        name = f"{p.stem}-network.service"
        if name not in services:
            services.append(name)
    for p in containers:
        services.append(p.stem + ".service")
    return services


def start_installed_services(repo: Path) -> None:
    """Active/démarre les unités déjà installées, dans l'ordre des couches."""
    # L'agent d'opérations hôte doit être prêt avant le portail.
    subprocess.run(
        ["systemctl", "--user", "enable", "--now", "arp-homelab-portal-agent.service"],
        check=False,
    )
    for service in ordered_unit_services(repo):
        subprocess.run(["systemctl", "--user", "enable", "--now", service], check=False)
    # Mise à jour d'images + rollback automatique : mécanisme natif Podman.
    subprocess.run(["systemctl", "--user", "enable", "--now", "podman-auto-update.timer"], check=False)
    if shutil.which("restic"):
        subprocess.run(["systemctl", "--user", "enable", "--now", "arp-homelab-backup.timer"], check=False)
    else:
        print("restic absent : timer de sauvegarde non activé (voir host/backup/backup.env.example)")


def collect_quadlet_sources(repo: Path) -> list[Path]:
    files = sorted((repo / "quadlet").rglob("*.container"))
    files += sorted((repo / "quadlet").rglob("*.network"))
    return files


def install_quadlets(
    repo: Path,
    env: dict[str, str],
    dry_run: bool = True,
    skip_systemd: bool = False,
    inspect_images: bool | None = None,
    start_units: bool = True,
) -> list[Path]:
    dest = Path(env.get("HOMELAB_QUADLET_DIR", "~/.config/containers/systemd")).expanduser()
    installed: list[Path] = []
    if inspect_images is None:
        inspect_images = not dry_run and not skip_systemd
    for src in collect_quadlet_sources(repo):
        rendered = render_template(src.read_text(encoding="utf-8"), env)
        if src.suffix == ".container":
            name = ""
            image = ""
            for line in rendered.splitlines():
                if line.startswith("ContainerName="):
                    name = line.split("=", 1)[1].strip()
                elif line.startswith("Image="):
                    image = line.split("=", 1)[1].strip()
            userns = resolve_userns(image, name, env, inspect_images=inspect_images)
            rendered = inject_userns(rendered, userns)
            if env.get("HOMELAB_ENABLE_DATA_NETWORK", "false").lower() == "true":
                edge = env.get("HOMELAB_NETWORK", "homelab-net")
                data_net = env.get("HOMELAB_DATA_NETWORK", "homelab-data")
                if name in {"internal-tls", "step-ca"}:
                    if f"Network={data_net}" not in rendered:
                        rendered = rendered.replace(f"Network={edge}", f"Network={edge}\nNetwork={data_net}", 1)
                elif name != "caddy":
                    rendered = rendered.replace(f"Network={edge}", f"Network={data_net}", 1)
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
    repo_for_units = str(repo)
    if "/releases/" in repo_for_units and (repo.parent.parent / "current").parent.exists():
        # installation release (/opt/arp-homelab/releases/<tag>) -> pointe le lien stable
        repo_for_units = str(repo.parent.parent / "current")
    for src in sorted(systemd_src.rglob("*")):
        if src.is_dir():
            continue
        rel = src.relative_to(systemd_src)
        target = systemd_dest / rel
        if dry_run:
            print(f"[dry-run] systemd: {rel} -> {target}")
        else:
            target.parent.mkdir(parents=True, exist_ok=True)
            content = src.read_text().replace("@REPO_DIR@", repo_for_units)
            target.write_text(content)
            os.chmod(target, 0o644)
        installed.append(target)

    if dry_run:
        print("[dry-run] systemctl --user daemon-reload && enable --now podman-auto-update.timer + unités par couche")
    elif skip_systemd:
        print("systemd ignoré (--skip-systemd) : fichiers installés uniquement.")
    else:
        subprocess.run(["systemctl", "--user", "daemon-reload"], check=True)
        if start_units:
            start_installed_services(repo)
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
    install_quadlets(repo, env, dry_run=args.dry_run, skip_systemd=args.skip_systemd, inspect_images=False)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
