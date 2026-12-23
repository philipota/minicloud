"""Hooks MkDocs pour publier aussi les exemples exécutables.

Les pages de documentation référencent les sources sous ``examples/``. On les
copie telles quelles dans le site pour que ces liens fonctionnent sur GitHub
Pages, sans dupliquer les fichiers dans ``docs/``.
"""

from __future__ import annotations

import shutil
from pathlib import Path


def on_post_build(config, **kwargs) -> None:
    root = Path(config["config_file_path"]).parent
    site_dir = Path(config["site_dir"])
    examples = root / "examples"
    if examples.is_dir():
        shutil.copytree(examples, site_dir / "examples", dirs_exist_ok=True)
    for name in ("LICENSE", "SECURITY.md", "CONTRIBUTING.md"):
        src = root / name
        if src.is_file():
            shutil.copy2(src, site_dir / name)
