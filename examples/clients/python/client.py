#!/usr/bin/env python3
"""MiniCloud API client example (Python standard library only).

Required environment variables:
  MINICLOUD_CLIENT_ID, MINICLOUD_CLIENT_SECRET
Optional:
  MINICLOUD_URL (default http://127.0.0.1:8443), MINICLOUD_TENANT (default acme)
"""

from __future__ import annotations

import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request
from typing import Any


def request_json(
    method: str,
    url: str,
    token: str | None = None,
    body: dict[str, Any] | None = None,
) -> Any:
    data = None
    headers = {"Accept": "application/json"}
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = f"Bearer {token}"
    request = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            raw = response.read().decode("utf-8")
            return json.loads(raw) if raw else None
    except urllib.error.HTTPError as exc:
        detail = exc.read().decode("utf-8", errors="replace").strip()
        raise RuntimeError(f"HTTP {exc.code}: {detail}") from exc


def main() -> int:
    base_url = os.environ.get("MINICLOUD_URL", "http://127.0.0.1:8443").rstrip("/")
    tenant = os.environ.get("MINICLOUD_TENANT", "acme")
    client_id = os.environ.get("MINICLOUD_CLIENT_ID", "").strip()
    clientSecret = os.environ.get("MINICLOUD_CLIENT_SECRET", "").strip()
    if not client_id or not clientSecret:
        print("MINICLOUD_CLIENT_ID et MINICLOUD_CLIENT_SECRET sont requis", file=sys.stderr)
        return 2

    authJson = request_json(
        "POST",
        f"{base_url}/api/v1/auth/token",
        body={"clientId": client_id, "clientSecret": clientSecret},
    )
    bearer = authJson.get("access_token") if isinstance(authJson, dict) else None
    if not bearer:
        print("réponse d'authentification sans access_token", file=sys.stderr)
        return 1

    me = request_json("GET", f"{base_url}/api/v1/me", token=bearer)
    tenant_path = urllib.parse.quote(tenant, safe="")
    projects = request_json(
        "GET", f"{base_url}/api/v1/tenants/{tenant_path}/projects", token=bearer
    )
    catalog = request_json("GET", f"{base_url}/api/v1/catalog", token=bearer)

    summary = {
        "principal": {
            "uid": me.get("uid", ""),
            "kind": me.get("kind", ""),
            "tenantUid": me.get("tenantUid", ""),
            "name": me.get("name", ""),
        },
        "projects": [item.get("name", "") for item in projects.get("items", [])],
        "catalogCount": len(catalog.get("items", [])),
    }
    print(json.dumps(summary, indent=2, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except RuntimeError as error:
        print(f"Erreur MiniCloud: {error}", file=sys.stderr)
        raise SystemExit(1)
