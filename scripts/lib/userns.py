#!/usr/bin/env python3
"""Mapping UserNS pour garantir que les fichiers créés par un conteneur
non-root apparaissent possédés par app:app sur l'hôte."""
from __future__ import annotations

import subprocess


def env_key(container_name: str) -> str:
    return "USERNS_" + container_name.upper().replace("-", "_")


def inject_userns(rendered: str, userns: str | None) -> str:
    if not userns or "UserNS=" in rendered:
        return rendered
    lines = rendered.splitlines()
    out: list[str] = []
    inserted = False
    for line in lines:
        out.append(line)
        if line.startswith("Image=") and not inserted:
            out.append(f"UserNS={userns}")
            inserted = True
    return "\n".join(out) + "\n" if inserted else rendered


def _run_text(cmd: list[str], runner) -> str | None:
    try:
        res = runner(cmd, capture_output=True, text=True, check=False)
        if getattr(res, "returncode", 1) == 0:
            return (res.stdout or "").strip()
    except Exception:
        return None
    return None


def resolve_userns(
    image: str,
    container_name: str,
    env: dict[str, str],
    runner=subprocess.run,
    inspect_images: bool = True,
) -> str | None:
    """Retourne 'keep-id:uid=X,gid=Y' pour une image non-root, sinon None."""
    override = env.get(env_key(container_name), "").strip()
    if override:
        if override in ("none", "root", "0", "0:0"):
            return None
        return override
    if not inspect_images:
        return None

    # S'assure que l'image est disponible localement si ce n'est pas une image locale.
    inspect = ["podman", "image", "inspect", image, "--format", "{{.User}}"]
    user = _run_text(inspect, runner)
    if user is None:
        if not image.startswith("localhost/"):
            _run_text(["podman", "pull", "-q", image], runner)
            user = _run_text(inspect, runner)
        if user is None:
            print(f"AVERTISSEMENT: impossible d'inspecter {image}; UserNS non ajouté")
            return None

    user = user.strip()
    if user in ("", "root", "0", "0:0"):
        # Certaines images (ex. postgres) démarrent root puis drop vers un uid applicatif :
        # l'override USERNS_<SERVICE> permet de les gérer explicitement.
        return None

    if ":" in user:
        uid_s, gid_s = user.split(":", 1)
    else:
        uid_s, gid_s = user, ""
    if uid_s.isdigit() and (gid_s.isdigit() or not gid_s):
        uid = int(uid_s)
        gid = int(gid_s) if gid_s.isdigit() else uid
        return f"keep-id:uid={uid},gid={gid}"

    # Nom d'utilisateur : demander à l'image son uid/gid par défaut.
    out = _run_text(
        ["podman", "run", "--rm", "--network=none", "--entrypoint", "/bin/sh", image,
         "-c", "id -u; id -g"],
        runner,
    )
    if out:
        parts = out.split()
        if len(parts) >= 2 and parts[0].isdigit() and parts[1].isdigit():
            return f"keep-id:uid={parts[0]},gid={parts[1]}"
    print(f"AVERTISSEMENT: uid/gid introuvable pour {image} (USER={user}); UserNS non ajouté")
    return None
