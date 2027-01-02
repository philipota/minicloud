PODMAN ?= podman
GRAPHIFY ?= graphify
SHELL := /bin/bash

include scripts/oci-toolchains.env

# All build/test toolchains run from pinned OCI images (rootless Podman).
# No host Go/Node/npm/Python/MkDocs/OpenTofu/prek installation is required.
CONTAINER_USER := --user "$(shell id -u):$(shell id -g)"
CACHE_ROOT ?= $(HOME)/.cache/minicloud
GO_CACHE_FLAGS = -v "$(CACHE_ROOT)/go-mod:/gomodcache:Z" -v "$(CACHE_ROOT)/go-build:/gocache:Z"
GO_ENV = -e HOME=/tmp -e GOMODCACHE=/gomodcache -e GOCACHE=/gocache -e PATH=/opt/testbin:/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
TEST_PODMAN_STUB = ./scripts/test-podman-stub.sh "$(CACHE_ROOT)/test-bin"
GO_CONTAINER = mkdir -p "$(CACHE_ROOT)/go-mod" "$(CACHE_ROOT)/go-build" && $(TEST_PODMAN_STUB) && $(PODMAN) run --rm --userns=keep-id $(CONTAINER_USER) --network host -v "$(CURDIR):/work:Z" $(GO_CACHE_FLAGS) -v "$(CACHE_ROOT)/test-bin:/opt/testbin:ro,Z" -w /work $(GO_ENV) $(GO_IMAGE)
GO_PROVIDER_CONTAINER = mkdir -p "$(CACHE_ROOT)/go-mod" "$(CACHE_ROOT)/go-build" && $(PODMAN) run --rm --userns=keep-id $(CONTAINER_USER) --network host -v "$(CURDIR):/work:Z" $(GO_CACHE_FLAGS) -w /work/provider-opentofu $(GO_ENV) $(GO_IMAGE)
PORTAL_CONTAINER = $(PODMAN) run --rm --userns=keep-id $(CONTAINER_USER) --network host -v "$(CURDIR):/work:Z" -w /work/portal -e HOME=/tmp -e npm_config_cache=/tmp/npm-cache -e CI=1 $(NODE_IMAGE)
BUN_CONTAINER = $(PODMAN) run --rm --userns=keep-id $(CONTAINER_USER) -v "$(CURDIR):/work:Z" -w /work -e HOME=/tmp $(BUN_IMAGE)
DOCS_CONTAINER = $(PODMAN) run --rm --userns=keep-id $(CONTAINER_USER) -v "$(CURDIR):/work:Z" -w /work -e HOME=/tmp $(MKDOCS_IMAGE)
OPENTOFU_CONTAINER = $(PODMAN) run --rm --userns=keep-id $(CONTAINER_USER) -v "$(CURDIR):/work:Z" -w /work -e HOME=/tmp $(OPENTOFU_IMAGE)
SHELLCHECK_CONTAINER = $(PODMAN) run --rm --userns=keep-id $(CONTAINER_USER) -v "$(CURDIR):/mnt:ro,Z" -w /mnt $(SHELLCHECK_IMAGE)

.PHONY: help build test vet provider-test portal-install portal-check portal-build portal-test bun-smoke docs-build docs-serve release-build purge ci scan hooks prek-run graphify-update example-format example-validate

help:
	@echo "MiniCloud — commandes (toolchains OCI épinglées via Podman) :"
	@echo "  make build            compile les binaires dans dist/bin et /tmp"
	@echo "  make test             tests Go MiniCloud (image Go OCI)"
	@echo "  make vet              go vet MiniCloud (image Go OCI)"
	@echo "  make provider-test    tests + vet du provider OpenTofu (image Go OCI)"
	@echo "  make portal-install   installe les dépendances du portail (image Node OCI)"
	@echo "  make portal-check     vérifie les types Svelte/TypeScript (image Node OCI)"
	@echo "  make portal-build     construit le portail embarqué (image Node OCI)"
	@echo "  make portal-test      exécute les tests portail (image Node OCI)"
	@echo "  make bun-smoke        vérifie le toolchain Bun/Elysia (image Bun OCI)"
	@echo "  make docs-build       construit le site MkDocs strict (image Material OCI)"
	@echo "  make docs-serve       sert le site MkDocs en local (image Material OCI)"
	@echo "  make release-build    construit une archive release (image Go OCI)"
	@echo "  make purge            purge toujours les artefacts de build et images orphelines"
	@echo "  make ci               CI locale complète"
	@echo "  make scan             scan anti-secrets local"
	@echo "  make hooks            installe les hooks git appelant Podman"
	@echo "  make prek-run         lance les hooks prek rapides (image prek OCI)"
	@echo "  make graphify-update  met à jour le graphe de code"
	@echo "  make example-format   vérifie le format examples/homelab (image OpenTofu OCI)"
	@echo "  make example-validate valide examples/homelab (image OpenTofu OCI)"

build:
	mkdir -p dist/bin
	$(GO_CONTAINER) sh -c 'go build -o /work/dist/bin/minicloudctl ./cmd/minicloudctl && go build -o /work/dist/bin/minicloudd ./cmd/minicloudd && go build -o /work/dist/bin/minicloud-sidecar ./cmd/minicloud-sidecar'
	cp dist/bin/minicloudctl /tmp/minicloudctl
	cp dist/bin/minicloudd /tmp/minicloudd
	cp dist/bin/minicloud-sidecar /tmp/minicloud-sidecar
	./scripts/purge-build.sh

test:
	$(GO_CONTAINER) go test ./...

vet:
	$(GO_CONTAINER) go vet ./...

provider-test:
	$(GO_PROVIDER_CONTAINER) sh -c 'go test ./... && go vet ./...'

portal-install:
	$(PORTAL_CONTAINER) npm ci --no-audit --no-fund

portal-check:
	$(PORTAL_CONTAINER) npm run check

portal-build:
	$(PORTAL_CONTAINER) npm run build

portal-test:
	$(PORTAL_CONTAINER) npm test

bun-smoke:
	$(BUN_CONTAINER) sh -c 'bun --version && bun build /work/examples/pipelines-tasks/helpers/node/minicloud.mjs --target=bun --outfile=/tmp/minicloud-bun-helper.mjs && test -s /tmp/minicloud-bun-helper.mjs' 

docs-build:
	$(DOCS_CONTAINER) build --strict

docs-serve:
	$(DOCS_CONTAINER) serve --dev-addr 0.0.0.0:8000

VERSION ?= 0.8.6
GOOS ?= linux
GOARCH ?= amd64
release-build: portal-install portal-build
	mkdir -p dist
	$(GO_CONTAINER) sh -c 'go build -o /tmp/minicloudctl ./cmd/minicloudctl && /tmp/minicloudctl release build --version "$(VERSION)" --output /work/dist --source-dir /work --os $(GOOS) --arch $(GOARCH)'
	./scripts/purge-build.sh --keep-release "$(VERSION)"

purge:
	./scripts/purge-build.sh

scan:
	./scripts/scan-secrets.sh .

ci:
	./scripts/ci_local.sh

hooks:
	mkdir -p .git/hooks
	printf '%s\n' '#!/bin/sh' 'exec make -C "$$(git rev-parse --show-toplevel)" prek-run' > .git/hooks/pre-commit
	printf '%s\n' '#!/bin/sh' 'exec make -C "$$(git rev-parse --show-toplevel)" ci' > .git/hooks/pre-push
	chmod +x .git/hooks/pre-commit .git/hooks/pre-push
	@echo "Hooks installés : ils exécutent prek/CI via les images OCI Podman."

prek-run:
	./scripts/run-prek.sh run --all-files --stage pre-commit

graphify-update:
	$(GRAPHIFY) update .

example-format:
	@for dir in examples/homelab/bootstrap examples/homelab/platform; do \
		if [ -d "$$dir" ]; then $(OPENTOFU_CONTAINER) -chdir="$$dir" fmt -check -diff || exit 1; fi; \
	done

example-validate:
	@for dir in examples/homelab/bootstrap examples/homelab/platform; do \
		if [ -d "$$dir" ]; then $(OPENTOFU_CONTAINER) -chdir="$$dir" fmt -check -diff && $(OPENTOFU_CONTAINER) -chdir="$$dir" validate || exit 1; fi; \
	done
