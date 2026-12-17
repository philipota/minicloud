#!/usr/bin/env python3
"""Rendu de templates et gestion des noms de secrets (aucune valeur secrète dans Git)."""
from __future__ import annotations

import os
import re
import shutil
from pathlib import Path

PLACEHOLDER_RE = re.compile(r"\$\{([A-Za-z0-9_]+)\}")

# Noms de secrets Podman / fichiers locaux. Ils ne doivent JAMAIS être
# substitués depuis un fichier d'environnement dans un template.
SECRET_NAMES = [
    "postgres_admin_password",
    "postgres_authelia_password",
    "postgres_forgejo_password",
    "postgres_vaultwarden_password",
    "postgres_syncin_password",
    "postgres_gotify_password",
    "postgres_lavinmq_password",
    "postgres_vaultwarden_secrets_api_password",
    "authelia_jwt_secret",
    "authelia_storage_encryption_key",
    "authelia_oidc_hmac_secret",
    "authelia_ldap_password",
    "lldap_jwt_secret",
    "lldap_admin_password",
    "oidc_client_secret_forgejo",
    "oidc_client_secret_vaultwarden",
    "oidc_client_secret_gotify",
    "oidc_client_secret_syncin",
    "oidc_client_secret_lavinmq",
    "vaultwarden_admin_token",
    "lavinmq_admin_password",
    "crowdsec_bouncer_key",
    "gotify_admin_password",
    "wg_easy_password_hash",
    "wg_easy_oidc_client_secret",
    "technitium_oidc_client_secret",
]


def expand_path(value: str) -> str:
    return os.path.expanduser(value)


def load_env_file(path: str | Path | None) -> dict[str, str]:
    """Charge un fichier .env simple (KEY=VALUE), sans échappement avancé."""
    env: dict[str, str] = {}
    if not path:
        return env
    p = Path(path)
    if not p.exists():
        return env
    for raw in p.read_text(encoding="utf-8").splitlines():
        line = raw.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        key = key.strip()
        value = value.strip()
        if len(value) >= 2 and value[0] == value[-1] and value[0] in ("'", '"'):
            value = value[1:-1]
        env[key] = value
    return env


def build_env(env_file: str | Path | None = None, extra: dict[str, str] | None = None) -> dict[str, str]:
    env = load_env_file(env_file)
    env.update({k: os.environ[k] for k in os.environ if k not in env})
    if extra:
        env.update(extra)
    return env


def render_template(text: str, env: dict[str, str]) -> str:
    """Remplace ${VAR} uniquement pour des variables non secrètes et définies."""
    def repl(match: re.Match[str]) -> str:
        name = match.group(1)
        if name in SECRET_NAMES:
            raise ValueError(f"secret variable must not be rendered from env: {name}")
        if name not in env:
            raise ValueError(f"unresolved template variable: {name}")
        value = env[name]
        if value == "":
            raise ValueError(f"empty template variable: {name}")
        return value

    return PLACEHOLDER_RE.sub(repl, text)


def render_file(src: Path, dst: Path, env: dict[str, str], dry_run: bool = False) -> None:
    text = src.read_text(encoding="utf-8")
    if src.name.endswith(".tpl"):
        text = render_template(text, env)
    if dry_run:
        print(f"[dry-run] render {src} -> {dst}")
        return
    dst.parent.mkdir(parents=True, exist_ok=True)
    mode = 0o640
    tmp = dst.with_name(dst.name + ".tmp")
    tmp.write_text(text, encoding="utf-8")
    os.chmod(tmp, mode)
    os.replace(tmp, dst)


def render_tree(source: Path, dest: Path, env: dict[str, str], dry_run: bool = False) -> list[Path]:
    written: list[Path] = []
    if not source.exists():
        raise FileNotFoundError(source)
    for src in sorted(source.rglob("*")):
        if src.is_dir():
            continue
        rel = src.relative_to(source)
        if src.name == "README.md":
            continue
        name = rel.name[:-4] if rel.name.endswith(".tpl") else rel.name
        dst = dest / rel.parent / name
        render_file(src, dst, env, dry_run=dry_run)
        written.append(dst)
    return written


def copy_tree(source: Path, dest: Path, dry_run: bool = False) -> list[Path]:
    out: list[Path] = []
    if not source.exists():
        return out
    for src in sorted(source.rglob("*")):
        if src.is_dir():
            continue
        rel = src.relative_to(source)
        dst = dest / rel
        if dry_run:
            print(f"[dry-run] copy {src} -> {dst}")
        else:
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, dst)
        out.append(dst)
    return out
