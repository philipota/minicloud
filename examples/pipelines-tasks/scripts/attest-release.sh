#!/usr/bin/env bash
# Obtains a signed MiniCloud release.json attestation for the pushed digest.
set -euo pipefail
image="${IMAGE:?IMAGE required}"
digest="${DIGEST:?DIGEST required}"
tag="${RELEASE_TAG:?RELEASE_TAG required (v*)}"
version="${RELEASE_VERSION:-${tag#v}}"
IFS='/' read -r registry tenant project app <<< "${image}"
minicloud_url="${MINICLOUD_URL:?MINICLOUD_URL required}"
assertion="${MINICLOUD_OIDC_ASSERTION:-}"
if [ -z "${assertion}" ] && [ -n "${ACTIONS_ID_TOKEN_REQUEST_URL:-}" ] && [ -n "${ACTIONS_ID_TOKEN_REQUEST_TOKEN:-}" ]; then
  assertion="$(curl -fsS -H "Authorization: Bearer ${ACTIONS_ID_TOKEN_REQUEST_TOKEN}" "${ACTIONS_ID_TOKEN_REQUEST_URL}&audience=minicloud-pipelines" | python3 -c 'import json,sys; print(json.load(sys.stdin)["value"])')"
fi
if [ -z "${assertion}" ]; then
  echo "assertion OIDC Forgejo requise" >&2
  exit 1
fi
response="$(curl -fsS -X POST "${minicloud_url%/}/api/v1/tenants/${tenant}/pipelines/ci/attest"   -H "Authorization: Bearer ${assertion}" -H "Content-Type: application/json"   -d "{\"project\":\"${project}\",\"repository\":\"${GITHUB_REPOSITORY:-}\",\"image\":\"${image}\",\"version\":\"${version}\",\"tag\":\"${tag}\",\"digest\":\"${digest}\"}")"
printf '%s' "${response}" | python3 -c 'import json,sys; d=json.load(sys.stdin); open("release.json","w").write(d["releaseJson"])'
out_file="${GITHUB_OUTPUT:-/dev/stdout}"
{
  echo "release_json=release.json"
  echo "release_tag=${tag}"
  echo "release_version=${version}"
} >> "${out_file}"
