package images

// ToolchainImages are the pinned build/test/docs toolchain images shared by
// Makefile and scripts/ci_local.sh. They are deliberately protected from
// local image garbage collection even when no container is using them.
var ToolchainImages = []string{
	"docker.io/library/golang:1.27.5-bookworm@sha256:d0734662b38262ef9459e5e277c06ecc8764b0e0fe423832aad928f1be565a65",
	"docker.io/library/node:22-bookworm@sha256:43ec2f95b8038531965a53e6f0ac513eaf732ca2e94684e3f68f8720884201a7",
	"docker.io/oven/bun:1@sha256:fd2baacd337bbbb2be8ae279a1bf2e8117ac99ab8dbe1e75c2bf24c01e427f78",
	"docker.io/squidfunk/mkdocs-material:9@sha256:e78e0f6a42f14c1f05a7651659a0cf6b3b66763073b080fddf735da526a4194a",
	"ghcr.io/opentofu/opentofu:1.13.14@sha256:84ac6ae32c38af695f4c11d250118fd0c11814649da59c33d04f1bda5d627d98",
	"docker.io/library/python:3.12-slim@sha256:c0f2c86bffc717a7b42cb53ff6022ff5f51f25f355ef496fca4b06b316e78fcd",
	"docker.io/koalaman/shellcheck:v0.10.0@sha256:0fa384f2a6171aef8aab2999a531c8c8158727d54a8f20157a5c3c51a734d6b2",
	"ghcr.io/j178/prek:latest@sha256:2b69095fa88f249711b373ab6c661f582e6253d74974bbf50fda10f982d75524",
	"docker.io/zricethezav/gitleaks:latest@sha256:b109bc5f8f76a38196a3e413704fc5b9e3c32360bce4e4b603bd6f45b3721dbb",
	"docker.io/semgrep/semgrep:latest@sha256:5884bd496a9a72a5f30c6660970c19ee1925b2ef9df24b677ca579e8e2de6b8f",
	"docker.io/rhysd/actionlint:latest@sha256:9d36088643581e728c969f35141f88139fec77280b2be23c1f66f8e40e1025e7",
	"docker.io/aquasec/trivy:latest@sha256:2549d88efbca87517ad102cbd43e741624b5ecd04cb86fa17798774f5a80844c",
	"ghcr.io/gohugoio/hugo:v0.174.0@sha256:1fc4ed8bcea9bded61894cfa1438c7b726bdcf03fa9202596b2e677a28d7df75",
}

// PinnedReferences returns every platform/toolchain image reference that local
// garbage collection must preserve even when unreferenced by a workload.
func PinnedReferences() []string {
	refs := []string{
		Postgres17, Postgres17Alpine, MariaDB114, Valkey8, Memcached16,
		ActiveMQArtemis2570, MinIO, SyncInServer271, EuroOfficeDocumentserver931,
		Drawio3309, Forgejo13, Forgejo15, ForgejoRunner13, PipelinesAgent,
		WGEasy15, LibreDBStudio250, Caddy210Alpine, Registry3, CorvusGateway1122,
		JitsiWeb, JitsiProsody, JitsiJicofo, JitsiJVB,
		SnikketServerStable, SnikketWebPortalStable, SnikketWebProxyStable,
	}
	refs = append(refs, ToolchainImages...)
	return refs
}
