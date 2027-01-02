#!/usr/bin/env bash
# CI locale MiniCloud (produit Go + portail SvelteKit + provider OpenTofu).
# Toutes les toolchains sont exécutées depuis des images OCI épinglées.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# shellcheck source=scripts/oci-toolchains.env
source "$ROOT/scripts/oci-toolchains.env"

ENGINE="${CONTAINER_ENGINE:-podman}"
if [ ! -f go.mod ]; then
  echo "ERREUR: go.mod absent à la racine du dépôt MiniCloud" >&2
  exit 1
fi
if ! command -v "$ENGINE" >/dev/null 2>&1; then
  echo "ERREUR: $ENGINE requis pour exécuter les toolchains OCI" >&2
  exit 1
fi

if [ "$ENGINE" = "podman" ]; then
  USER_FLAGS=(--userns=keep-id --user "$(id -u):$(id -g)")
  LABEL_RW=":Z"
  LABEL_RO=":ro,Z"
else
  USER_FLAGS=(--user "$(id -u):$(id -g)")
  LABEL_RW=""
  LABEL_RO=":ro"
fi
GO_CACHE_ROOT="${GO_CACHE_ROOT:-$HOME/.cache/minicloud}"
mkdir -p "$GO_CACHE_ROOT/go-mod" "$GO_CACHE_ROOT/go-build" "$GO_CACHE_ROOT/test-bin" dist/bin
./scripts/test-podman-stub.sh "$GO_CACHE_ROOT/test-bin"

cleanup_build_artifacts() {
  local rc=$?
  trap - EXIT
  ./scripts/purge-build.sh >/dev/null 2>&1 || true
  exit "$rc"
}
trap cleanup_build_artifacts EXIT

container() { "$ENGINE" run --rm "${USER_FLAGS[@]}" "$@"; }

go_container() {
  local workdir="$1"
  shift
  container --network host \
    -v "$ROOT:/work$LABEL_RW" \
    -v "$GO_CACHE_ROOT/go-mod:/gomodcache$LABEL_RW" \
    -v "$GO_CACHE_ROOT/go-build:/gocache$LABEL_RW" \
    -v "$GO_CACHE_ROOT/test-bin:/opt/testbin$LABEL_RO" \
    -w "$workdir" -e HOME=/tmp -e GOMODCACHE=/gomodcache -e GOCACHE=/gocache \
    -e PATH=/opt/testbin:/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
    "$GO_IMAGE" "$@"
}

portal_container() {
  container --network host \
    -v "$ROOT:/work$LABEL_RW" -w /work/portal \
    -e HOME=/tmp -e npm_config_cache=/tmp/npm-cache -e CI=1 \
    "$NODE_IMAGE" "$@"
}

python_container() {
  local workdir="$1"
  shift
  container --network host \
    -v "$ROOT:/work$LABEL_RW" -w "$workdir" -e HOME=/tmp \
    "$PYTHON_IMAGE" "$@"
}

echo "== syntaxe shell =="
bash -n scripts/scan-secrets.sh scripts/ci_local.sh scripts/run-prek.sh scripts/test-podman-stub.sh

echo "== shellcheck (image OCI) =="
container -v "$ROOT:/mnt$LABEL_RO" -w /mnt \
  "$SHELLCHECK_IMAGE" --severity=error scripts/scan-secrets.sh scripts/ci_local.sh scripts/run-prek.sh scripts/test-podman-stub.sh

echo "== scan anti-secrets =="
./scripts/scan-secrets.sh .

echo "== toolchain Bun/Elysia (image OCI Bun épinglée) =="
container -v "$ROOT:/work$LABEL_RW" -w /work -e HOME=/tmp \
  "$BUN_IMAGE" sh -c 'bun --version && bun build /work/examples/pipelines-tasks/helpers/node/minicloud.mjs --target=bun --outfile=/tmp/minicloud-bun-helper.mjs && test -s /tmp/minicloud-bun-helper.mjs'

echo "== documentation (image OCI MkDocs Material) =="
container -v "$ROOT:/work$LABEL_RW" -w /work -e HOME=/tmp \
  "$MKDOCS_IMAGE" build --strict >/dev/null

echo "== portail SvelteKit (image OCI Node épinglée) =="
portal_container sh -c 'npm ci --no-audit --no-fund >/dev/null && npm run check && npm run build && npm test' >/tmp/minicloud-portal-ci.log 2>&1 || {
  tail -80 /tmp/minicloud-portal-ci.log
  exit 1
}
tail -8 /tmp/minicloud-portal-ci.log

echo "== tests et vet Go (image OCI Go) =="
go_container /work go test ./internal/integration -run 'Conformance|AdminSurface'
go_container /work go test ./...
go_container /work go vet ./...

echo "== test E2E MSAL Python (images OCI Go + Python) =="
go_container /work sh -c 'CGO_ENABLED=0 go test -c -o /work/dist/bin/server.test ./internal/server'
python_container /work/internal/server sh -c 'python3 -m pip install --quiet --disable-pip-version-check -r /work/requirements-msal.txt && MINICLOUD_REQUIRE_MSAL=1 MINICLOUD_TEST_PYTHON=python3 /work/dist/bin/server.test -test.run TestMSALPythonManagedIdentityEndToEnd'

echo "== tests et vet Go (provider OpenTofu, image OCI Go) =="
go_container /work/provider-opentofu sh -c 'go test ./... && go vet ./...'

echo "== hooks prek (images OCI prek + Go) =="
./scripts/run-prek.sh run --all-files --stage pre-commit

echo "== exemple OpenTofu (image OCI OpenTofu) =="
for example_dir in examples/homelab/bootstrap examples/homelab/platform; do
  if [ -d "$example_dir" ]; then
    container -v "$ROOT:/work$LABEL_RW" -w /work -e HOME=/tmp \
      "$OPENTOFU_IMAGE" -chdir="$example_dir" fmt -check -diff
  fi
done

echo "CI locale: OK"
