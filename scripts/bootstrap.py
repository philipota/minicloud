#!/usr/bin/env python3
"""Commande unique d'installation, de mise à jour et de rollback idempotents de la plateforme."""
from __future__ import annotations

import argparse
import subprocess
import sys
from pathlib import Path

try:
    from .bootstrap_host import apply_host_config
    from .install_quadlets import install_quadlets
    from .lib.render import build_env, render_tree
    from .lifecycle import (
        _restart_units,
        create_snapshot,
        record_event,
        rollback,
        set_current_release,
    )
    from .secrets_init import generate_secrets
    from .validate import verify_repo
except ImportError:  # exécution directe : scripts/bootstrap.py
    from bootstrap_host import apply_host_config
    from install_quadlets import install_quadlets
    from lib.render import build_env, render_tree
    from lifecycle import (
        _restart_units,
        create_snapshot,
        record_event,
        rollback,
        set_current_release,
    )
    from secrets_init import generate_secrets
    from validate import verify_repo

UNITS = [
    "homelab-net-network.service", "technitium.service", "step-ca.service", "caddy.service",
    "postgres.service", "lldap.service", "authelia.service", "lavinmq.service",
    "forgejo.service", "forgejo-runner.service", "vaultwarden.service",
    "vaultwarden-secrets-api.service", "wg-easy.service", "sync-in.service",
    "gotify.service", "static-site.service", "crowdsec.service",
]


def healthcheck(runner=subprocess.run) -> list[str]:
    failed = []
    for unit in UNITS:
        res = runner(["systemctl", "--user", "is-active", "--quiet", unit], check=False)
        if getattr(res, "returncode", 1) != 0:
            failed.append(unit)
    return failed


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", default=None)
    ap.add_argument("--env-file", default=".env")
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--skip-host", action="store_true")
    ap.add_argument("--skip-healthcheck", action="store_true")
    ap.add_argument("--rollback", nargs="?", const="__latest__", default=None, metavar="RELEASE_ID")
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

    config_dir = Path(env.get("HOMELAB_CONFIG_DIR", "~/.config/arp-homelab")).expanduser()
    quadlet_dir = Path(env.get("HOMELAB_QUADLET_DIR", "~/.config/containers/systemd")).expanduser()
    systemd_dir = Path(env.get("HOMELAB_SYSTEMD_USER_DIR", "~/.config/systemd/user")).expanduser()
    state_dir = Path(env.get("HOMELAB_STATE_DIR", "~/.local/state/arp-homelab")).expanduser()
    releases_dir = state_dir / "releases"

    if args.rollback is not None:
        target = None if args.rollback == "__latest__" else args.rollback
        print(f"arp-homelab — rollback{' (dry-run)' if dry_run else ''}")
        rollback(releases_dir, state_dir, config_dir, quadlet_dir, systemd_dir, env, target=target, dry_run=dry_run)
        return 0

    print(f"arp-homelab — {'plan (dry-run)' if dry_run else 'installation/mise à jour'}")

    pre_release = None
    if dry_run:
        print(f"[dry-run] snapshot pré-apply -> {releases_dir}")
    else:
        pre_release = create_snapshot(config_dir, quadlet_dir, systemd_dir, releases_dir, repo, env, label="pre-apply")
        print(f"snapshot pré-apply: {pre_release}")

    try:
        if not args.skip_host:
            apply_host_config(repo, env, dry_run=dry_run)

        secrets_dir = Path(env.get("HOMELAB_SECRETS_DIR", "~/.config/arp-homelab/secrets")).expanduser()
        generate_secrets(secrets_dir, dry_run=dry_run, podman=False)

        render_tree(repo / "config", config_dir, env, dry_run=dry_run)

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
            raise RuntimeError("validation échouée: " + "; ".join(errors))

        if not dry_run:
            if not args.skip_healthcheck:
                failed = healthcheck()
                if failed:
                    raise RuntimeError("healthcheck en échec: " + ", ".join(failed))
            applied = create_snapshot(config_dir, quadlet_dir, systemd_dir, releases_dir, repo, env, label="applied")
            set_current_release(state_dir, applied, action="apply")
            record_event(state_dir, {"event": "apply", "release_id": applied, "git_rev": applied})
        else:
            print("[dry-run] post-apply snapshot + healthcheck + enregistrement release")
    except Exception as exc:
        print(f"ÉCHEC pendant l'application: {exc}", file=sys.stderr)
        if not dry_run and pre_release:
            print(f"Rollback automatique vers {pre_release}...", file=sys.stderr)
            try:
                from .lifecycle import restore_snapshot
            except ImportError:
                from lifecycle import restore_snapshot
            restore_snapshot(releases_dir, pre_release, config_dir, quadlet_dir, systemd_dir)
            _restart_units(env, dry_run=False)
            set_current_release(state_dir, pre_release, action="auto-rollback")
            record_event(state_dir, {"event": "auto-rollback", "release_id": pre_release, "error": str(exc)})
        return 1

    print("Terminé." if not dry_run else "Plan dry-run terminé.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
