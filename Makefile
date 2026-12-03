# Server for `make deploy` and `make deploy-config`: an SSH alias or user@host.
PI ?= pi
PI_DIR ?= /opt/pidrop

IMAGE ?= pidrop:latest
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
ACTIONLINT_IMAGE := rhysd/actionlint:1.7.12

.PHONY: help setup dev web test lint check image deploy bin deploy-config

help: ## List targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "  %-15s %s\n", $$1, $$2}'

setup: ## Install repository tooling, git hooks and web dependencies
	npm install
	npm --prefix web install

dev: ## Run the server and the web app with live reload at http://localhost:5173
	@mkdir -p .dev-data
	@trap 'kill 0' EXIT; \
	PIDROP_DATA_DIR=.dev-data PIDROP_PUBLIC_URL=http://localhost:5173 PIDROP_LOG_FORMAT=text \
		go run ./cmd/pidrop serve & \
	npm --prefix web run dev

web: ## Build the web app into web/dist, where the Go binary embeds it
	npm --prefix web run build

test: ## Run the Go and web tests
	go test -race ./...
	npm --prefix web test

lint: ## Lint Go and TypeScript
	go vet ./...
	golangci-lint run
	npm --prefix web run lint
	npm --prefix web run typecheck

check: ## Run CI's repository checks locally (needs Docker and gitleaks)
	docker run --rm -v "$(CURDIR):/repo" -w /repo $(ACTIONLINT_IMAGE) -color
	CF_API_TOKEN=placeholder docker compose --env-file deploy/.env.example -f deploy/docker-compose.yml config --quiet
	gitleaks git --redact --no-banner

image: ## Build the linux/arm64 image for the Pi
	docker buildx build --platform linux/arm64 --build-arg VERSION=$(VERSION) -t $(IMAGE) --load .

deploy: image ## Copy the image to the Pi over SSH and restart PiDrop
	docker save $(IMAGE) | ssh $(PI) docker load
	ssh $(PI) 'cd $(PI_DIR) && PIDROP_IMAGE=$(IMAGE) docker compose up -d'

bin: web ## Build a plain linux/arm64 binary into bin/, no Docker
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/pidrop-linux-arm64 ./cmd/pidrop

deploy-config: ## Copy deploy/ to the server; never copies .env
	rsync -av --exclude '.env' deploy/ $(PI):$(PI_DIR)/
