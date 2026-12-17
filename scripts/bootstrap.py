#!/usr/bin/env python3
"""Commande unique d'installation et de mise à jour idempotente de la plateforme."""
from __future__ import annotations

import argparse
from pathlib import Path

try:
    from .bootstrap_host import apply_host_config
    from .install_quadlets import install_quadlets
    from .lib.render import build_env, render_tree
    from .secrets_init import generate_secrets
    from .validate import verify_repo
except ImportError:  # exécution directe : scripts/bootstrap.py
    from bootstrap_host import apply_host_config
    from install_quadlets import install_quadlets
    from lib.render import build_env, render_tree
    from secrets_init import generate_secrets
    from validate import verify_repo


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", default=None)
    ap.add_argument("--env-file", default=".env")
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--skip-host", action="store_true")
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
    dry_run = args.dry_run

    print(f"arp-homelab — {'plan (dry-run)' if dry_run else 'installation/mise à jour'}")

    if not args.skip_host:
        apply_host_config(repo, env, dry_run=dry_run)

    secrets_dir = Path(env.get("HOMELAB_SECRETS_DIR", "~/.config/arp-homelab/secrets")).expanduser()
    generate_secrets(secrets_dir, dry_run=dry_run, podman=False)

    config_dir = Path(env.get("HOMELAB_CONFIG_DIR", "~/.config/arp-homelab")).expanduser()
    render_tree(repo / "config", config_dir, env, dry_run=dry_run)

    # La racine CA publique est copiée dans le bundle de confiance si déjà générée.
    bundle = config_dir / "ca" / "step-ca-root.crt"
    if not dry_run:
        bundle.parent.mkdir(parents=True, exist_ok=True)
        if not bundle.exists():
            bundle.write_text("# step-ca root CA placeholder — sera remplacé par la racine générée\n", encoding="utf-8")
            bundle.chmod(0o644)
    else:
        print(f"[dry-run] trust bundle: {bundle}")

    install_quadlets(repo, env, dry_run=dry_run)

    errors = verify_repo(repo)
    if errors:
        for err in errors:
            print(f"ERREUR de validation: {err}")
        return 1
    print("Terminé." if not dry_run else "Plan dry-run terminé.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
