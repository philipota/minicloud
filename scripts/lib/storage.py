#!/usr/bin/env python3
"""Garanties de propriété de la zone de données (compte app, jamais root/subuid)."""
from __future__ import annotations

import os
import re
from pathlib import Path

VOLUME_RE = re.compile(r"^Volume=\$\{HOMELAB_DATA_DIR\}/([^:,\s]+)", re.MULTILINE)


def data_mount_relpaths(repo: Path, env: dict[str, str]) -> list[str]:
    paths: set[str] = set()
    for unit in sorted((repo / "quadlet").rglob("*.container")):
        text = unit.read_text(encoding="utf-8")
        for match in VOLUME_RE.finditer(text):
            rel = match.group(1).strip("/")
            if rel:
                paths.add(rel)
    return sorted(paths)


def ensure_data_dirs(
    repo: Path,
    env: dict[str, str],
    dry_run: bool = False,
    uid: int | None = None,
    gid: int | None = None,
) -> list[Path]:
    data_root = Path(env.get("HOMELAB_DATA_DIR", "~/.local/share/arp-homelab")).expanduser()
    uid = os.getuid() if uid is None else uid
    gid = os.getgid() if gid is None else gid
    created: list[Path] = []
    targets = [data_root] + [data_root / rel for rel in data_mount_relpaths(repo, env)]
    for target in targets:
        if dry_run:
            print(f"[dry-run] data dir (app:app 0700): {target}")
            continue
        target.mkdir(parents=True, exist_ok=True, mode=0o700)
        # nosemgrep: python.lang.security.audit.insecure-file-permissions.insecure-file-permissions
        os.chmod(target, 0o700)
        st = target.stat()
        if st.st_uid != uid or st.st_gid != gid:
            raise PermissionError(
                f"{target} n'est pas possédé par {uid}:{gid} "
                f"(actuel {st.st_uid}:{st.st_gid}) — corriger avant déploiement"
            )
        created.append(target)
    return created


def check_data_ownership(root: Path, uid: int, gid: int) -> list[str]:
    violations: list[str] = []
    if not root.exists():
        return violations
    for path in [root, *sorted(root.rglob("*"))]:
        st = path.lstat()
        if st.st_uid != uid or st.st_gid != gid:
            violations.append(f"{path}: {st.st_uid}:{st.st_gid} (attendu {uid}:{gid})")
    return violations
