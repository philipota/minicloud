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
context="${CONTEXT:-.}"
containerfile="${CONTAINERFILE:-Containerfile}"
build_tag="${TAG:-ci-${GITHUB_SHA:-local}}"
case "${containerfile}" in
  /*|*..*) echo "containerfile invalide: ${containerfile}" >&2; exit 1 ;;
esac
case "${context}" in
  /*|*..*) echo "contexte de build invalide: ${context}" >&2; exit 1 ;;
esac
template="${template_dir}/${app_kind}.Containerfile"
if [ "${app_kind}" = "java" ]; then
  framework="${FRAMEWORK:-spring-boot}"
  template="${template_dir}/java-${framework}.Containerfile"
fi
if [ "${app_kind}" = "kotlin" ]; then
  framework="${FRAMEWORK:-ktor}"
  template="${template_dir}/kotlin-${framework}.Containerfile"
fi
if [ "${app_kind}" = "static" ] && [ -f "${workspace}/hugo.toml" ]; then
  template="${template_dir}/static-hugo.Containerfile"
fi
if [ "${app_kind}" != "oci" ] && [ ! -f "${template}" ]; then
  echo "standard Containerfile introuvable: ${template}" >&2
  exit 1
fi
if [ "${app_kind}" = "static" ]; then
  cp "${template_dir}/Caddyfile" "${workspace}/Caddyfile"
fi
if [ "${app_kind}" = "python" ]; then
  export APP_MODULE="${APP_MODULE:-app:app}"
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
  assertion="$(curl -fsS --http1.1 --retry 5 --retry-delay 1 --retry-all-errors -H "Authorization: Bearer ${ACTIONS_ID_TOKEN_REQUEST_TOKEN}" "${ACTIONS_ID_TOKEN_REQUEST_URL}&audience=minicloud-pipelines" | python3 -c 'import json,sys; print(json.load(sys.stdin)["value"])')"
fi
if [ -z "${assertion}" ]; then
  echo "assertion OIDC Forgejo requise" >&2
  exit 1
fi

auth_file="$(mktemp)"
http_code="$(curl -sS --http1.1 --retry 5 --retry-delay 1 --retry-all-errors -o "${auth_file}" -w '%{http_code}' -X POST "${minicloud_url%/}/api/v1/tenants/${tenant}/pipelines/ci/authorize"   -H "Authorization: Bearer ${assertion}" -H "Content-Type: application/json"   -d "{\"project\":\"${project}\",\"repository\":\"${GITHUB_REPOSITORY:-}\",\"image\":\"${image}\"}")"
if [ "${http_code}" != "200" ]; then
  echo "autorisation CI refusée (HTTP ${http_code}): $(cat "${auth_file}")" >&2
  rm -f "${auth_file}"
  exit 1
fi
auth_json="$(cat "${auth_file}")"
rm -f "${auth_file}"
registry_auth="$(printf '%s' "${auth_json}" | python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])')"
authdir="$(mktemp -d)"
chmod 700 "${authdir}"
authfile="${authdir}/config.json"
# Use the short-lived CI registry JWT directly as the OCI basic credential;
# MiniCloud exchanges it at the standard distribution token realm.
python3 - "$authfile" "$registry" "$registry_auth" <<'PYAUTH'
import base64, json, sys
path, registry, value = sys.argv[1:4]
with open(path, "w", encoding="utf-8") as handle:
    json.dump({"auths": {registry: {"auth": base64.b64encode(("ci:" + value).encode()).decode()}}}, handle)
PYAUTH
chmod 600 "${authfile}"

build_dir="$(mktemp -d)"
trap 'rm -rf "${authdir}" "${build_dir}"' EXIT
cp -a "${workspace}/." "${build_dir}/"
if [ "${app_kind}" = "oci" ]; then
  dockerfile="${build_dir}/${containerfile}"
  build_context="${build_dir}/${context}"
  if [ ! -f "${dockerfile}" ]; then
    echo "Containerfile introuvable: ${containerfile}" >&2
    exit 1
  fi
else
  dockerfile="${build_dir}/Containerfile"
  cp "${template}" "${dockerfile}"
  build_context="${build_dir}"
  if [ "${app_kind}" = "static" ] && [ -f "${template_dir}/Caddyfile" ]; then
    cp "${template_dir}/Caddyfile" "${build_dir}/Caddyfile"
  fi
fi
podman build --network host --authfile "${authfile}" --build-arg "PORT=${port}" --build-arg "SPA=${SPA:-true}" --build-arg "APP_MODULE=${APP_MODULE:-app:app}" -f "${dockerfile}" -t "${image}:${build_tag}" "${build_context}"
podman push --authfile "${authfile}" --digestfile "${build_dir}/pushed-digest" "${image}:${build_tag}"
digest="$(tr -d '[:space:]' < "${build_dir}/pushed-digest")"
if [ -z "${digest}" ]; then
  echo "digest introuvable après push" >&2
  exit 1
fi
out_file="${GITHUB_OUTPUT:-/dev/stdout}"
{
  echo "image=${image}"
  echo "digest=${digest}"
  echo "tag=${build_tag}"
  echo "build_task=${MINICLOUD_TASK:-ContainerBuild@1}"
} >> "${out_file}"
