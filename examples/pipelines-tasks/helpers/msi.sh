#!/usr/bin/env bash
# Minimal MSI token helper for workloads using the standard runtime variables.
# Usage: msi.sh <resource-uri>   e.g. https://vault.azure.net
set -euo pipefail
resource="${1:?resource URI required}"
endpoint="${IDENTITY_ENDPOINT:-${MSI_ENDPOINT:-}}"
secret="${IDENTITY_HEADER:-${MSI_SECRET:-}}"
if [ -z "${endpoint}" ] || [ -z "${secret}" ]; then
  echo "MSI_ENDPOINT/IDENTITY_ENDPOINT absent" >&2
  exit 1
fi
curl -fsS -H "Secret: ${secret}" -H "Metadata: true" --get --data-urlencode "resource=${resource}" --data-urlencode "api-version=2019-08-01" "${endpoint}"
