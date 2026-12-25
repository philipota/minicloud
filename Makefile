GO ?= go
NPM ?= npm
PREK ?= prek
GRAPHIFY ?= graphify
SHELL := /bin/bash

.PHONY: help build test vet provider-test portal-install portal-check portal-build docs-build docs-serve ci scan hooks prek-run graphify-update example-format example-validate

help:
	@echo "MiniCloud — commandes :"
	@echo "  make build            compile les binaires /tmp/minicloudctl, /tmp/minicloudd, /tmp/minicloud-sidecar"
	@echo "  make test             tests Go MiniCloud"
	@echo "  make vet              go vet MiniCloud"
	@echo "  make provider-test    tests + vet du provider OpenTofu"
	@echo "  make portal-install   installe les dépendances du portail SvelteKit"
	@echo "  make portal-check     vérifie les types Svelte/TypeScript"
	@echo "  make portal-build     construit le portail embarqué"
	@echo "  make docs-build       construit le site MkDocs (strict)"
	@echo "  make docs-serve       sert le site MkDocs en local"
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
	cd portal && $(NPM) ci --no-audit --no-fund

portal-check:
	cd portal && $(NPM) run check

portal-build:
	cd portal && $(NPM) run build

docs-build:
	mkdocs build --strict

docs-serve:
	mkdocs serve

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
