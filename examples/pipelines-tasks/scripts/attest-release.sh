#!/usr/bin/env bash
# Obtains a signed MiniCloud release.json attestation for the pushed digest and
# publishes it as an asset of the stable Forgejo release for the pushed tag.
set -euo pipefail
image="${IMAGE:?IMAGE required}"
digest="${DIGEST:?DIGEST required}"
tag="${RELEASE_TAG:?RELEASE_TAG required (v*)}"
version="${RELEASE_VERSION:-${tag#v}}"
IFS='/' read -r registry tenant project app <<< "${image}"
minicloud_url="${MINICLOUD_URL:?MINICLOUD_URL required}"
assertion="${MINICLOUD_OIDC_ASSERTION:-}"
if [ -z "${assertion}" ] && [ -n "${ACTIONS_ID_TOKEN_REQUEST_URL:-}" ] && [ -n "${ACTIONS_ID_TOKEN_REQUEST_TOKEN:-}" ]; then
  assertion="$(curl -fsS --http1.1 --retry 5 --retry-delay 1 --retry-all-errors -H "Authorization: Bearer ${ACTIONS_ID_TOKEN_REQUEST_TOKEN}" "${ACTIONS_ID_TOKEN_REQUEST_URL}&audience=minicloud-pipelines" | python3 -c 'import json,sys; print(json.load(sys.stdin)["value"])')"
fi
if [ -z "${assertion}" ]; then
  echo "assertion OIDC Forgejo requise" >&2
  exit 1
fi
attest_file="$(mktemp)"
http_code="$(curl -sS --http1.1 --retry 5 --retry-delay 1 --retry-all-errors -o "${attest_file}" -w '%{http_code}' -X POST "${minicloud_url%/}/api/v1/tenants/${tenant}/pipelines/ci/attest"   -H "Authorization: Bearer ${assertion}" -H "Content-Type: application/json"   -d "{\"project\":\"${project}\",\"repository\":\"${GITHUB_REPOSITORY:-}\",\"image\":\"${image}\",\"version\":\"${version}\",\"tag\":\"${tag}\",\"digest\":\"${digest}\"}")"
if [ "${http_code}" != "200" ]; then
  echo "attestation CI refusée (HTTP ${http_code}): $(cat "${attest_file}")" >&2
  rm -f "${attest_file}"
  exit 1
fi
response="$(cat "${attest_file}")"
rm -f "${attest_file}"
printf '%s' "${response}" | python3 -c 'import json,sys; d=json.load(sys.stdin); open("release.json","w").write(d["releaseJson"])'

# Publish the attested release.json asset on the Forgejo stable release so the
# workload release resolver can deploy this exact tag/digest.
forgejo_url="${FORGEJO_SERVER_URL:-${GITHUB_SERVER_URL:-}}"
forgejo_token="${FORGEJO_TOKEN:-${GITHUB_TOKEN:-}}"
repo="${GITHUB_REPOSITORY:-}"
if [ -n "${forgejo_url}" ] && [ -n "${forgejo_token}" ] && [ -n "${repo}" ]; then
  api="${forgejo_url%/}/api/v1/repos/${repo}"
  releases_file="$(mktemp)"
  status="$(curl -sS --http1.1 -o "${releases_file}" -w '%{http_code}' -H "Authorization: token ${forgejo_token}" "${api}/releases/tags/${tag}")"
  release_id="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("id", ""))' "${releases_file}" 2>/dev/null || true)"
  if [ "${status}" = "404" ] || [ -z "${release_id}" ]; then
    create_file="$(mktemp)"
    payload="$(python3 -c 'import json,sys; print(json.dumps({"tag_name":sys.argv[1],"name":sys.argv[1],"body":"MiniCloud Pipelines attested release "+sys.argv[1],"draft":False,"prerelease":False}))' "${tag}")"
    curl -fsS --http1.1 -o "${create_file}" -X POST -H "Authorization: token ${forgejo_token}" -H 'Content-Type: application/json'     -d "${payload}" "${api}/releases"
    release_id="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["id"])' "${create_file}")"
    rm -f "${create_file}"
  else
    # Replace an existing release.json asset for idempotent re-runs.
    asset_ids="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(" ".join(str(a["id"]) for a in d.get("assets",[]) if a.get("name")=="release.json"))' "${releases_file}")"
    for asset_id in ${asset_ids}; do
      curl -fsS --http1.1 -X DELETE -H "Authorization: token ${forgejo_token}" "${api}/releases/${release_id}/assets/${asset_id}" >/dev/null
    done
  fi
  rm -f "${releases_file}"
  curl -fsS --http1.1 -X POST -H "Authorization: token ${forgejo_token}"     -F "attachment=@release.json" "${api}/releases/${release_id}/assets?name=release.json" >/dev/null
else
  echo "publication release Forgejo ignorée (FORGEJO_TOKEN/REPOSITORY absents)" >&2
fi

out_file="${GITHUB_OUTPUT:-/dev/stdout}"
{
  echo "release_json=release.json"
  echo "release_tag=${tag}"
  echo "release_version=${version}"
} >> "${out_file}"
