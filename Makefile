.PHONY: help up down logs test race vet fmt fmt-check lint check

# Docker Compose reads COMPOSE_FILE from the environment, so local port overrides
# can be selected with: export COMPOSE_FILE=docker-compose.local.yml
COMPOSE ?= docker compose

help: ## List the available targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

up: ## Start PostgreSQL and the ads API
	$(COMPOSE) up -d --build

down: ## Stop and remove the containers
	$(COMPOSE) down

logs: ## Follow the ads API logs
	$(COMPOSE) logs -f ads-api

test: ## Run the unit tests
	go test ./...

race: ## Run the unit tests with the race detector, uncached
	go test -race -count=1 ./...

vet: ## Run go vet
	go vet ./...

fmt: ## Format the code
	gofmt -w .

fmt-check: ## Fail if some files are not formatted
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo "files above need gofmt" && exit 1)

lint: ## Run golangci-lint, the version CI uses, through Docker
	docker run -v "$$(pwd)":/src -w /src golangci/golangci-lint:v2.15.0 golangci-lint run ./...

check: fmt-check vet race ## What CI runs: format, vet, tests with the race detector
