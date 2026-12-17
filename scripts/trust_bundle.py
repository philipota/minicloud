#!/usr/bin/env python3
"""Gestion du bundle de confiance step-ca partagé (chevauchement de racines, écriture atomique)."""
from __future__ import annotations

import argparse
import os
import tempfile
from pathlib import Path


def split_pem_blocks(pem: str) -> list[str]:
    blocks: list[str] = []
    current: list[str] = []
    in_block = False
    for line in pem.splitlines():
        if "-----BEGIN CERTIFICATE-----" in line:
            in_block = True
            current = [line]
        elif in_block:
            current.append(line)
            if "-----END CERTIFICATE-----" in line:
                blocks.append("\n".join(current).strip() + "\n")
                current = []
                in_block = False
    return blocks


def merge_roots(*pems: str) -> str:
    """Fusionne des racines en dédupliquant, en conservant l'ordre (ancienne puis nouvelle)."""
    out: list[str] = []
    for pem in pems:
        for block in split_pem_blocks(pem):
            if block not in out:
                out.append(block)
    return "".join(out)


def atomic_write_bundle(path: Path, data: str, mode: int = 0o644) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp = tempfile.mkstemp(prefix=".bundle.", dir=str(path.parent))
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            f.write(data)
        os.chmod(tmp, mode)
        os.replace(tmp, path)
    except Exception:
        try:
            os.unlink(tmp)
        except FileNotFoundError:
            pass
        raise


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--output", default="~/.config/arp-homelab/ca/step-ca-root.crt")
    ap.add_argument("--dry-run", action="store_true")
    args = ap.parse_args()
    out = Path(args.output).expanduser()
    print(f"{'[dry-run] ' if args.dry_run else ''}bundle CA: {out}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
