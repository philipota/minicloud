PYTHON ?= python3
GRAPHIFY ?= graphify
PREK ?= prek
NPM ?= npm
WEB_DIR ?= portal/web
SHELL := /bin/bash

.PHONY: help check ci scan test validate render secrets-init deploy-dry-run install update check-updates status doctor logs backup restore check-health silo-init graphify graphify-update hooks prek-run web-install web-check web-test web-build

help:
	@echo "arp-homelab — commandes :"
	@echo "  make check          scan anti-secrets + tests + validation"
	@echo "  make ci             CI locale complète (identique GitHub Actions)"
	@echo "  make hooks          active les hooks prek (pre-commit + pre-push)"
	@echo "  make prek-run       lance les hooks prek rapides sur tous les fichiers"
	@echo "  make install        installe/met à jour la plateforme (une commande)"
	@echo "  make update         alias idempotent de install"
	@echo "  make check-updates  affiche les mises à jour d'images disponibles (podman auto-update --dry-run)"
	@echo "  make status         état des services, timers, données, certificats"
	@echo "  make doctor         même chose en JSON (diagnostic)"
	@echo "  make logs           journal utilisateur en direct"
	@echo "  make backup         sauvegarde restic + pg_dumpall (config /etc/arp-homelab/backup.env)"
	@echo "  make restore SNAP=latest TARGET=/  restauration restic puis ./install.sh"
	@echo "  make check-health   status --check (échec si problème)"
	@echo "  make deploy-dry-run affiche le plan sans modifier l'hôte"
	@echo "  make validate       valide les Quadlets/configs/docs"
	@echo "  make render         rend les configs dans HOMELAB_CONFIG_DIR"
	@echo "  make secrets-init   génère les secrets locaux manquants (0600)"
	@echo "  make silo-init      crée la politique IAM Silo admins (idempotent)"
	@echo "  make graphify       construit le graphe de code Graphify (graphify-out/)"
	@echo "  make graphify-update met à jour le graphe de code (AST-only, sans LLM)"
	@echo "  make web-install    installe les dépendances SvelteKit (npm ci)"
	@echo "  make web-check      vérifie les types Svelte/TypeScript"
	@echo "  make web-test       lance les tests frontend Vitest"
	@echo "  make web-build      construit le SPA SvelteKit dans portal/web/build"

check: scan test validate

ci:
	./scripts/ci_local.sh

hooks:
	@git config --unset core.hooksPath 2>/dev/null || true
	$(PREK) install
	@echo "Hooks prek activés (pre-commit + pre-push)"

prek-run:
	$(PREK) run --all-files --stage pre-commit

scan:
	./scripts/scan-secrets.sh .

test:
	$(PYTHON) -m unittest discover -s tests -v

render:
	$(PYTHON) scripts/render_configs.py --source config --dest "$${HOMELAB_CONFIG_DIR:-$$HOME/.config/arp-homelab}" --env-file .env

secrets-init:
	$(PYTHON) scripts/secrets_init.py --env-file .env

silo-init:
	./scripts/silo_init.sh .env

graphify:
	$(GRAPHIFY) extract . --code-only
	$(GRAPHIFY) cluster-only . --no-label

graphify-update:
	$(GRAPHIFY) update .

web-install:
	cd $(WEB_DIR) && $(NPM) ci --no-audit --no-fund

web-check:
	cd $(WEB_DIR) && $(NPM) run check

web-test:
	cd $(WEB_DIR) && $(NPM) test

web-build:
	cd $(WEB_DIR) && $(NPM) run build

validate:
	$(PYTHON) scripts/validate.py

deploy-dry-run:
	./install.sh --dry-run

install:
	./install.sh

update: install

check-updates:
	podman auto-update --dry-run

status:
	$(PYTHON) scripts/status.py

doctor:
	$(PYTHON) scripts/status.py --json

logs:
	journalctl --user -f

backup:
	./scripts/backup.sh

restore:
	./scripts/restore.sh $${SNAP:-latest} $${TARGET:-/}

check-health:
	$(PYTHON) scripts/status.py --check
