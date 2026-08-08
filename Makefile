.DEFAULT_GOAL := help

BINARY      := server
CMD_PATH    := ./cmd/server
BUILD_DIR   := bin
COVERAGE    := coverage.out

VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT      ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE  ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS     := -w -s -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildDate=$(BUILD_DATE)

# Loaded by the migrate targets; override on the command line if needed.
DB_URL      ?= postgres://postgres:postgres@localhost:5432/user_management?sslmode=disable
MIGRATIONS  := db/migrations

.PHONY: help
help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

# ---------------------------------------------------------------- #
# Build & run                                                       #
# ---------------------------------------------------------------- #

.PHONY: tidy
tidy: ## Sync go.mod/go.sum with the source
	go mod tidy

.PHONY: build
build: ## Compile the server binary into bin/
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/$(BINARY) $(CMD_PATH)

.PHONY: run
run: ## Run the server locally
	go run $(CMD_PATH)

.PHONY: clean
clean: ## Remove build and coverage artefacts
	rm -rf $(BUILD_DIR) $(COVERAGE) coverage.html

# ---------------------------------------------------------------- #
# Test & quality                                                    #
# ---------------------------------------------------------------- #

.PHONY: test
test: ## Run unit tests with the race detector
	go test ./... -race -covermode=atomic -coverprofile=$(COVERAGE) -coverpkg=./internal/...,./pkg/...

.PHONY: test-coverage
test-coverage: test ## Run tests and open the HTML coverage report
	go tool cover -func=$(COVERAGE) | tail -1
	go tool cover -html=$(COVERAGE) -o coverage.html
	@echo "Report written to coverage.html"

.PHONY: test-integration
test-integration: ## Run integration tests (needs Docker)
	go test -tags=integration -v ./test/integration/...

.PHONY: lint
lint: ## Run golangci-lint
	golangci-lint run --timeout=5m

.PHONY: fmt
fmt: ## Format all Go source
	gofmt -w .

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: scan
scan: ## Check dependencies for known vulnerabilities
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

.PHONY: check
check: fmt vet lint test ## Everything CI runs, locally

# ---------------------------------------------------------------- #
# Database                                                          #
# ---------------------------------------------------------------- #

.PHONY: migrate-up
migrate-up: ## Apply all pending migrations
	migrate -path $(MIGRATIONS) -database "$(DB_URL)" up

.PHONY: migrate-down
migrate-down: ## Roll back the most recent migration
	migrate -path $(MIGRATIONS) -database "$(DB_URL)" down 1

.PHONY: migrate-create
migrate-create: ## Create a migration pair: make migrate-create name=add_foo
	@test -n "$(name)" || (echo "usage: make migrate-create name=add_foo" && exit 1)
	migrate create -ext sql -dir $(MIGRATIONS) -seq $(name)

# ---------------------------------------------------------------- #
# Tooling & containers                                              #
# ---------------------------------------------------------------- #

.PHONY: mocks
mocks: ## Regenerate mocks from domain interfaces
	mockery

.PHONY: docker-build
docker-build: ## Build the container image
	docker build -f build/Dockerfile \
		--build-arg VERSION=$(VERSION) \
		--build-arg COMMIT=$(COMMIT) \
		--build-arg BUILD_DATE=$(BUILD_DATE) \
		-t user-management-service:$(VERSION) .

.PHONY: docker-up
docker-up: ## Start app, postgres and redis
	docker compose -f build/docker-compose.yml up -d

.PHONY: docker-down
docker-down: ## Stop the local stack
	docker compose -f build/docker-compose.yml down -v
