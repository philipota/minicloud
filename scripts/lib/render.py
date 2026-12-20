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
    "postgres_vaultwarden_secrets_api_password",
    "authelia_jwt_secret",
    "authelia_storage_encryption_key",
    "authelia_oidc_hmac_secret",
    "authelia_ldap_password",
    "authelia_session_secret",
    "authelia_oidc_jwks_key",
    "lldap_jwt_secret",
    "lldap_admin_password",
    "oidc_client_secret_forgejo",
    "oidc_client_secret_vaultwarden",
    "oidc_client_secret_gotify",
    "oidc_client_secret_syncin",
    "oidc_client_secret_artemis",
    "oidc_client_secret_silo",
    "silo_root_password",
    "oidc_client_secret_portal",
    "portal_session_secret",
    "portal_agent_token",
    "vaultwarden_admin_token",
    "artemis_admin_password",
    "artemis_key_password",
    "artemis_mqtt_password",
    "artemis_cluster_password",
    "crowdsec_bouncer_key",
    "gotify_admin_password",
    "wg_easy_oidc_client_secret",
    "technitium_oidc_client_secret",
    "technitium_admin_password",
    "step_ca_password",
    "step_ca_provisioner_password",
    "forgejo_jwt_secret",
    "forgejo_secret_key",
    "forgejo_runner_registration_token",
    "vwapi_internal_token",
    "syncin_jwt_secret",
    "oidc_client_secret_forgejo_hash",
    "oidc_client_secret_vaultwarden_hash",
    "oidc_client_secret_gotify_hash",
    "oidc_client_secret_syncin_hash",
    "oidc_client_secret_artemis_hash",
    "oidc_client_secret_silo_hash",
    "oidc_client_secret_portal_hash",
    "technitium_oidc_client_secret_hash",
    "wg_easy_oidc_client_secret_hash",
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


def render_env_example(text: str, env: dict[str, str], secrets: dict[str, str]) -> str:
    """Rend un *.env.example en *.env réel (secret depuis fichiers locaux, mode 600)."""
    def repl(match: re.Match[str]) -> str:
        name = match.group(1)
        if name in SECRET_NAMES:
            if name not in secrets:
                raise ValueError(f"secret local manquant: {name}")
            return secrets[name]
        if name not in env:
            raise ValueError(f"unresolved template variable: {name}")
        return env[name]
    return PLACEHOLDER_RE.sub(repl, text)


def load_secrets_dir(secrets_dir: Path) -> dict[str, str]:
    out: dict[str, str] = {}
    if secrets_dir.exists():
        for p in secrets_dir.iterdir():
            if p.is_file() and p.name in SECRET_NAMES:
                out[p.name] = p.read_text(encoding="utf-8").strip()
    return out


def render_file(src: Path, dst: Path, env: dict[str, str], dry_run: bool = False, secrets: dict[str, str] | None = None) -> None:
    text = src.read_text(encoding="utf-8")
    is_env = src.name.endswith(".env.example")
    if dry_run:
        print(f"[dry-run] render {src} -> {dst}")
        return
    if is_env:
        text = render_env_example(text, env, secrets or {})
        mode = 0o600
    elif src.name.endswith(".tpl"):
        text = render_template(text, env)
        mode = 0o640
    else:
        mode = 0o640
    dst.parent.mkdir(parents=True, exist_ok=True)
    tmp = dst.with_name(dst.name + ".tmp")
    tmp.write_text(text, encoding="utf-8")
    os.chmod(tmp, mode)
    os.replace(tmp, dst)


def render_tree(source: Path, dest: Path, env: dict[str, str], dry_run: bool = False, secrets_dir: Path | None = None) -> list[Path]:
    written: list[Path] = []
    if not source.exists():
        raise FileNotFoundError(source)
    secrets = load_secrets_dir(secrets_dir) if secrets_dir else {}
    for src in sorted(source.rglob("*")):
        if src.is_dir():
            continue
        rel = src.relative_to(source)
        if src.name == "README.md":
            continue
        if rel.name.endswith(".tpl"):
            name = rel.name[:-4]
        elif rel.name.endswith(".env.example"):
            name = rel.name[:-len(".example")]
        else:
            name = rel.name
        dst = dest / rel.parent / name
        render_file(src, dst, env, dry_run=dry_run, secrets=secrets)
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
