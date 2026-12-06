# MediaCloset API Makefile

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GORUN=$(GOCMD) run
GOTEST=$(GOCMD) test
GOGET=$(GOCMD) get
GOMOD=$(GOCMD) mod
GOFMT=$(GOCMD) fmt

# Binary name
BINARY_NAME=server
BINARY_PATH=./bin/$(BINARY_NAME)

# Version reported by /health
VERSION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)

# Main package
MAIN_PACKAGE=./cmd/server

# Docker
DOCKER_IMAGE=mediacloset-api
DOCKER_TAG=latest

.PHONY: all build run test test-coverage clean generate fmt lint vuln docker-build docker-run deps tidy dev help

# Default target
all: build

## build: Build the server binary
build:
	@echo "Building..."
	@mkdir -p bin
	$(GOBUILD) -ldflags "-X main.version=$(VERSION)" -o $(BINARY_PATH) $(MAIN_PACKAGE)
	@echo "Built $(BINARY_PATH)"

## run: Run the server
run:
	@echo "Running server..."
	$(GORUN) $(MAIN_PACKAGE)

## test: Run all tests with the race detector
test:
	@echo "Running tests..."
	$(GOTEST) -race -v ./...

## test-coverage: Run tests with coverage report
test-coverage:
	@echo "Running tests with coverage..."
	$(GOTEST) -v -coverprofile=coverage.out ./...
	$(GOCMD) tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

## clean: Clean build artifacts
clean:
	@echo "Cleaning..."
	@rm -rf bin/
	@rm -f coverage.out coverage.html
	@echo "Cleaned"

## generate: Run gqlgen to generate GraphQL code
generate:
	@echo "Generating GraphQL code..."
	$(GOCMD) tool gqlgen generate
	@echo "Generated GraphQL code"

## fmt: Format Go code
fmt:
	@echo "Formatting code..."
	$(GOFMT) ./...

## lint: Run golangci-lint (version pinned in go.mod)
lint:
	@echo "Running linter..."
	$(GOCMD) tool golangci-lint run ./...

## vuln: Check dependencies and stdlib for known vulnerabilities
vuln:
	@echo "Running govulncheck..."
	$(GOCMD) tool govulncheck ./...

## deps: Download dependencies
deps:
	@echo "Downloading dependencies..."
	$(GOMOD) download

## tidy: Tidy go.mod
tidy:
	@echo "Tidying go.mod..."
	$(GOMOD) tidy

## docker-build: Build Docker image
docker-build:
	@echo "Building Docker image..."
	docker build --build-arg VERSION=$(VERSION) -t $(DOCKER_IMAGE):$(DOCKER_TAG) .

## docker-run: Run Docker container
docker-run:
	@echo "Running Docker container..."
	docker run -p 8080:8080 --env-file .env $(DOCKER_IMAGE):$(DOCKER_TAG)

## dev: Run with hot reload (requires air)
dev:
	@echo "Running with hot reload..."
	@if command -v air >/dev/null 2>&1; then \
		air; \
	else \
		echo "air not installed. Install with: go install github.com/air-verse/air@latest"; \
		echo "Falling back to regular run..."; \
		$(MAKE) run; \
	fi

## help: Show this help message
help:
	@echo "MediaCloset API - Available targets:"
	@echo ""
	@sed -n 's/^##//p' $(MAKEFILE_LIST) | column -t -s ':' | sed -e 's/^/ /'
