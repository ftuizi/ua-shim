BINARY  := ua-shim
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

# Kept in one place so the release workflow and local builds agree.
TARGETS := linux/amd64 linux/arm64 linux/arm/v7 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64

.PHONY: help build test fmt vet docker run dist clean

help: ## Show this help
	@grep -E '^[a-z-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-8s %s\n", $$1, $$2}'

build: ## Build for this machine
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) .

test: ## Run tests
	go test ./...

fmt: ## Format sources
	gofmt -w .

vet: ## Static checks
	go vet ./...

docker: ## Build the scratch image
	docker build -t ua-shim:$(VERSION) .

run: ## Run from source
	go run . -upstream "$${UA_SHIM_UPSTREAM}" -preset "$${UA_SHIM_PRESET:-codex}"

dist: ## Cross-compile every target into dist/
	@rm -rf dist && mkdir -p dist
	@set -e; for t in $(TARGETS); do \
		os=$${t%%/*}; rest=$${t#*/}; arch=$${rest%%/*}; variant=$${rest#*/}; \
		[ "$$variant" = "$$rest" ] && variant=""; ext=""; \
		[ "$$os" = windows ] && ext=".exe"; \
		arm=""; [ -n "$$variant" ] && arm="7"; \
		out=dist/$(BINARY)-$$os-$$arch$${variant:+v$$arm}$$ext; \
		echo "  $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch GOARM=$$arm \
			go build -trimpath -ldflags="$(LDFLAGS)" -o "$$out" .; \
	done
	@cd dist && sha256sum * > SHA256SUMS && echo "  dist/SHA256SUMS"

clean: ## Remove build output
	rm -rf dist $(BINARY)
