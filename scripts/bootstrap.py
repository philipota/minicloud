#!/usr/bin/env python3
"""Commande unique d'installation et de mise à jour idempotente de la plateforme.

Les mises à jour d'images et le rollback automatique sont délégués à Podman
(`podman auto-update` + timer systemd, `AutoUpdate=local|registry`). Le dépôt
Git (commits/tags) est la source de vérité des releases : un rollback de
configuration se fait par `git checkout <tag>` puis `./install.sh`.
"""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
from pathlib import Path

try:
    from .bootstrap_host import apply_host_config
    from .install_quadlets import install_quadlets, start_installed_services
    from .lib.render import build_env, render_tree
    from .lib.storage import check_data_ownership, ensure_data_dirs
    from .secrets_init import generate_secrets
    from .validate import verify_repo
except ImportError:  # exécution directe : scripts/bootstrap.py
    from bootstrap_host import apply_host_config
    from install_quadlets import install_quadlets, start_installed_services
    from lib.render import build_env, render_tree
    from lib.storage import check_data_ownership, ensure_data_dirs
    from secrets_init import generate_secrets
    from validate import verify_repo


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", default=None)
    ap.add_argument("--env-file", default=".env")
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--skip-host", action="store_true")
    ap.add_argument("--skip-systemd", action="store_true", help="écrire les fichiers sans appeler systemctl (CI/tests)")
    return ap.parse_args()


def main() -> int:
    args = parse_args()
    if os.geteuid() == 0:
        print("ERREUR: ne pas lancer install.sh en root/sudo (les données doivent rester à app).", file=sys.stderr)
        return 1
    repo = Path(args.repo or Path(__file__).resolve().parent.parent).resolve()
    env_file = Path(args.env_file)
    if not env_file.is_absolute():
        env_file = repo / env_file
    if not env_file.exists():
        env_file = repo / ".env.example"
    env = build_env(env_file)
    dry_run = args.dry_run

    print(f"arp-homelab — {'plan (dry-run)' if dry_run else 'installation/mise à jour'}")

    data_root = Path(env.get("HOMELAB_DATA_DIR", "~/.local/share/arp-homelab")).expanduser()
    ensure_data_dirs(repo, env, dry_run=dry_run, uid=os.getuid(), gid=os.getgid())

    if not args.skip_host:
        apply_host_config(repo, env, dry_run=dry_run)

    secrets_dir = Path(env.get("HOMELAB_SECRETS_DIR", "~/.config/arp-homelab/secrets")).expanduser()
    generate_secrets(secrets_dir, dry_run=dry_run, podman=not dry_run and not args.skip_systemd)

    config_dir = Path(env.get("HOMELAB_CONFIG_DIR", "~/.config/arp-homelab")).expanduser()
    render_tree(repo / "config", config_dir, env, dry_run=dry_run, secrets_dir=secrets_dir)

    bundle = config_dir / "ca" / "step-ca-root.crt"
    if not dry_run:
        bundle.parent.mkdir(parents=True, exist_ok=True)
        if not bundle.exists():
            bundle.write_text("# step-ca root CA placeholder — sera remplacé par la racine générée\n", encoding="utf-8")
            bundle.chmod(0o644)
    else:
        print(f"[dry-run] trust bundle: {bundle}")

    if not dry_run and not args.skip_systemd:
        step_init = repo / "scripts/step_ca_init.sh"
        if step_init.exists():
            subprocess.run(["bash", str(step_init), str(env_file)], check=True)
        build_portal = repo / "scripts/build_portal.sh"
        if build_portal.exists():
            subprocess.run(["bash", str(build_portal), str(env_file), "false"], check=True)

    install_quadlets(
        repo, env, dry_run=dry_run, skip_systemd=args.skip_systemd,
        inspect_images=not dry_run and not args.skip_systemd,
        start_units=False,
    )
    if not dry_run and not args.skip_systemd:
        # Démarrer d'abord le réseau et step-ca pour émettre les certificats
        # directs (PostgreSQL, LLDAP, Artemis, Silo) avant de lancer les applications.
        subprocess.run(["systemctl", "--user", "enable", "--now", "step-ca.service"], check=False)
        cert_boot = repo / "scripts/cert_bootstrap.sh"
        if cert_boot.exists():
            subprocess.run(["bash", str(cert_boot), str(env_file)], check=True)
        start_installed_services(repo)
        silo_init = repo / "scripts/silo_init.sh"
        if silo_init.exists():
            subprocess.run(["bash", str(silo_init), str(env_file)], check=True)

    errors = verify_repo(repo)
    if errors:
        for err in errors:
            print(f"ERREUR de validation: {err}")
        return 1
    if not dry_run:
        violations = check_data_ownership(data_root, os.getuid(), os.getgid())
        if violations:
            print("ERREUR: fichiers hors propriétaire app dans la zone de données:", file=sys.stderr)
            for v in violations[:20]:
                print(f"  {v}", file=sys.stderr)
            return 1
        print("Installés/mis à jour. Images : timer `podman-auto-update.timer` (rollback auto Podman).")
        print("Rollback config : `git checkout <tag>` puis `./install.sh`.")
    else:
        print("Plan dry-run terminé.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
