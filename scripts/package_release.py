#!/usr/bin/env python3
"""Prépare l'archive de release auto-hébergée (tar.gz + SHA256SUMS)."""
from __future__ import annotations

import argparse
import hashlib
import shutil
import tarfile
from pathlib import Path

EXCLUDE_DIRS = {".git", "__pycache__", ".pytest_cache", ".venv", "dist"}
EXCLUDE_FILES = {".env", "secrets"}
EXCLUDE_SUFFIXES = {".pyc", ".pyo", ".tmp"}


def should_include(path: Path, repo: Path) -> bool:
    rel = path.relative_to(repo)
    if any(part in EXCLUDE_DIRS for part in rel.parts):
        return False
    if path.name in EXCLUDE_FILES or path.name.startswith(".env.") and path.name != ".env.example":
        return False
    if path.suffix in EXCLUDE_SUFFIXES:
        return False
    if "secrets" in rel.parts:
        return False
    return path.is_file()


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def build_archive(repo: Path, output_dir: Path, version: str) -> tuple[Path, Path, Path]:
    output_dir.mkdir(parents=True, exist_ok=True)
    archive = output_dir / f"arp-homelab-{version}.tar.gz"
    prefix = f"arp-homelab-{version}"
    with tarfile.open(archive, "w:gz") as tf:
        for path in sorted(repo.rglob("*")):
            if not should_include(path, repo):
                continue
            rel = path.relative_to(repo)
            tf.add(path, arcname=str(Path(prefix) / rel))
    sums = output_dir / "SHA256SUMS"
    sums.write_text(f"{sha256(archive)}  {archive.name}\n", encoding="utf-8")
    standalone = output_dir / "install-release.sh"
    shutil.copy2(repo / "install-release.sh", standalone)
    return archive, sums, standalone


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", default=None)
    ap.add_argument("--output-dir", default=None)
    ap.add_argument("--version", default=None)
    args = ap.parse_args()
    repo = Path(args.repo or Path(__file__).resolve().parent.parent).resolve()
    version = args.version or (repo / "VERSION").read_text(encoding="utf-8").strip()
    output_dir = Path(args.output_dir or repo / "dist").resolve()
    archive, sums, standalone = build_archive(repo, output_dir, version)
    print(f"archive: {archive}")
    print(f"checksums: {sums}")
    print(f"bootstrap: {standalone}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
