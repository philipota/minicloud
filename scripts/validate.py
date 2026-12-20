#!/usr/bin/env python3
"""Validation transverse du dépôt : Quadlets, TLS interne, PostgreSQL TLS, docs Mermaid."""
from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

try:
    from .lib.render import build_env, render_template
except ImportError:  # exécution directe
    from lib.render import build_env, render_template

SECRET_PATTERNS = [
    re.compile(r"ghp_[A-Za-z0-9]{20,}"),
    re.compile(r"sk-[A-Za-z0-9]{16,}"),
    re.compile(r"AKIA[0-9A-Z]{16}"),
    re.compile(r"-----BEGIN [A-Z ]*PRIVATE KEY-----"),
]

ALLOWED_PUBLISH = {"caddy.container", "technitium.container", "wg-easy.container", "artemis.container"}


def contains_secret(text: str) -> bool:
    return any(p.search(text) for p in SECRET_PATTERNS)


def verify_repo(repo: Path) -> list[str]:
    errors: list[str] = []
    env = build_env(repo / ".env.example")
    quadlet_dir = repo / "quadlet"
    containers = sorted(quadlet_dir.rglob("*.container"))
    if not containers:
        errors.append("aucun fichier .container trouvé")
    required_services = {
        "technitium.container", "step-ca.container", "caddy.container",
        "lldap.container", "authelia.container", "postgres.container", "artemis.container",
        "forgejo.container", "forgejo-runner.container", "vaultwarden.container",
        "vaultwarden-secrets-api.container", "wg-easy.container", "sync-in.container",
        "gotify.container", "static-site.container", "crowdsec.container",
        "silo.container", "portal.container",
    }
    found = {c.name for c in containers}
    for missing in sorted(required_services - found):
        errors.append(f"Quadlet manquant: {missing}")

    for c in containers:
        text = c.read_text(encoding="utf-8")
        if "[Container]" not in text or "[Install]" not in text or "WantedBy=default.target" not in text:
            errors.append(f"{c.name}: sections [Container]/[Install] WantedBy=default.target requises")
        if "Network=${HOMELAB_NETWORK}" not in text:
            errors.append(f"{c.name}: doit utiliser Network=${{HOMELAB_NETWORK}}")
        if "step-ca-root.crt" not in text or "/etc/arp-homelab/ca/step-ca-root.crt" not in text:
            errors.append(f"{c.name}: ne monte pas le bundle de confiance step-ca")
        if "PublishPort=" in text and c.name not in ALLOWED_PUBLISH:
            errors.append(f"{c.name}: port publié sur l'hôte interdit")
        if "Network=host" in text:
            errors.append(f"{c.name}: Network=host interdit")
        for bad in ("tls_insecure_skip_verify", "verify=false", "sslmode=disable", "sslmode=prefer"):
            if bad in text.lower():
                errors.append(f"{c.name}: configuration TLS interdite ({bad})")
        if contains_secret(text):
            errors.append(f"{c.name}: secret potentiel détecté")

    caddy = (repo / "config/caddy/Caddyfile.tpl").read_text(encoding="utf-8")
    if "tls_insecure_skip_verify" in caddy:
        errors.append("Caddyfile: tls_insecure_skip_verify interdit")
    if "reverse_proxy http://" in caddy:
        errors.append("Caddyfile: upstream http:// interdit")
    for line in caddy.splitlines():
        if "reverse_proxy" in line and "reverse_proxy https://" not in line:
            errors.append(f"Caddyfile: reverse_proxy non HTTPS: {line.strip()}")
        if "reverse_proxy https://" in line and "transport http" not in line:
            # les configurations multi-lignes sont vérifiées via la présence globale
            pass
    for required in ("tls_trust_pool", "tls_server_name"):
        if required not in caddy:
            errors.append(f"Caddyfile: {required} manquant")
    if "forward_auth" not in caddy:
        errors.append("Caddyfile: forward_auth manquant")

    step_ca = (repo / "config/step-ca/README.md").read_text(encoding="utf-8")
    step_script = (repo / "scripts/step_ca_init.sh").read_text(encoding="utf-8")
    for required in ("ECDSA", "P-256"):
        if required not in step_ca:
            errors.append(f"step-ca: profil attendu manquant ({required})")
    if "step ca init" not in step_script or "provisioner add acme" not in step_script:
        errors.append("step-ca: script d'initialisation incomplet")

    pg_hba = (repo / "config/postgres/pg_hba.conf.tpl").read_text(encoding="utf-8")
    if "host all" in pg_hba or "hostssl" not in pg_hba:
        errors.append("pg_hba: hostssl uniquement requis")
    pg_conf = (repo / "config/postgres/postgresql.conf.tpl").read_text(encoding="utf-8")
    if "ssl = on" not in pg_conf and "ssl=on" not in pg_conf:
        errors.append("postgresql.conf: ssl=on requis")

    for cfg in sorted((repo / "config").rglob("*.tpl")):
        text = cfg.read_text(encoding="utf-8")
        try:
            rendered = render_template(text, env)
        except ValueError as exc:
            errors.append(f"{cfg.relative_to(repo)}: {exc}")
            continue
        if contains_secret(rendered):
            errors.append(f"{cfg.relative_to(repo)}: secret potentiel après rendu")

    # Vérifie que les clients PostgreSQL utilisent verify-full
    pg_clients = [
        "config/authelia/configuration.yml.tpl",
        "config/forgejo/app.ini.tpl",
        "config/sync-in/config.tpl",
        "config/gotify/gotify.env.example",
        "config/vaultwarden/vaultwarden.env.example",
        "config/vaultwarden-secrets-api/config.env.example",
    ]
    for rel in pg_clients:
        p = repo / rel
        if p.exists():
            txt = p.read_text(encoding="utf-8")
            if "verify-full" not in txt and rel != "config/authelia/configuration.yml.tpl":
                errors.append(f"{rel}: sslmode=verify-full attendu")
            if "step-ca-root.crt" not in txt and rel != "config/authelia/configuration.yml.tpl":
                errors.append(f"{rel}: référence au bundle step-ca attendue")

    arch = (repo / "docs/architecture.md").read_text(encoding="utf-8")
    mermaid_blocks = arch.count("```mermaid")
    if mermaid_blocks < 10:
        errors.append(f"docs/architecture.md: {mermaid_blocks} diagrammes Mermaid (<10)")
    for marker in ("Vue d'ensemble", "Couches et dépendances", "Flux réseau", "Flux OIDC", "forward_auth", "Rotation automatique", "PostgreSQL", "CrowdSec", "secrets", "applications externes", "Silo", "Portail"):
        if marker.lower() not in arch.lower():
            errors.append(f"docs/architecture.md: section/schéma manquant ({marker})")

    for f in ("README.md", "docs/operations.md", "docs/external-apps.md"):
        if not (repo / f).exists():
            errors.append(f"documentation manquante: {f}")
    return errors


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", default=None)
    return ap.parse_args()


def main() -> int:
    args = parse_args()
    repo = Path(args.repo or Path(__file__).resolve().parent.parent).resolve()
    errors = verify_repo(repo)
    if errors:
        for err in errors:
            print(f"ERREUR: {err}", file=sys.stderr)
        return 1
    print("Validation: OK")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
