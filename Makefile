# Server for `make deploy-config`: an SSH alias or user@host.
PI ?= pi
PI_DIR ?= /opt/pidrop

ACTIONLINT_IMAGE := rhysd/actionlint:1.7.12

.PHONY: help setup check deploy-config

help: ## List targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "  %-15s %s\n", $$1, $$2}'

setup: ## Install repository tooling and git hooks
	npm install

check: ## Run CI's repository checks locally (needs Docker and gitleaks)
	docker run --rm -v "$(CURDIR):/repo" -w /repo $(ACTIONLINT_IMAGE) -color
	CF_API_TOKEN=placeholder docker compose --env-file deploy/.env.example -f deploy/docker-compose.yml config --quiet
	gitleaks git --redact --no-banner

deploy-config: ## Copy deploy/ to the server; never copies .env
	rsync -av --exclude '.env' deploy/ $(PI):$(PI_DIR)/
