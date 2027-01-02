GO ?= go
PODMAN ?= podman
PREK ?= prek
GRAPHIFY ?= graphify
SHELL := /bin/bash

# Toolchains are executed from pinned OCI images so host Node/npm/mkdocs
# installations are never required (rootless Podman compatible).
PORTAL_NODE_IMAGE ?= docker.io/library/node:22-bookworm@sha256:43ec2f95b8038531965a53e6f0ac513eaf732ca2e94684e3f68f8720884201a7
MKDOCS_IMAGE ?= docker.io/squidfunk/mkdocs-material:9@sha256:e78e0f6a42f14c1f05a7651659a0cf6b3b66763073b080fddf735da526a4194a
CONTAINER_USER := --user "$(shell id -u):$(shell id -g)"
PORTAL_CONTAINER = $(PODMAN) run --rm --userns=keep-id $(CONTAINER_USER) --network host -v "$(CURDIR):/work:Z" -w /work/portal -e HOME=/tmp -e npm_config_cache=/tmp/npm-cache -e CI=1 $(PORTAL_NODE_IMAGE)
DOCS_CONTAINER = $(PODMAN) run --rm --userns=keep-id $(CONTAINER_USER) -v "$(CURDIR):/work:Z" -w /work -e HOME=/tmp $(MKDOCS_IMAGE)

.PHONY: help build test vet provider-test portal-install portal-check portal-build portal-test docs-build docs-serve ci scan hooks prek-run graphify-update example-format example-validate

help:
	@echo "MiniCloud — commandes :"
	@echo "  make build            compile les binaires /tmp/minicloudctl, /tmp/minicloudd, /tmp/minicloud-sidecar"
	@echo "  make test             tests Go MiniCloud"
	@echo "  make vet              go vet MiniCloud"
	@echo "  make provider-test    tests + vet du provider OpenTofu"
	@echo "  make portal-install   installe les dépendances du portail via l'image OCI Node épinglée"
	@echo "  make portal-check     vérifie les types Svelte/TypeScript via l'image OCI Node"
	@echo "  make portal-build     construit le portail embarqué via l'image OCI Node"
	@echo "  make portal-test      exécute les tests portail via l'image OCI Node"
	@echo "  make docs-build       construit le site MkDocs (strict) via l'image OCI Material"
	@echo "  make docs-serve       sert le site MkDocs en local via l'image OCI Material"
	@echo "  make ci               CI locale complète"
	@echo "  make scan             scan anti-secrets local"
	@echo "  make hooks            active les hooks prek (pre-commit + pre-push)"
	@echo "  make prek-run         lance les hooks prek rapides"
	@echo "  make graphify-update  met à jour le graphe de code"
	@echo "  make example-format   vérifie le format de examples/homelab"
	@echo "  make example-validate valide examples/homelab (tofu requis)"

build:
	$(GO) build -o /tmp/minicloudctl ./cmd/minicloudctl
	$(GO) build -o /tmp/minicloudd ./cmd/minicloudd
	$(GO) build -o /tmp/minicloud-sidecar ./cmd/minicloud-sidecar

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

provider-test:
	cd provider-opentofu && $(GO) test ./... && $(GO) vet ./...

portal-install:
	$(PORTAL_CONTAINER) npm ci --no-audit --no-fund

portal-check:
	$(PORTAL_CONTAINER) npm run check

portal-build:
	$(PORTAL_CONTAINER) npm run build

portal-test:
	$(PORTAL_CONTAINER) npm test

docs-build:
	$(DOCS_CONTAINER) build --strict

docs-serve:
	$(DOCS_CONTAINER) serve --dev-addr 0.0.0.0:8000

scan:
	./scripts/scan-secrets.sh .

ci:
	./scripts/ci_local.sh

hooks:
	@git config --unset core.hooksPath 2>/dev/null || true
	$(PREK) install
	@echo "Hooks prek activés (pre-commit + pre-push)"

prek-run:
	$(PREK) run --all-files --stage pre-commit

graphify-update:
	$(GRAPHIFY) update .

example-format:
	@for dir in examples/homelab/bootstrap examples/homelab/platform; do \
		if [ -d "$$dir" ]; then (cd "$$dir" && tofu fmt -check -diff) || exit 1; fi; \
	done

example-validate:
	@for dir in examples/homelab/bootstrap examples/homelab/platform; do \
		if [ -d "$$dir" ]; then (cd "$$dir" && tofu fmt -check -diff && tofu validate) || exit 1; fi; \
	done
