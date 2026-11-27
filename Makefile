BINARY_NAME := medusa
MAIN_PACKAGE := ./cmd/medusa
.DEFAULT_GOAL := build

.PHONY: build install test test-race bench lint fmt fmt-check vet clean run dev skills help release-check release-tag release-push release

build:
	go build -o $(BINARY_NAME) $(MAIN_PACKAGE)
	go build -o medusa-approve-compound ./cmd/medusa-approve-compound
	go build -o medusa-hook-emit ./cmd/medusa-hook-emit
	go build -o medusa-mcp ./cmd/medusa-mcp

test:
	go test -v ./...

test-race:
	go test -race -v ./...

bench:
	go test -bench=. -benchmem ./internal/ui/compositor/ -run=^$$

lint: test-race
	golangci-lint run
	@echo "Checking file lengths (max 500 lines)..."
	@find . -name '*.go' -exec wc -l {} + | awk '!/total$$/ && $$1 > 500 { print "ERROR: " $$2 " has " $$1 " lines (max 500)"; found=1 } END { if(found) exit 1 }'

fmt:
	gofmt -w .
	goimports -w .

fmt-check:
	@test -z "$$(gofmt -l .)" || (gofmt -l .; exit 1)

vet:
	go vet ./...

clean:
	rm -f $(BINARY_NAME) medusa-approve-compound medusa-hook-emit medusa-mcp

# install builds the checked-out tree into INSTALL_DIR, the stable copy you run
# as plain `medusa`. It builds into a staging dir and renames into place, so the
# repo-root dev binaries are untouched and a running medusa keeps its old inode.
INSTALL_DIR ?= $(HOME)/.local/bin
INSTALL_BINARIES := medusa medusa-approve-compound medusa-hook-emit medusa-mcp

install:
	@if [ -n "$$(git status --porcelain --untracked-files=no)" ]; then echo "WARNING: uncommitted changes are included in this install"; fi
	@echo "Installing $$(git rev-parse --abbrev-ref HEAD)@$$(git rev-parse --short HEAD) into $(INSTALL_DIR)"
	@mkdir -p $(INSTALL_DIR)
	@stage=$$(mktemp -d "$(INSTALL_DIR)/.medusa-install.XXXXXX") && \
		for b in $(INSTALL_BINARIES); do go build -o "$$stage/$$b" ./cmd/$$b || { rm -rf "$$stage"; exit 1; }; done && \
		for b in $(INSTALL_BINARIES); do mv -f "$$stage/$$b" "$(INSTALL_DIR)/$$b"; done && \
		rm -rf "$$stage"
	@echo "Done. Restart medusa (run it as plain 'medusa') to pick it up."

run: build
	./$(BINARY_NAME)

dev:
	air

skills:
	go run $(MAIN_PACKAGE) skills

help:
	@echo "Available targets:"
	@echo "  build      - Build the binaries into the repo root (dev build)"
	@echo "  install    - Build into INSTALL_DIR (default ~/.local/bin), the stable copy run as 'medusa'"
	@echo "  test       - Run all tests"
	@echo "  test-race  - Run all tests with the race detector (mirrors CI)"
	@echo "  lint       - Full end-of-dev gate: test-race + golangci-lint + 500-line check"
	@echo "  fmt        - Format code with gofmt and goimports"
	@echo "  fmt-check  - Check formatting (for CI)"
	@echo "  vet        - Run go vet"
	@echo "  clean      - Remove build artifacts"
	@echo "  run        - Build and run"
	@echo "  dev        - Run with hot reload (requires air)"
	@echo "  skills     - Build and serve the skill-usage dashboard"
	@echo "  bench      - Run rendering benchmarks"
	@echo "  release-check - Run tests and harness smoke checks"
	@echo "  release-tag   - Create an annotated tag (VERSION=vX.Y.Z)"
	@echo "  release-push  - Push the tag to origin (VERSION=vX.Y.Z)"
	@echo "  release       - release-check + release-tag + release-push"

release-check: test
	go run ./cmd/medusa-harness -mode monitor -frames 5 -warmup 1
	go run ./cmd/medusa-harness -mode center -frames 5 -warmup 1
	go run ./cmd/medusa-harness -mode sidebar -frames 5 -warmup 1

release-tag:
	@test -n "$(VERSION)" || (echo "VERSION is required (e.g. VERSION=v0.0.5)" && exit 1)
	@[ -z "$$(git status --porcelain)" ] || (echo "Working tree not clean (staged/unstaged/untracked). Commit or stash changes before tagging." && exit 1)
	@git tag -a "$(VERSION)" -m "$(VERSION)"
	@echo "Created tag $(VERSION)"

release-push:
	@test -n "$(VERSION)" || (echo "VERSION is required (e.g. VERSION=v0.0.5)" && exit 1)
	@git push origin "$(VERSION)"

release: release-check release-tag release-push
