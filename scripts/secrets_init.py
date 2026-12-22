#!/usr/bin/env python3
"""Génère les secrets locaux manquants (chmod 600), sans jamais afficher leur valeur."""
from __future__ import annotations

import argparse
import base64
import hashlib
import os
import secrets
import subprocess
from pathlib import Path

try:
    from .lib.render import SECRET_NAMES, build_env
except ImportError:  # exécution directe
    from lib.render import SECRET_NAMES, build_env

# Secrets OIDC en clair (pour les applications clientes) et leur digest PBKDF2
# pour Authelia (les secrets clients en clair sont dépréciés par Authelia).
OIDC_SECRET_HASHES = {
    "oidc_client_secret_forgejo_hash": "oidc_client_secret_forgejo",
    "oidc_client_secret_vaultwarden_hash": "oidc_client_secret_vaultwarden",
    "oidc_client_secret_gotify_hash": "oidc_client_secret_gotify",
    "oidc_client_secret_syncin_hash": "oidc_client_secret_syncin",
    "oidc_client_secret_artemis_hash": "oidc_client_secret_artemis",
    "oidc_client_secret_silo_hash": "oidc_client_secret_silo",
    "oidc_client_secret_portal_hash": "oidc_client_secret_portal",
    "technitium_oidc_client_secret_hash": "technitium_oidc_client_secret",
    "wg_easy_oidc_client_secret_hash": "wg_easy_oidc_client_secret",
}


def _b64_authelia(raw: bytes) -> str:
    return base64.b64encode(raw).decode("ascii").replace("+", ".").rstrip("=")


def authelia_password_hash(password: str) -> str:
    """Format de digest Authelia v4.39 (PBKDF2-SHA512 310000 itérations)."""
    salt = secrets.token_bytes(16)
    digest = hashlib.pbkdf2_hmac("sha512", password.encode("utf-8"), salt, 310000, dklen=64)
    return f"$pbkdf2-sha512$310000${_b64_authelia(salt)}${_b64_authelia(digest)}"


def generate_secrets(secrets_dir: Path, dry_run: bool = False, podman: bool = False) -> list[str]:
    created: list[str] = []
    if dry_run:
        for name in SECRET_NAMES:
            path = secrets_dir / name
            if not path.exists():
                print(f"[dry-run] generate secret {name} -> {path} (0600)")
        return created

    secrets_dir.mkdir(parents=True, exist_ok=True)
    # nosemgrep: python.lang.security.audit.insecure-file-permissions.insecure-file-permissions
    os.chmod(secrets_dir, 0o700)
    for name in SECRET_NAMES:
        path = secrets_dir / name
        if path.exists():
            os.chmod(path, 0o600)
            continue
        # 64 octets = 512 bits d'entropie CSPRNG (token_urlsafe produit ~86 caractères)
        if name == "authelia_oidc_jwks_key":
            key_proc = subprocess.run(
                ["openssl", "genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:2048"],
                capture_output=True, check=True,
            )
            value = key_proc.stdout.decode("utf-8")
        elif name in OIDC_SECRET_HASHES:
            source = secrets_dir / OIDC_SECRET_HASHES[name]
            if not source.exists():
                raise FileNotFoundError(source)
            value = authelia_password_hash(source.read_text(encoding="utf-8").strip())
        else:
            value = secrets.token_urlsafe(64)
        tmp = path.with_name(path.name + ".tmp")
        tmp.write_text(value, encoding="utf-8")
        os.chmod(tmp, 0o600)
        os.replace(tmp, path)
        created.append(name)
        print(f"secret généré: {name}")
        if podman:
            subprocess.run(
                ["podman", "secret", "create", "--replace", name, str(path)],
                check=False,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
            )
    return created


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--env-file", default=".env")
    ap.add_argument("--secrets-dir", default=None)
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--podman", action="store_true", help="crée aussi les secrets Podman")
    return ap.parse_args()


def main() -> int:
    args = parse_args()
    repo = Path(__file__).resolve().parent.parent
    env_file = Path(args.env_file)
    if not env_file.exists():
        env_file = repo / ".env.example"
    env = build_env(env_file)
    secrets_dir = Path(
        args.secrets_dir or env.get("HOMELAB_SECRETS_DIR", "~/.config/arp-homelab/secrets")
    ).expanduser()
    generate_secrets(secrets_dir, dry_run=args.dry_run, podman=args.podman)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
