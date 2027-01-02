"""MiniCloud runtime helpers: serviceConnectors and MSI token acquisition (stdlib only)."""
from __future__ import annotations

import json
import os
import urllib.parse
import urllib.request

CONNECTORS_FILE = os.environ.get("MINICLOUD_SERVICE_CONNECTORS_FILE", "/run/minicloud/service-connectors.json")


def service_connectors() -> dict:
    try:
        with open(CONNECTORS_FILE, "r", encoding="utf-8") as handle:
            return json.load(handle)
    except FileNotFoundError:
        return {}


def service_connector(name: str) -> dict | None:
    return service_connectors().get(name)


def msi_credential(resource: str) -> dict:
    endpoint = os.environ.get("IDENTITY_ENDPOINT") or os.environ.get("MSI_ENDPOINT", "")
    header = os.environ.get("IDENTITY_HEADER") or os.environ.get("MSI_SECRET", "")
    if not endpoint or not header:
        raise RuntimeError("MSI endpoint absent")
    query = urllib.parse.urlencode({"resource": resource, "api-version": "2019-08-01"})
    sep = "&" if "?" in endpoint else "?"
    req = urllib.request.Request(f"{endpoint}{sep}{query}", headers={"Secret": header, "Metadata": "true"})
    with urllib.request.urlopen(req, timeout=10) as response:
        return json.loads(response.read().decode("utf-8"))
