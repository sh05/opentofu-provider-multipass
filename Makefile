default: testacc

BINARY_NAME ?= terraform-provider-multipass
VERSION ?= 0.1.0

# Run acceptance tests
.PHONY: testacc
testacc:
	TF_ACC=1 go test ./... -v $(TESTARGS) -timeout 120m

# Build the provider
.PHONY: build
build:
	go build -o $(BINARY_NAME) .

# Install the provider locally for development
.PHONY: install-local
install-local: build
	@OS_ARCH=$$(go env GOOS)_$$(go env GOARCH) && \
	mkdir -p ~/.terraform.d/plugins/registry.opentofu.org/sh05/multipass/$(VERSION)/$$OS_ARCH && \
	cp $(BINARY_NAME) ~/.terraform.d/plugins/registry.opentofu.org/sh05/multipass/$(VERSION)/$$OS_ARCH/ && \
	echo "Provider installed to ~/.terraform.d/plugins/registry.opentofu.org/sh05/multipass/$(VERSION)/$$OS_ARCH/$(BINARY_NAME)"

# Run unit tests
.PHONY: test
test:
	go test -race -v ./...

# Run tests with coverage
.PHONY: test-coverage
test-coverage:
	go test -race -v -cover ./...

# Generate documentation
.PHONY: docs
docs:
	go generate

# Format Go code
.PHONY: fmt
fmt:
	go fmt ./...

# Lint the code
.PHONY: lint
lint:
	golangci-lint run

# Clean build artifacts
.PHONY: clean
clean:
	rm -f terraform-provider-multipass opentofu-provider-multipass
	go clean

# Download dependencies
.PHONY: deps
deps:
	go mod download
	go mod tidy

# Initialize the provider for local development
.PHONY: init
init: deps fmt

# Full development cycle: clean, build, test, lint
.PHONY: dev
dev: clean deps fmt test lint build

# Release build
.PHONY: release
release:
	goreleaser release --clean

# Install development tools
.PHONY: tools
tools:
	go install github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@latest
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	go install github.com/goreleaser/goreleaser/v2@latest

.PHONY: help
help:
	@echo "Available targets:"
	@echo "  build          - Build the provider binary"
	@echo "  install-local  - Install provider locally for development"
	@echo "  test           - Run unit tests"
	@echo "  testacc        - Run acceptance tests"
	@echo "  test-coverage  - Run tests with coverage report"
	@echo "  docs           - Generate documentation"
	@echo "  fmt            - Format Go code"
	@echo "  lint           - Run linter"
	@echo "  clean          - Clean build artifacts"
	@echo "  deps           - Download and tidy dependencies"
	@echo "  init           - Initialize for development"
	@echo "  dev            - Full development cycle"
	@echo "  tools          - Install development tools"
	@echo "  help           - Show this help message"
