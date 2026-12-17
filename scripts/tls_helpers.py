#!/usr/bin/env python3
"""Utilitaires TLS : chemins du bundle de confiance step-ca et contrôles anti-régression."""
from __future__ import annotations

TRUST_BUNDLE_CONTAINER_PATH = "/etc/arp-homelab/ca/step-ca-root.crt"
TRUST_BUNDLE_HOST_PATH = "~/.config/arp-homelab/ca/step-ca-root.crt"
FORBIDDEN_TLS_PATTERNS = [
    "tls_insecure_skip_verify",
    "reverse_proxy http://",
    "sslmode=disable",
    "sslmode=prefer",
    "sslmode=require",
    "verify=false",
]


def is_insecure_config(text: str) -> bool:
    lowered = text.lower()
    return any(pattern in lowered for pattern in FORBIDDEN_TLS_PATTERNS)


def upstream_is_https(route_line: str) -> bool:
    return "reverse_proxy https://" in route_line
