#!/usr/bin/env python3
"""Rend les templates de config/ vers HOMELAB_CONFIG_DIR sans jamais rendre de secret."""
from __future__ import annotations

import argparse
from pathlib import Path

try:
    from .lib.render import build_env, render_tree
except ImportError:  # exécution directe : scripts/render_configs.py
    from lib.render import build_env, render_tree


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--source", default="config")
    ap.add_argument("--dest", default=None)
    ap.add_argument("--env-file", default=".env")
    ap.add_argument("--dry-run", action="store_true")
    return ap.parse_args()


def main() -> int:
    args = parse_args()
    repo = Path(__file__).resolve().parent.parent
    env_file = Path(args.env_file)
    if not env_file.exists():
        env_file = repo / ".env.example"
    env = build_env(env_file)
    dest = Path(args.dest or env.get("HOMELAB_CONFIG_DIR", "~/.config/arp-homelab")).expanduser()
    secrets_dir = Path(env.get("HOMELAB_SECRETS_DIR", "~/.config/arp-homelab/secrets")).expanduser()
    written = render_tree(repo / args.source, dest, env, dry_run=args.dry_run, secrets_dir=secrets_dir)
    print(f"{'[dry-run] ' if args.dry_run else ''}{len(written)} fichiers rendus vers {dest}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
