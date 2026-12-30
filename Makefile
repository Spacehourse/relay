# Relay — developer tasks.
#
# On Windows you do NOT need make: every target here has a PowerShell
# equivalent in scripts/. This file exists so CI (Linux) and any teammate on
# macOS/Linux can run the same commands.

APP        := relay
BIN        := bin/$(APP)
MODULE     := github.com/spacehourse/relay
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS    := -s -w -X main.version=$(VERSION)

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

.PHONY: tidy
tidy: ## Tidy go.mod and verify deps
	go mod tidy
	go mod verify

.PHONY: fmt
fmt: ## Format all Go code
	gofmt -s -w .
	goimports -w -local $(MODULE) .

.PHONY: lint
lint: ## Run golangci-lint
	golangci-lint run ./...

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: test
test: ## Run tests with coverage
	go test ./... -count=1 -covermode=atomic -coverprofile=coverage.out
	go tool cover -func=coverage.out | tail -1

.PHONY: test-race
test-race: ## Run tests with the race detector (needs a C toolchain)
	go test ./... -count=1 -race

.PHONY: cover-html
cover-html: test ## Open the coverage report in a browser
	go tool cover -html=coverage.out

.PHONY: build
build: ## Build the binary into bin/
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/$(APP)

.PHONY: run
run: ## Run the service locally
	go run ./cmd/$(APP)

.PHONY: verify
verify: fmt lint test build ## Everything CI runs, in order

.PHONY: clean
clean: ## Remove build artefacts
	rm -rf bin dist coverage.out
