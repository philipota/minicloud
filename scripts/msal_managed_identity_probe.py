#!/usr/bin/env python3
"""Acquire a MiniCloud managed identity token with the real MSAL Python SDK.

Used by the CI end-to-end test: MSAL calls the pod-local IMDS/App Service
endpoint (IDENTITY_ENDPOINT/MSI_ENDPOINT) and prints only the short-lived access
token JSON for the caller to validate. No credential or certificate is read by
this script.
"""
import json
import os
import sys

import msal
import requests


def main() -> int:
    client_id = os.environ.get("MINICLOUD_CLIENT_ID", "").strip()
    if client_id:
        identity = msal.UserAssignedManagedIdentity(client_id=client_id)
    else:
        identity = msal.SystemAssignedManagedIdentity()
    client = msal.ManagedIdentityClient(identity, http_client=requests.Session())
    result = client.acquire_token_for_client(
        resource=os.environ.get("MINICLOUD_RESOURCE", "api://minicloud")
    )
    if not isinstance(result, dict) or not result.get("access_token"):
        print(json.dumps({"error": result if isinstance(result, dict) else str(result)}), file=sys.stderr)
        return 1
    print(json.dumps({
        "access_token": result["access_token"],
        "token_type": result.get("token_type", ""),
        "client_id": result.get("client_id", client_id),
    }))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
