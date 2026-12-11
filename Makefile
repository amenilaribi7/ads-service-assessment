.PHONY: help up down logs demo test test-integration test-e2e race vet fmt fmt-check lint check

# Database the integration tests run against. The default is the docker compose one.
TEST_DATABASE_URL ?= postgres://ads:ads@localhost:5432/ads?sslmode=disable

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

test-integration: ## Run the tests that need a real PostgreSQL (make up first)
	TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -tags integration -race -count=1 ./ads/internal/cmd/ads-api/integration/

test-e2e: ## Run the API end to end, over HTTP, on the real PostgreSQL (make up first)
	TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -tags e2e -race -count=1 ./ads/internal/cmd/ads-api/

race: ## Run the unit tests with the race detector, uncached
	go test -race -count=1 ./...

vet: ## Run go vet
	go vet -tags "integration e2e" ./...

fmt: ## Format the code
	gofmt -w .

fmt-check: ## Fail if some files are not formatted
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo "files above need gofmt" && exit 1)

lint: ## Run golangci-lint, the version CI uses, through Docker
	docker run -v "$$(pwd)":/src -w /src golangci/golangci-lint:v2.15.0 golangci-lint run --build-tags "integration e2e" ./...

check: fmt-check vet race ## What CI runs: format, vet, tests with the race detector

demo: ## A guided tour of every feature against the running stack (make up first)
	@./scripts/demo.sh
