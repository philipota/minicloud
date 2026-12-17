PYTHON ?= python3
SHELL := /bin/bash

.PHONY: help check scan test validate render secrets-init deploy-dry-run install update rollback history status cleanup-releases

help:
	@echo "arp-homelab — commandes :"
	@echo "  make check          scan anti-secrets + tests + validation"
	@echo "  make install        installe/met à jour la plateforme (une commande)"
	@echo "  make update         alias idempotent de install"
	@echo "  make rollback       revient à la release précédente"
	@echo "  make history        historique des releases/actions"
	@echo "  make status         release courante et 5 dernières releases"
	@echo "  make deploy-dry-run affiche le plan sans modifier l'hôte"
	@echo "  make validate       valide les Quadlets/configs/docs"
	@echo "  make render         rend les configs dans HOMELAB_CONFIG_DIR"
	@echo "  make secrets-init   génère les secrets locaux manquants (0600)"

check: scan test validate

scan:
	./scripts/scan-secrets.sh .

test:
	$(PYTHON) -m unittest discover -s tests -v

render:
	$(PYTHON) scripts/render_configs.py --source config --dest "$${HOMELAB_CONFIG_DIR:-$$HOME/.config/arp-homelab}" --env-file .env

secrets-init:
	$(PYTHON) scripts/secrets_init.py --env-file .env

validate:
	$(PYTHON) scripts/validate.py

deploy-dry-run:
	./install.sh --dry-run

install:
	./install.sh

update: install

rollback:
	./rollback.sh

history:
	$(PYTHON) scripts/lifecycle.py history

status:
	$(PYTHON) scripts/lifecycle.py status

cleanup-releases:
	$(PYTHON) scripts/lifecycle.py cleanup --keep $${KEEP:-5}
