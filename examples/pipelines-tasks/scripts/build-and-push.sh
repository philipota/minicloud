#!/usr/bin/env bash
# Standard MiniCloud Pipelines build/push script. It obtains a short-lived
# scoped registry credential from MiniCloud CI policy authorization, builds the
# image from the standardized multi-stage non-root Containerfile, pushes it by
# digest, and emits image/digest outputs.
set -euo pipefail

app_kind="${1:?usage: build-and-push.sh <kind>}"
image="${IMAGE:?IMAGE input required}"
port="${PORT:-8080}"
template_dir="${TEMPLATE_DIR:?TEMPLATE_DIR required}"
workspace="${WORKSPACE:-$(pwd)}"
template="${template_dir}/${app_kind}.Containerfile"
if [ "${app_kind}" = "java" ]; then
  framework="${FRAMEWORK:-spring-boot}"
  template="${template_dir}/java-${framework}.Containerfile"
fi
if [ ! -f "${template}" ]; then
  echo "standard Containerfile introuvable: ${template}" >&2
  exit 1
fi
if [ "${app_kind}" = "static" ]; then
  cp "${template_dir}/Caddyfile" "${workspace}/Caddyfile"
fi

# The OCI image input must stay in the tenant/project namespace.
IFS='/' read -r registry tenant project app <<< "${image}"
if [ -z "${registry:-}" ] || [ -z "${tenant:-}" ] || [ -z "${project:-}" ] || [ -z "${app:-}" ]; then
  echo "image invalide (attendu registry/tenant/project/app): ${image}" >&2
  exit 1
fi
minicloud_url="${MINICLOUD_URL:?MINICLOUD_URL required}"
assertion="${MINICLOUD_OIDC_ASSERTION:-}"
if [ -z "${assertion}" ] && [ -n "${ACTIONS_ID_TOKEN_REQUEST_URL:-}" ] && [ -n "${ACTIONS_ID_TOKEN_REQUEST_TOKEN:-}" ]; then
  assertion="$(curl -fsS -H "Authorization: Bearer ${ACTIONS_ID_TOKEN_REQUEST_TOKEN}" "${ACTIONS_ID_TOKEN_REQUEST_URL}&audience=minicloud-pipelines" | python3 -c 'import json,sys; print(json.load(sys.stdin)["value"])')"
fi
if [ -z "${assertion}" ]; then
  echo "assertion OIDC Forgejo requise" >&2
  exit 1
fi

auth_json="$(curl -fsS -X POST "${minicloud_url%/}/api/v1/tenants/${tenant}/pipelines/ci/authorize"   -H "Authorization: Bearer ${assertion}" -H "Content-Type: application/json"   -d "{\"project\":\"${project}\",\"repository\":\"${GITHUB_REPOSITORY:-}\",\"image\":\"${image}\"}")"
registry_auth="$(printf '%s' "${auth_json}" | python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])')"
authdir="$(mktemp -d)"
chmod 700 "${authdir}"
authfile="${authdir}/config.json"
printf '%s' "${registry_auth}" | podman login --authfile "${authfile}" --username oauth --password-stdin "${registry}"

build_dir="$(mktemp -d)"
trap 'rm -rf "${authdir}" "${build_dir}"' EXIT
cp -a "${workspace}/." "${build_dir}/"
cp "${template}" "${build_dir}/Containerfile"
if [ "${app_kind}" = "static" ] && [ -f "${template_dir}/Caddyfile" ]; then
  cp "${template_dir}/Caddyfile" "${build_dir}/Caddyfile"
fi
podman build --authfile "${authfile}" --build-arg "PORT=${port}" --build-arg "SPA=${SPA:-true}" -f "${build_dir}/Containerfile" -t "${image}:ci-${GITHUB_SHA:-local}" "${build_dir}"
podman push --authfile "${authfile}" "${image}:ci-${GITHUB_SHA:-local}"
digest_ref="$(podman inspect --format '{{index .RepoDigests 0}}' "${image}:ci-${GITHUB_SHA:-local}")"
digest="${digest_ref#*@}"
if [ -z "${digest}" ] || [ "${digest}" = "${digest_ref}" ]; then
  echo "digest introuvable après push" >&2
  exit 1
fi
sha_short="${GITHUB_SHA:-local}"
out_file="${GITHUB_OUTPUT:-/dev/stdout}"
{
  echo "image=${image}"
  echo "digest=${digest}"
  echo "tag=ci-${sha_short}"
  echo "build_task=${MINICLOUD_TASK:-ContainerBuild@1}"
} >> "${out_file}"
