#!/usr/bin/env python3
"""Cycle de vie de la stack : snapshots de release, rollback, historique, statut.

Les snapshots contiennent uniquement les configs rendues et les unités Quadlet/
systemd (jamais les secrets, clés, certificats ni données applicatives).
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import subprocess
import sys
import time
from pathlib import Path

try:
    from .lib.render import build_env
except ImportError:  # exécution directe
    from lib.render import build_env

SCHEMA_VERSION = 1
EXCLUDED_CONFIG_DIRS = {"secrets", "certs", "ca"}
MANAGED_SYSTEMD_PREFIX = "arp-homelab-"


def _now_iso() -> str:
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def git_rev(repo: Path) -> str:
    try:
        out = subprocess.run(
            ["git", "-C", str(repo), "rev-parse", "--short", "HEAD"],
            capture_output=True, text=True, check=False,
        )
        return out.stdout.strip() or "nogit"
    except Exception:
        return "nogit"


def _sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def _copy_managed(src: Path, dst: Path, exclude_top: set[str] | None = None, prefix: str | None = None) -> dict[str, str]:
    hashes: dict[str, str] = {}
    if not src.exists():
        return hashes
    dst.mkdir(parents=True, exist_ok=True)
    for child in sorted(src.iterdir()):
        if exclude_top and child.name in exclude_top:
            continue
        if prefix and child.is_file() and not child.name.startswith(prefix):
            continue
        target = dst / child.name
        if child.is_dir():
            if target.exists():
                shutil.rmtree(target)
            shutil.copytree(child, target)
        else:
            shutil.copy2(child, target)
        if target.is_dir():
            for f in sorted(target.rglob("*")):
                if f.is_file():
                    hashes[str(f.relative_to(dst))] = _sha256(f)
        else:
            hashes[str(target.relative_to(dst))] = _sha256(target)
    return hashes


def create_snapshot(
    config_dir: Path,
    quadlet_dir: Path,
    systemd_dir: Path,
    releases_dir: Path,
    repo: Path,
    env: dict[str, str],
    label: str = "manual",
    dry_run: bool = False,
) -> str:
    stamp = time.strftime("%Y%m%dT%H%M%SZ", time.gmtime())
    rel_id = f"{stamp}-{git_rev(repo)}-{label}"
    if dry_run:
        print(f"[dry-run] snapshot release {rel_id} -> {releases_dir}/{rel_id}")
        return rel_id

    releases_dir.mkdir(parents=True, exist_ok=True)
    base_id = rel_id
    suffix = 2
    while (releases_dir / rel_id).exists():
        rel_id = f"{base_id}-{suffix}"
        suffix += 1
    release_dir = releases_dir / rel_id
    release_dir.mkdir(parents=True, exist_ok=False)
    os.chmod(release_dir, 0o700)

    files: dict[str, str] = {}
    files.update({f"config/{k}": v for k, v in _copy_managed(config_dir, release_dir / "config", EXCLUDED_CONFIG_DIRS).items()})
    files.update({f"quadlet/{k}": v for k, v in _copy_managed(quadlet_dir, release_dir / "quadlet").items()})
    files.update({f"systemd/{k}": v for k, v in _copy_managed(systemd_dir, release_dir / "systemd", prefix=MANAGED_SYSTEMD_PREFIX).items()})

    manifest = {
        "schema_version": SCHEMA_VERSION,
        "release_id": rel_id,
        "created_at": _now_iso(),
        "git_rev": git_rev(repo),
        "label": label,
        "images": {k: v for k, v in sorted(env.items()) if k.startswith("IMAGE_")},
        "files": files,
    }
    (release_dir / "manifest.json").write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    os.chmod(release_dir / "manifest.json", 0o600)
    return rel_id


def list_releases(releases_dir: Path) -> list[dict]:
    if not releases_dir.exists():
        return []
    manifests = []
    for d in sorted(releases_dir.iterdir()):
        mp = d / "manifest.json"
        if d.is_dir() and mp.exists():
            try:
                manifests.append(json.loads(mp.read_text(encoding="utf-8")))
            except json.JSONDecodeError:
                continue
    manifests.sort(key=lambda m: (m.get("created_at", ""), m.get("release_id", "")))
    return manifests


def get_current_release(state_dir: Path) -> str | None:
    p = state_dir / "current.json"
    if not p.exists():
        return None
    try:
        return json.loads(p.read_text(encoding="utf-8")).get("release_id")
    except (json.JSONDecodeError, OSError):
        return None


def set_current_release(state_dir: Path, release_id: str, action: str = "apply") -> None:
    state_dir.mkdir(parents=True, exist_ok=True)
    payload = {"release_id": release_id, "updated_at": _now_iso(), "action": action}
    tmp = state_dir / "current.json.tmp"
    tmp.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
    os.chmod(tmp, 0o600)
    os.replace(tmp, state_dir / "current.json")


def record_event(state_dir: Path, event: dict) -> None:
    state_dir.mkdir(parents=True, exist_ok=True)
    event = dict(event)
    event.setdefault("at", _now_iso())
    p = state_dir / "history.jsonl"
    with p.open("a", encoding="utf-8") as f:
        f.write(json.dumps(event, sort_keys=True) + "\n")
    os.chmod(p, 0o600)


def _replace_managed(src: Path, dst: Path, exclude_top: set[str] | None = None, prefix: str | None = None) -> None:
    if not src.exists():
        return
    dst.mkdir(parents=True, exist_ok=True)
    for child in list(dst.iterdir()):
        if exclude_top and child.name in exclude_top:
            continue
        if prefix and child.is_file() and not child.name.startswith(prefix):
            continue
        if child.is_dir():
            shutil.rmtree(child)
        else:
            child.unlink()
    for child in sorted(src.iterdir()):
        target = dst / child.name
        if child.is_dir():
            shutil.copytree(child, target, dirs_exist_ok=True)
        else:
            shutil.copy2(child, target)


def restore_snapshot(
    releases_dir: Path,
    release_id: str,
    config_dir: Path,
    quadlet_dir: Path,
    systemd_dir: Path,
    dry_run: bool = False,
) -> None:
    release_dir = releases_dir / release_id
    if not (release_dir / "manifest.json").exists():
        raise FileNotFoundError(f"release inconnue: {release_id}")
    if dry_run:
        print(f"[dry-run] restore release {release_id} -> {config_dir}, {quadlet_dir}, {systemd_dir}")
        return
    _replace_managed(release_dir / "config", config_dir, exclude_top=EXCLUDED_CONFIG_DIRS)
    _replace_managed(release_dir / "quadlet", quadlet_dir)
    _replace_managed(release_dir / "systemd", systemd_dir, prefix=MANAGED_SYSTEMD_PREFIX)


def _restart_units(env: dict[str, str], dry_run: bool = False, runner=subprocess.run) -> None:
    if dry_run:
        print("[dry-run] systemctl --user daemon-reload && restart units arp-homelab")
        return
    runner(["systemctl", "--user", "daemon-reload"], check=False)
    for unit in (
        "homelab-net-network.service", "technitium.service", "step-ca.service", "caddy.service",
        "postgres.service", "lldap.service", "authelia.service", "lavinmq.service",
        "forgejo.service", "forgejo-runner.service", "vaultwarden.service",
        "vaultwarden-secrets-api.service", "wg-easy.service", "sync-in.service",
        "gotify.service", "static-site.service", "crowdsec.service",
        "arp-homelab-cert-renew.timer",
    ):
        runner(["systemctl", "--user", "restart", unit], check=False)


def rollback(
    releases_dir: Path,
    state_dir: Path,
    config_dir: Path,
    quadlet_dir: Path,
    systemd_dir: Path,
    env: dict[str, str],
    target: str | None = None,
    dry_run: bool = False,
    runner=subprocess.run,
) -> str | None:
    releases = list_releases(releases_dir)
    if not releases:
        print("Aucun snapshot de release disponible.")
        return None
    ids = [r["release_id"] for r in releases]
    current = get_current_release(state_dir)
    if target is None:
        if current in ids:
            idx = ids.index(current)
            if idx == 0:
                print("Aucune release précédente à restaurer.")
                return None
            target = ids[idx - 1]
        else:
            target = ids[-1]
    if target not in ids:
        raise ValueError(f"release demandée introuvable: {target}")
    print(f"{'[dry-run] ' if dry_run else ''}rollback vers {target}")
    restore_snapshot(releases_dir, target, config_dir, quadlet_dir, systemd_dir, dry_run=dry_run)
    if not dry_run:
        _restart_units(env, dry_run=False, runner=runner)
        set_current_release(state_dir, target, action="rollback")
        record_event(state_dir, {"event": "rollback", "release_id": target, "from": current})
    return target


def cleanup_releases(releases_dir: Path, keep: int = 5, dry_run: bool = False) -> list[str]:
    releases = list_releases(releases_dir)
    to_delete = releases[:-keep] if keep > 0 and len(releases) > keep else []
    removed = []
    for r in to_delete:
        rid = r["release_id"]
        if dry_run:
            print(f"[dry-run] remove old release {rid}")
        else:
            shutil.rmtree(releases_dir / rid, ignore_errors=True)
        removed.append(rid)
    return removed


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", default=None)
    ap.add_argument("--env-file", default=".env")
    ap.add_argument("--dry-run", action="store_true")
    sub = ap.add_subparsers(dest="command", required=True)
    sub.add_parser("snapshot")
    sub.add_parser("list")
    sub.add_parser("history")
    sub.add_parser("status")
    p_rb = sub.add_parser("rollback")
    p_rb.add_argument("--to", default=None)
    p_clean = sub.add_parser("cleanup")
    p_clean.add_argument("--keep", type=int, default=5)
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
    config_dir = Path(env.get("HOMELAB_CONFIG_DIR", "~/.config/arp-homelab")).expanduser()
    quadlet_dir = Path(env.get("HOMELAB_QUADLET_DIR", "~/.config/containers/systemd")).expanduser()
    systemd_dir = Path(env.get("HOMELAB_SYSTEMD_USER_DIR", "~/.config/systemd/user")).expanduser()
    state_dir = Path(env.get("HOMELAB_STATE_DIR", "~/.local/state/arp-homelab")).expanduser()
    releases_dir = state_dir / "releases"

    if args.command == "snapshot":
        rid = create_snapshot(config_dir, quadlet_dir, systemd_dir, releases_dir, repo, env, dry_run=args.dry_run)
        print(rid)
        return 0
    if args.command == "list":
        for r in list_releases(releases_dir):
            print(f"{r.get('release_id')}  git={r.get('git_rev')}  label={r.get('label')}  {r.get('created_at')}")
        return 0
    if args.command == "history":
        p = state_dir / "history.jsonl"
        if p.exists():
            print(p.read_text(encoding="utf-8"), end="")
        return 0
    if args.command == "status":
        current = get_current_release(state_dir)
        print(f"current={current or 'none'}")
        for r in list_releases(releases_dir)[-5:]:
            print(f"  {r.get('release_id')} ({r.get('label')})")
        return 0
    if args.command == "rollback":
        rollback(releases_dir, state_dir, config_dir, quadlet_dir, systemd_dir, env, target=args.to, dry_run=args.dry_run)
        return 0
    if args.command == "cleanup":
        cleanup_releases(releases_dir, keep=args.keep, dry_run=args.dry_run)
        return 0
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
