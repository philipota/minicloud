"""Minimal MiniCloud Managed Identity example.

The pod runs with the MiniCloud MSI sidecar. The application never receives a
certificate or a long-lived credential. MSAL calls the local sidecar through
IDENTITY_ENDPOINT/MSI_ENDPOINT and gets a short-lived token.

Run inside a MiniCloud Container App with a managed identity attached.
"""

from __future__ import annotations

import json
import os
import ssl
import urllib.request

import msal
import requests


def main() -> None:
    client_id = os.environ.get("MINICLOUD_CLIENT_ID")
    if client_id:
        identity = msal.UserAssignedManagedIdentity(client_id=client_id)
    else:
        identity = msal.SystemAssignedManagedIdentity()
    client = msal.ManagedIdentityClient(identity, http_client=requests.Session())
    access = client.acquire_token_for_client(
        resource=os.environ.get("MINICLOUD_RESOURCE", "api://minicloud")
    )

    api_base = os.environ.get("MINICLOUD_URL", "https://cloud.example").rstrip("/")
    request = urllib.request.Request(
        api_base + "/api/v1/platform/services",
        headers={"Authorization": "Bearer " + access["access_token"]},
    )
    ca_bundle = os.environ.get(
        "REQUESTS_CA_BUNDLE", "/etc/minicloud/ca/trust-bundle.pem"
    )
    context = ssl.create_default_context(cafile=ca_bundle)
    with urllib.request.urlopen(request, context=context, timeout=10) as response:
        payload = json.load(response)
        print(json.dumps({"services": len(payload.get("items", []))}))

    # When the database credential lease endpoint is available, use the
    # short-lived token to request a lease instead of storing a password.
    # The returned secret is passed only to the TLS MariaDB connection.
    if os.environ.get("MINICLOUD_DB_DSN"):
        print("MariaDB DSN configured; connect with TLS verification enabled.")


if __name__ == "__main__":
    main()
