# Digest-Only Images and Illustrated SVG Diagrams Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Require every container image used by MiniCloud to carry a valid SHA-256 digest and replace the remaining Mermaid concept diagrams by richly illustrated SVG assets.

**Architecture:** Image references are validated centrally by `internal/runtime.ValidateImageRef` and every built-in/default/example reference is pinned as `name:tag@sha256:<64 hex>`. Documentation diagrams become standalone SVG files under `docs/assets/diagrams/` referenced by Markdown pages, matching the existing iconographic SVG style.

**Tech Stack:** Go 1.27, Podman/OCI, MkDocs Material, SVG.

**Spec:** Approved conversation design (2026-12-28): strict digest validation everywhere; five bespoke SVG illustrations for ownership, edge architecture, edge lifecycle, backup/restore, and supply chain.

## Global Constraints

- Open-source images only; keep readable tags with immutable `@sha256:` digests.
- Do not include unrelated `AGENTS.md` or `.opencode/agents/` changes.
- Diagrams must be legible in both light and dark GitHub Pages themes; SVG uses an explicit light canvas and high-contrast colors.
- Run `graphify update .`, `go test ./...`, `go vet ./...`, provider tests/vet, anti-secret scan and `mkdocs build --strict`.

## Review Focus

- User-supplied `container-app` image without digest: rejected at admission/apply with clear error.
- Test-only image strings accidentally left tag-only: fail fast in unit tests.
- External registry mirror for MinIO and corrected Sync-in image name: both pinned by digest and documented.
- SVG paths/labels clipped or unreadable on light/dark backgrounds: visually verified in browser.
- Relative asset paths from both `docs/administration.md` and `docs/supply-chain/images.md`: rendered without missing links.

---

### Task 1: Strict SHA-256 image pinning

**Files:**
- Modify: `internal/runtime/validate.go`, `internal/runtime/validate_test.go`
- Modify: `internal/edge/corvus_runtime.go`, `internal/edge/corvus_test.go`, `internal/bootstrap/bootstrap_test.go`, `internal/edge/manager_test.go`, `internal/cli/system_test.go`
- Modify: `internal/providers/catalog.go`, `internal/providers/dbstudio.go`, `internal/providers/service_metadata.go`, `internal/providers/*_test.go`
- Modify: `internal/database/modes.go`
- Modify: `examples/homelab/platform/variables.tf`, `examples/homelab/platform/terraform.tfvars.example`, `examples/libredb-studio/docker-compose.yml`, `examples/libredb-studio/studio.env.example`
- Modify: docs/administration.md, docs/supply-chain/images.md, docs/usage.md as needed

- [ ] Add failing tests: `ValidateImageRef` accepts tag+digest and rejects tag-only/latest/malformed digest; Corvus default requires digest.
- [ ] Pin all project catalog/managed/example images to resolved multi-arch index digests (MinIO via explicit public mirror, Sync-in via official `syncin/server:2.7.1`).
- [ ] Update test fixtures to use pinned images and add default-image assertions.
- [ ] Run targeted tests, `go test ./...`, provider tests/vet, `go vet ./...`, secret scan.

### Task 2: Illustrated SVG diagrams

**Files:**
- Create: `docs/assets/diagrams/edge-ownership.svg`
- Create: `docs/assets/diagrams/edge-architecture.svg`
- Create: `docs/assets/diagrams/edge-lifecycle.svg`
- Create: `docs/assets/diagrams/edge-backup-restore.svg`
- Create: `docs/assets/diagrams/supply-chain-images.svg`
- Modify: `docs/administration.md`, `docs/supply-chain/images.md`

- [ ] Draw each concept as a standalone SVG illustration with icon symbols, colored zones, mini-illustrations of block contents, arrows and concise French labels.
- [ ] Replace the five Mermaid blocks with Markdown image references.
- [ ] Run `mkdocs build --strict`, visually verify all diagrams in light and dark themes in the browser, check no console errors.
- [ ] Commit and push to PR #12.
